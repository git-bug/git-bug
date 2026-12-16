// Package boardview is the screen of a board: its columns side by side, with
// their cards, which it moves, adds and removes. It opens from the list of the
// boards, or from a bug on the board.
package boardview

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/ui"
	"github.com/git-bug/git-bug/util/text"
)

// minLaneWidth is the narrowest a column shows, and maxLaneWidth the widest.
const (
	minLaneWidth = 28
	maxLaneWidth = 48
)

// Model is the screen of a board.
type Model struct {
	env    *ui.Env
	staged ui.Staged
	id     entity.Id
	width  int
	height int

	data *data
	err  error

	// lane and card are the card under the cursor
	lane, card int
	// laneOffset is the first lane shown
	laneOffset int
	// cardOffsets are the first line shown of each lane
	cardOffsets map[entity.Id]int
}

// data is what the screen shows of the board, read at once.
type data struct {
	title       string
	description string
	lanes       []lane
}

// lane is a column of the board, or the items in none.
type lane struct {
	// column is the id of the column, empty for the items in none
	column   entity.Id
	name     string
	priority bool
	cards    []card
}

// card is an item of the board, as the screen shows it.
type card struct {
	item  board.Item
	title string
	// bug is the bug the item refers to, nil for a draft or another entity,
	// or for a bug absent from the repository
	bug *cache.BugExcerpt
}

// New returns the screen of the board id.
func New(env *ui.Env, id entity.Id) *Model {
	return &Model{env: env, id: id, cardOffsets: map[entity.Id]int{}}
}

type (
	loadedMsg struct {
		data *data
		err  error
	}
	addMsg   struct{ bug entity.Id }
	draftMsg struct{ title string }
	editMsg  struct {
		item  entity.Id
		title string
	}
	removeMsg struct{ item entity.Id }
)

func (m *Model) Title() string {
	if m.data != nil {
		return ansi.Truncate(m.data.title, 30, "…")
	}
	return m.id.Human()
}

func (m *Model) Keys() help.KeyMap {
	return keymap.Board
}

func (m *Model) Pending() bool {
	return m.staged.Pending()
}

func (m *Model) Init(ctx context.Context) tea.Cmd {
	m.staged.Reset()
	env, id := m.env, m.id
	return func() tea.Msg {
		d, err := load(ctx, env, id)
		return loadedMsg{data: d, err: err}
	}
}

// load reads the board, and the bugs its items refer to.
func load(ctx context.Context, env *ui.Env, id entity.Id) (*data, error) {
	snap, err := env.Repo.Boards().ResolveSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &data{
		title:       component.Sanitize(snap.Title),
		description: component.Sanitize(component.OneLine(snap.Description)),
	}

	cards := func(column entity.Id) []card {
		var res []card
		for _, item := range snap.ItemsOf(column) {
			c := card{item: item}
			switch {
			case item.IsDraft():
				c.title = component.Sanitize(item.Title)
			case item.Entity.Namespace == bug.Namespace:
				c.title = item.Entity.Id.Human()
				if excerpt, err := env.Repo.Bugs().ResolveExcerpt(ctx, item.Entity.Id); err == nil {
					c.bug = excerpt
					c.title = component.Sanitize(component.OneLine(excerpt.Title))
				}
			default:
				c.title = item.Entity.Namespace + ":" + item.Entity.Id.Human()
			}
			res = append(res, c)
		}
		return res
	}

	if none := cards(""); len(none) > 0 {
		d.lanes = append(d.lanes, lane{name: "No column", cards: none})
	}
	for _, column := range snap.Columns {
		d.lanes = append(d.lanes, lane{
			column:   column.Id,
			name:     component.Sanitize(column.Name),
			priority: column.PriorityOrdered,
			cards:    cards(column.Id),
		})
	}
	return d, nil
}

// reload reads the board again after a change, keeping the cursor on the item
// focus, or else where it was.
func (m *Model) reload(ctx context.Context, focus entity.Id) {
	d, err := load(ctx, m.env, m.id)
	m.loaded(d, err, focus)
}

func (m *Model) loaded(d *data, err error, focus entity.Id) {
	m.err = err
	if err != nil {
		return
	}
	m.data = d
	for l, ln := range d.lanes {
		for c, cd := range ln.cards {
			if focus != "" && cd.item.Id == focus {
				m.lane, m.card = l, c
			}
		}
	}
	m.clamp()
}

func (m *Model) Update(ctx context.Context, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clamp()
		return nil
	case loadedMsg:
		m.loaded(msg.data, msg.err, m.focused())
		return nil
	case tea.KeyPressMsg:
		if m.data == nil {
			return nil
		}
		return m.handleKey(ctx, msg)
	}

	// the results of the overlays
	var focus entity.Id
	var err error
	switch msg := msg.(type) {
	case addMsg:
		focus, err = m.add(ctx, msg.bug)
	case draftMsg:
		focus, err = m.addDraft(ctx, msg.title)
	case editMsg:
		focus = msg.item
		err = m.change(ctx, func(b *cache.BoardCache) error {
			_, err := b.EditDraft(ctx, msg.item, text.CleanupOneLine(msg.title))
			return err
		})
	case removeMsg:
		err = m.change(ctx, func(b *cache.BoardCache) error {
			_, err := b.RemoveItem(ctx, msg.item)
			return err
		})
	default:
		return nil
	}
	if err != nil {
		return ui.Error(err)
	}
	m.reload(ctx, focus)
	return nil
}

func (m *Model) handleKey(ctx context.Context, msg tea.KeyPressMsg) tea.Cmd {
	keys := keymap.Board
	switch {
	case key.Matches(msg, keys.Left):
		m.lane--
	case key.Matches(msg, keys.Right):
		m.lane++
	case key.Matches(msg, keys.Down):
		m.card++
	case key.Matches(msg, keys.Up):
		m.card--
	case key.Matches(msg, keys.Home):
		m.card = 0
	case key.Matches(msg, keys.End):
		// clamped to the last card
		m.card = math.MaxInt
	case key.Matches(msg, keys.MoveLeft):
		return m.shift(ctx, -1, 0)
	case key.Matches(msg, keys.MoveRight):
		return m.shift(ctx, 1, 0)
	case key.Matches(msg, keys.MoveDown):
		return m.shift(ctx, 0, 1)
	case key.Matches(msg, keys.MoveUp):
		return m.shift(ctx, 0, -1)
	}
	if m.lane >= 0 && m.lane < len(m.data.lanes) {
		// a lane keeps the cursor where it is, when moving between lanes
		m.card = min(m.card, max(len(m.data.lanes[m.lane].cards)-1, 0))
	}
	m.clamp()

	current, hasCard := m.current()
	switch {
	case key.Matches(msg, keys.Open) && hasCard:
		if current.bug != nil {
			return ui.Cmd(ui.OpenBugMsg{Id: current.bug.Id()})
		}
		if current.item.IsDraft() {
			return m.editDraft(current)
		}
		return ui.Error(errors.New("this item refers to an entity absent from the repository"))
	case key.Matches(msg, keys.Edit) && hasCard && current.item.IsDraft():
		return m.editDraft(current)
	case key.Matches(msg, keys.Remove) && hasCard:
		item := current.item.Id
		return ui.Cmd(ui.OverlayMsg{Overlay: component.NewConfirm(m.env.Theme,
			fmt.Sprintf("Remove %q from the board?", current.title),
			func() tea.Msg { return removeMsg{item: item} })})
	case key.Matches(msg, keys.Add):
		return m.pickBug(ctx)
	case key.Matches(msg, keys.Draft):
		return ui.Cmd(ui.OverlayMsg{Overlay: component.NewPrompt(m.env.Theme, "New draft", "",
			func(title string) tea.Msg { return draftMsg{title: title} }).WithValidate(validateTitle)})
	}
	return nil
}

func validateTitle(title string) error {
	if text.CleanupOneLine(title) == "" {
		return errors.New("the title can't be empty")
	}
	return nil
}

func (m *Model) editDraft(c card) tea.Cmd {
	item := c.item.Id
	return ui.Cmd(ui.OverlayMsg{Overlay: component.NewPrompt(m.env.Theme, "Draft", c.item.Title,
		func(title string) tea.Msg { return editMsg{item: item, title: title} }).WithValidate(validateTitle)})
}

// pickBug offers the bugs the board doesn't hold yet, to add one in the current
// lane.
func (m *Model) pickBug(ctx context.Context) tea.Cmd {
	held := map[entity.Id]bool{}
	for _, l := range m.data.lanes {
		for _, c := range l.cards {
			if c.item.Entity.Namespace == bug.Namespace {
				held[c.item.Entity.Id] = true
			}
		}
	}
	var excerpts []*cache.BugExcerpt
	for _, id := range m.env.Repo.Bugs().AllIds() {
		if held[id] {
			continue
		}
		if excerpt, err := m.env.Repo.Bugs().ResolveExcerpt(ctx, id); err == nil {
			excerpts = append(excerpts, excerpt)
		}
	}
	if len(excerpts) == 0 {
		return ui.Status("The board holds every bug already")
	}
	// the most recently changed first: the likeliest to be added
	slices.SortFunc(excerpts, func(a, b *cache.BugExcerpt) int { return cmp.Compare(b.EditUnixTime, a.EditUnixTime) })

	items := make([]component.PickItem, len(excerpts))
	for i, excerpt := range excerpts {
		title := component.Sanitize(component.OneLine(excerpt.Title))
		items[i] = component.PickItem{
			Key:    excerpt.Id().String(),
			Text:   excerpt.Id().Human() + " " + title,
			Render: m.env.Theme.StatusIcon(excerpt.Status, lipgloss.NewStyle()) + " " + m.env.Theme.Id.Render(excerpt.Id().Human()) + " " + title,
		}
	}
	return ui.Cmd(ui.OverlayMsg{Overlay: component.NewPicker(m.env.Theme, "Add a bug to "+m.currentLane().name, items,
		func(key string) tea.Msg { return addMsg{bug: entity.Id(key)} })})
}

// change stages a change of the board.
func (m *Model) change(ctx context.Context, f func(b *cache.BoardCache) error) error {
	b, err := m.env.Repo.Boards().Resolve(ctx, m.id)
	if err != nil {
		return err
	}
	m.staged.Add(b)
	return f(b)
}

// add adds a bug at the end of the current lane, and returns its item.
func (m *Model) add(ctx context.Context, id entity.Id) (entity.Id, error) {
	ref := board.Reference{Namespace: bug.Namespace, Id: id}
	var item entity.CombinedId
	err := m.change(ctx, func(b *cache.BoardCache) error {
		var err error
		item, _, err = b.AddItemEntity(ctx, ref, m.currentLane().column, "", "")
		return err
	})
	return m.itemOf(ctx, item), err
}

// addDraft adds a draft at the end of the current lane, and returns its item.
func (m *Model) addDraft(ctx context.Context, title string) (entity.Id, error) {
	var item entity.CombinedId
	err := m.change(ctx, func(b *cache.BoardCache) error {
		var err error
		item, _, err = b.AddItemDraft(ctx, text.CleanupOneLine(title), m.currentLane().column, "", "")
		return err
	})
	return m.itemOf(ctx, item), err
}

// itemOf returns the id of the item that combined designates.
func (m *Model) itemOf(ctx context.Context, combined entity.CombinedId) entity.Id {
	snap, err := m.env.Repo.Boards().ResolveSnapshot(ctx, m.id)
	if err != nil || combined == entity.UnsetCombinedId {
		return ""
	}
	item, err := snap.SearchItem(combined)
	if err != nil {
		return ""
	}
	return item.Id
}

// shift moves the card under the cursor by dLane lanes, or by dCard places in its
// lane. Moving to another lane, it keeps its place in the list, as far as the
// other lane allows.
func (m *Model) shift(ctx context.Context, dLane, dCard int) tea.Cmd {
	current, ok := m.current()
	if !ok {
		return nil
	}
	lanes := m.data.lanes
	cards := lanes[m.lane].cards
	target := lanes[m.lane].column
	var after, before entity.Id

	switch {
	case dLane != 0:
		l := m.lane + dLane
		if l < 0 || l >= len(lanes) {
			return nil
		}
		target = lanes[l].column
		others := lanes[l].cards
		i := min(m.card, len(others))
		if i > 0 {
			after = others[i-1].item.Id
		}
		if i < len(others) {
			before = others[i].item.Id
		}
	case dCard > 0:
		if m.card+1 >= len(cards) {
			return nil
		}
		after = cards[m.card+1].item.Id
		if m.card+2 < len(cards) {
			before = cards[m.card+2].item.Id
		}
	case dCard < 0:
		if m.card == 0 {
			return nil
		}
		before = cards[m.card-1].item.Id
		if m.card >= 2 {
			after = cards[m.card-2].item.Id
		}
	}

	err := m.change(ctx, func(b *cache.BoardCache) error {
		_, err := b.MoveItems(ctx, []entity.Id{current.item.Id}, target, after, before)
		return err
	})
	if err != nil {
		return ui.Error(err)
	}
	m.reload(ctx, current.item.Id)
	return nil
}

// current returns the card under the cursor.
func (m *Model) current() (card, bool) {
	if m.data == nil || m.lane >= len(m.data.lanes) {
		return card{}, false
	}
	cards := m.data.lanes[m.lane].cards
	if m.card >= len(cards) {
		return card{}, false
	}
	return cards[m.card], true
}

// focused returns the item under the cursor, empty if there is none.
func (m *Model) focused() entity.Id {
	c, ok := m.current()
	if !ok {
		return ""
	}
	return c.item.Id
}

// currentLane returns the lane under the cursor. A board with no column has the
// lane of the items in none, even empty.
func (m *Model) currentLane() lane {
	if m.data == nil || m.lane >= len(m.data.lanes) {
		return lane{name: "No column"}
	}
	return m.data.lanes[m.lane]
}

// layout returns how many lanes show at once, and their width.
func (m *Model) layout() (shown, width int) {
	n := max(len(m.data.lanes), 1)
	fit := max((m.width+1)/(minLaneWidth+1), 1)
	shown = min(n, fit)
	width = min((m.width-(shown-1))/shown, maxLaneWidth)
	return shown, width
}

// clamp keeps the cursor on a card, and the lane of the cursor shown.
func (m *Model) clamp() {
	if m.data == nil {
		return
	}
	m.lane = max(min(m.lane, len(m.data.lanes)-1), 0)
	if m.lane < len(m.data.lanes) {
		m.card = max(min(m.card, len(m.data.lanes[m.lane].cards)-1), 0)
	}
	shown, _ := m.layout()
	m.laneOffset = min(max(m.laneOffset, m.lane-shown+1), m.lane)
	m.laneOffset = max(min(m.laneOffset, len(m.data.lanes)-shown), 0)
}

func (m *Model) View(width, height int) string {
	theme := m.env.Theme
	switch {
	case m.err != nil && m.data == nil:
		return theme.Err.Render(m.err.Error())
	case m.data == nil:
		return "loading…"
	}

	head := lipgloss.NewStyle().Bold(true).Render(m.data.title)
	if m.data.description != "" {
		head += theme.Dim.Render(" · " + m.data.description)
	}
	head = ansi.Truncate(head, width, "…")

	if len(m.data.lanes) == 0 {
		keys := keymap.Board
		return head + "\n\n" + theme.Dim.Render(fmt.Sprintf("This board has no column yet. Press %s to add a draft, %s to add a bug.",
			keys.Draft.Help().Key, keys.Add.Help().Key))
	}

	shown, laneWidth := m.layout()
	laneHeight := max(height-2, 4)
	var lanes []string
	for l := m.laneOffset; l < min(m.laneOffset+shown, len(m.data.lanes)); l++ {
		lanes = append(lanes, m.renderLane(l, laneWidth, laneHeight))
	}

	scroll := ""
	if m.laneOffset > 0 || m.laneOffset+shown < len(m.data.lanes) {
		scroll = theme.Dim.Render(fmt.Sprintf(" · columns %d-%d of %d",
			m.laneOffset+1, m.laneOffset+len(lanes), len(m.data.lanes)))
	}
	view := lipgloss.JoinVertical(lipgloss.Left,
		ansi.Truncate(head+scroll, width, "…"),
		"",
		lipgloss.JoinHorizontal(lipgloss.Top, intersperse(lanes, " ")...),
	)
	if m.err != nil {
		view += "\n" + theme.Err.Render(m.err.Error())
	}
	return view
}

func intersperse(items []string, sep string) []string {
	var res []string
	for i, item := range items {
		if i > 0 {
			res = append(res, sep)
		}
		res = append(res, item)
	}
	return res
}

// renderLane renders a lane in a frame of the given size, scrolled to show the
// card under the cursor.
func (m *Model) renderLane(l, width, height int) string {
	theme := m.env.Theme
	ln := m.data.lanes[l]
	focused := l == m.lane
	// the frame and the padding take 3 cells
	inner := width - 3

	title := lipgloss.NewStyle().Bold(true).Render(ln.name) + theme.Dim.Render(fmt.Sprintf(" %d", len(ln.cards)))
	if ln.priority {
		title += theme.Dim.Render(" · by priority")
	}

	var lines []string
	var spans [][2]int
	for c, cd := range ln.cards {
		start := len(lines)
		lines = append(lines, strings.Split(m.renderCard(cd, inner, focused && c == m.card), "\n")...)
		spans = append(spans, [2]int{start, len(lines)})
		lines = append(lines, "")
	}
	if len(ln.cards) == 0 {
		lines = append(lines, theme.Dim.Render("empty"))
	}

	// the frame and the title take 3 lines
	h := max(height-3, 1)
	offset := m.cardOffsets[ln.column]
	if focused && m.card < len(spans) {
		span := spans[m.card]
		offset = min(max(offset, span[1]-h), span[0])
	}
	offset = max(min(offset, len(lines)-h), 0)
	m.cardOffsets[ln.column] = offset
	body := strings.Join(lines[offset:min(offset+h, len(lines))], "\n")

	frame := theme.Panel
	if focused {
		frame = theme.FocusedPanel
	}
	return frame.PaddingLeft(1).Width(width).Height(height).Render(
		ansi.Truncate(title, inner, "…") + "\n" + lipgloss.NewStyle().Height(h).Render(body))
}

// renderCard renders an item of the board: its title on two lines at most, then
// what describes it.
func (m *Model) renderCard(c card, width int, focused bool) string {
	theme := m.env.Theme
	frame := theme.ItemFrame(focused).Width(width)
	inner := width - frame.GetHorizontalFrameSize()

	// the title takes two lines at most
	const titleLines = 2
	title := lipgloss.NewStyle().Width(inner).MaxHeight(titleLines).Render(c.title)
	var meta string
	switch {
	case c.item.IsDraft():
		meta = theme.Dim.Render("draft")
	case c.bug != nil:
		meta = theme.StatusIcon(c.bug.Status, lipgloss.NewStyle()) + " " + theme.Id.Render(c.bug.Id().Human())
		if room := inner - ansi.StringWidth(meta) - 1; len(c.bug.Labels) > 0 && room > 0 {
			meta += " " + m.env.Labels(c.bug.Labels, room, lipgloss.NewStyle())
		}
	default:
		meta = theme.Dim.Render("not in this repository")
	}

	return frame.Render(title + "\n" + ansi.Truncate(meta, inner, "…"))
}
