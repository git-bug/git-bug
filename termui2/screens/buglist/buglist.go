// Package buglist is the screen listing the bugs that match a query, the first
// one of the terminal UI. It finds and opens bugs, and changes none: that happens
// on the screen of a bug.
package buglist

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/query"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/style"
	"github.com/git-bug/git-bug/termui2/ui"
)

const defaultQuery = "status:open"

// searchDelay is how long the typing pauses before the query being typed runs.
const searchDelay = 150 * time.Millisecond

// Model is the screen listing the bugs.
type Model struct {
	env    *ui.Env
	width  int
	height int

	// query is the query of the bugs listed, once validated
	query   string
	history []string
	// typed is the query being typed, which runs once the typing pauses
	typed string
	// typedSeq numbers the changes of the query being typed, to only run the
	// last one
	typedSeq int
	// loadSeq numbers the loads, to only show the last one
	loadSeq int
	// listed is the query of the last load, which a refresh runs again: the
	// query being typed while the search is open
	listed string

	rows   []row
	list   component.List
	loaded bool
	err    error
}

// row is what a line of the list shows.
type row struct {
	excerpt   *cache.BugExcerpt
	title     string
	author    string
	assignees []string
	// blocked tells whether the bug is open and waits for a dependency
	blocked bool
}

type (
	loadedMsg struct {
		seq  int
		rows []row
		err  error
	}
	typedMsg          struct{ query string }
	typingPausedMsg   struct{ seq int }
	searchedMsg       struct{ query string }
	searchCanceledMsg struct{}
	// newBugTag tags the edition of a new bug
	newBugTag struct{}
)

// New returns the screen listing the open bugs.
func New(env *ui.Env) *Model {
	return &Model{env: env, query: defaultQuery}
}

func (m *Model) Title() string {
	return "Bugs"
}

func (m *Model) Keys() help.KeyMap {
	return keymap.BugList
}

// Pending is false: the screen changes nothing.
func (m *Model) Pending() bool {
	return false
}

func (m *Model) Init(ctx context.Context) tea.Cmd {
	return m.load(ctx, m.query)
}

// SetQuery lists the bugs matching queryStr, for a screen showing the list
// within it to choose what it lists. It stands for Init.
func (m *Model) SetQuery(ctx context.Context, queryStr string) tea.Cmd {
	m.query = queryStr
	m.typedSeq++
	return m.load(ctx, queryStr)
}

// load lists the bugs matching queryStr.
func (m *Model) load(ctx context.Context, queryStr string) tea.Cmd {
	m.loadSeq++
	seq := m.loadSeq
	m.listed = queryStr
	q, err := query.Parse(queryStr)
	if err != nil {
		return ui.Cmd(loadedMsg{seq: seq, err: err})
	}
	env := m.env
	return func() tea.Msg {
		ids, err := env.Repo.Bugs().Query(ctx, q)
		if err != nil {
			return loadedMsg{seq: seq, err: err}
		}
		names := map[entity.Id]string{}
		rows := make([]row, 0, len(ids))
		for _, id := range ids {
			r, err := loadRow(ctx, env, names, id)
			if err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			rows = append(rows, r)
		}
		return loadedMsg{seq: seq, rows: rows}
	}
}

// loadRow reads what the line of a bug shows. names caches the names of the
// identities.
func loadRow(ctx context.Context, env *ui.Env, names map[entity.Id]string, id entity.Id) (row, error) {
	excerpt, err := env.Repo.Bugs().ResolveExcerpt(ctx, id)
	if err != nil {
		return row{}, err
	}
	r := row{
		excerpt: excerpt,
		title:   component.Sanitize(component.OneLine(excerpt.Title)),
		author:  name(ctx, env, names, excerpt.AuthorId),
	}

	for _, assignee := range excerpt.Assignees {
		r.assignees = append(r.assignees, name(ctx, env, names, assignee))
	}

	if excerpt.Status == common.OpenStatus && len(excerpt.Dependencies) > 0 {
		ready, err := env.Repo.Bugs().Ready(ctx, id)
		if err != nil {
			return row{}, err
		}
		r.blocked = !ready
	}
	return r, nil
}

// name returns the short name of an identity: its name, or else its login, or
// else its id for an identity absent from the repository.
func name(ctx context.Context, env *ui.Env, names map[entity.Id]string, id entity.Id) string {
	if n, ok := names[id]; ok {
		return n
	}
	n := id.Human()
	if excerpt, err := env.Repo.Identities().ResolveExcerpt(ctx, id); err == nil {
		n = excerpt.Name
		if n == "" {
			n = excerpt.Login
		}
	}
	n = component.Sanitize(n)
	names[id] = n
	return n
}

func (m *Model) Update(ctx context.Context, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		// the query, the header and the position take three lines
		m.list.SetHeight(m.height - 3)
		return nil

	case loadedMsg:
		if msg.seq != m.loadSeq {
			return nil
		}
		m.loaded, m.err = true, msg.err
		if msg.err == nil {
			current, _ := m.current()
			m.rows = msg.rows
			m.list.SetLen(len(m.rows))
			// the cursor stays on its bug if it's still listed
			if i := m.indexOf(current); i >= 0 {
				m.list.SetCursor(i)
			}
		}
		return nil

	case typedMsg:
		m.typed = msg.query
		m.typedSeq++
		seq := m.typedSeq
		return tea.Tick(searchDelay, func(time.Time) tea.Msg { return typingPausedMsg{seq: seq} })

	case typingPausedMsg:
		if msg.seq != m.typedSeq {
			return nil
		}
		// an invalid query leaves the last results in place
		if _, err := query.Parse(m.typed); err != nil {
			return nil
		}
		return m.load(ctx, m.typed)

	case searchedMsg:
		m.typedSeq++
		m.query = strings.TrimSpace(msg.query)
		m.history = slices.DeleteFunc(m.history, func(q string) bool { return q == m.query })
		m.history = append(m.history, m.query)
		return m.load(ctx, m.query)

	case searchCanceledMsg:
		m.typedSeq++
		return m.load(ctx, m.query)

	case ui.RefreshMsg:
		return m.load(ctx, m.listed)

	case ui.EditedMsg:
		if _, ok := msg.Tag.(newBugTag); !ok {
			return nil
		}
		switch {
		case msg.Err != nil:
			return ui.Error(msg.Err)
		case msg.Empty:
			return ui.Status("Empty title, no bug created")
		}
		return ui.Cmd(ui.NewBugMsg{Title: msg.Title, Message: msg.Message})

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return nil
}

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	keys := keymap.BugList
	if m.list.Update(msg, keys.List) {
		return nil
	}
	switch {
	case key.Matches(msg, keys.Search):
		// a space after the query, for what is typed to start a new term
		value := m.query
		if value != "" {
			value += " "
		}
		prompt := component.NewPrompt(m.env.Theme, "Search", value, func(q string) tea.Msg {
			return searchedMsg{query: q}
		}).WithValidate(func(q string) error {
			_, err := query.Parse(q)
			return err
		}).WithChange(func(q string) tea.Msg {
			return typedMsg{query: q}
		}).WithCancel(func() tea.Msg {
			return searchCanceledMsg{}
		}).WithHistory(m.history).AtTop()
		return ui.Cmd(ui.OverlayMsg{Overlay: prompt})
	case key.Matches(msg, keys.New):
		return ui.EditNewBug(m.env.Repo, newBugTag{})
	case key.Matches(msg, keys.Open):
		if id, ok := m.current(); ok {
			return ui.Cmd(ui.OpenBugMsg{Id: id})
		}
	}
	return nil
}

// current returns the bug under the cursor.
func (m *Model) current() (entity.Id, bool) {
	i := m.list.Cursor()
	if i < 0 || i >= len(m.rows) {
		return "", false
	}
	return m.rows[i].excerpt.Id(), true
}

// indexOf returns the line of the bug, -1 if it is not listed.
func (m *Model) indexOf(id entity.Id) int {
	return slices.IndexFunc(m.rows, func(r row) bool { return r.excerpt.Id() == id })
}

// columns are the widths of the columns, 0 for a column hidden.
type columns struct {
	id, status, title, assignees, author, comments, updated int
}

// The headers of the columns. The comments column says COMMENTS where it has the
// room, and CMT otherwise.
const (
	idHeader            = "ID"
	statusHeader        = "STATUS"
	titleHeader         = "TITLE"
	assigneesHeader     = "ASSIGNEES"
	authorHeader        = "AUTHOR"
	commentsHeader      = "COMMENTS"
	shortCommentsHeader = "CMT"
	updatedHeader       = "UPDATED"
)

// The narrowest the title and the names get, before columns hide.
const (
	minTitleWidth = 30
	minNameWidth  = 10
)

// blockedText is the status of an open bug waiting for a dependency.
const blockedText = "blocked"

// titleGap is the cells at least between the title of a bug and its labels.
const titleGap = 2

// layout sizes the columns for the bugs listed, from their headers and from
// what they hold. The title grows first, and the columns hide from the right
// when the table is narrow, the status last.
func (m *Model) layout(width int) columns {
	title, assignees, author := len(titleHeader), len(assigneesHeader), len(authorHeader)
	status, updated := len(statusHeader), len(updatedHeader)
	for _, r := range m.rows {
		title = max(title, titleWidth(r))
		assignees = max(assignees, ansi.StringWidth(strings.Join(r.assignees, assigneesSep)))
		author = max(author, ansi.StringWidth(r.author))
		status = max(status, statusWidth(r))
		updated = max(updated, len(humanize.Time(r.excerpt.EditTime())))
	}

	w := component.LayoutTable(width, []component.TableColumn{
		{Min: entity.HumanIdLength, Max: entity.HumanIdLength},
		{Min: status, Max: status, Drop: 1},
		{Min: minTitleWidth, Max: title, First: true},
		{Min: minNameWidth, Max: assignees, Drop: 3},
		{Min: minNameWidth, Max: author, Drop: 4},
		{Min: len(shortCommentsHeader), Max: len(commentsHeader), Drop: 2},
		{Min: updated, Max: updated, Drop: 5},
	})
	return columns{id: w[0], status: w[1], title: w[2], assignees: w[3], author: w[4], comments: w[5], updated: w[6]}
}

// statusWidth returns the cells the status of a bug takes.
func statusWidth(r row) int {
	if r.blocked {
		return style.WarnWidth(blockedText)
	}
	return style.StatusWidth(r.excerpt.Status)
}

// titleWidth returns the cells the title of a bug takes in full: the title and
// its labels with their names.
func titleWidth(r row) int {
	w := ansi.StringWidth(r.title)
	if len(r.excerpt.Labels) > 0 {
		w += titleGap + ui.LabelsWidth(r.excerpt.Labels)
	}
	return w
}

// View shows the query on top, the bugs, and at the bottom of the screen how
// many they are, or which ones show when they don't all fit.
func (m *Model) View(width, height int) string {
	theme := m.env.Theme
	keys := keymap.BugList
	query := theme.Dim.Render(m.query)
	switch {
	case !m.loaded:
		return "loading…"
	case m.err != nil:
		return query + "\n" + theme.Err.Render(m.err.Error())
	case len(m.rows) == 0:
		return query + "\n\n" + theme.Dim.Render(fmt.Sprintf("No bug matches. Press %s to search, %s to create one.",
			keys.Search.Help().Key, keys.New.Help().Key))
	}

	c := m.layout(width)
	lines := []string{query, m.header(c, width)}
	start, end := m.list.Visible()
	for i := start; i < end; i++ {
		lines = append(lines, m.renderRow(m.rows[i], c, width, i == m.list.Cursor()))
	}
	for len(lines) < height-1 {
		lines = append(lines, "")
	}
	lines = append(lines, theme.Dim.Render(m.position()))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// position tells how many bugs are listed, and which ones show when they don't
// all fit.
func (m *Model) position() string {
	total := component.Count(len(m.rows), "bug")
	start, end := m.list.Visible()
	if start == 0 && end == len(m.rows) {
		return total
	}
	return fmt.Sprintf("%d–%d of %s", start+1, end, total)
}

func (m *Model) header(c columns, width int) string {
	comments := commentsHeader
	if c.comments < len(commentsHeader) {
		comments = shortCommentsHeader
	}
	var cells []string
	for _, col := range []struct {
		w    int
		name string
		fit  func(string, int) string
	}{
		{c.id, idHeader, component.Fit}, {c.status, statusHeader, component.Fit},
		{c.title, titleHeader, component.Fit}, {c.assignees, assigneesHeader, component.Fit},
		{c.author, authorHeader, component.Fit},
		// over the numbers, aligned on the right
		{c.comments, comments, component.FitRight},
		{c.updated, updatedHeader, component.Fit},
	} {
		if col.w > 0 {
			cells = append(cells, col.fit(col.name, col.w))
		}
	}
	return m.env.Theme.Header.Render(component.Fit(strings.Join(cells, " "), width))
}

func (m *Model) renderRow(r row, c columns, width int, selected bool) string {
	theme := m.env.Theme
	base := lipgloss.NewStyle()
	if selected {
		base = theme.Selected
	}
	dim := base.Foreground(theme.Muted)

	person := base.Foreground(theme.PersonColor)

	cells := []string{base.Foreground(theme.IdColor).Render(component.Fit(r.excerpt.Id().Human(), c.id))}
	if c.status > 0 {
		status := theme.Status(r.excerpt.Status, base)
		if r.blocked {
			status = theme.Warn(blockedText, base)
		}
		cells = append(cells, status+base.Render(strings.Repeat(" ", c.status-statusWidth(r))))
	}
	cells = append(cells, m.titleCell(r, c.title, base))
	if c.assignees > 0 {
		cells = append(cells, person.Render(assigneesCell(r.assignees, c.assignees)))
	}
	if c.author > 0 {
		cells = append(cells, person.Render(component.Fit(r.author, c.author)))
	}
	if c.comments > 0 {
		// the description is not a comment
		cells = append(cells, dim.Render(commentsCell(r.excerpt.LenComments-1, c.comments)))
	}
	if c.updated > 0 {
		cells = append(cells, dim.Render(component.Fit(humanize.Time(r.excerpt.EditTime()), c.updated)))
	}

	line := strings.Join(cells, base.Render(" "))
	if pad := width - ansi.StringWidth(line); pad > 0 {
		line += base.Render(strings.Repeat(" ", pad))
	}
	return line
}

// titleCell renders the title of a bug in w cells, and its labels against the
// right edge, for them to line up from a bug to the next. The labels take what
// the title leaves, with their names if they fit. When the title needs the whole
// cell, they take what they need as boxes, half of the cell at most.
func (m *Model) titleCell(r row, w int, base lipgloss.Style) string {
	var labels string
	if n := len(r.excerpt.Labels); n > 0 {
		// a box a label, a space apart
		boxes := 2*n - 1
		room := max(w-ansi.StringWidth(r.title)-titleGap, min(boxes, w/2-titleGap))
		if room > 0 {
			labels = base.Render(strings.Repeat(" ", titleGap)) + m.env.Labels(r.excerpt.Labels, room, base)
		}
	}
	title := base.Render(ansi.Truncate(r.title, max(w-ansi.StringWidth(labels), 0), "…"))
	pad := max(w-ansi.StringWidth(title)-ansi.StringWidth(labels), 0)
	return title + base.Render(strings.Repeat(" ", pad)) + labels
}

// assigneesSep separates the assignees of a bug.
const assigneesSep = ", "

// assigneesCell renders the assignees of a bug in w cells: all of them if they
// fit, or else the first one and how many others.
func assigneesCell(names []string, w int) string {
	all := strings.Join(names, assigneesSep)
	if len(names) <= 1 || ansi.StringWidth(all) <= w {
		return component.Fit(all, w)
	}
	others := fmt.Sprintf(" +%d", len(names)-1)
	return component.Fit(ansi.Truncate(names[0], w-len(others), "…")+others, w)
}

// commentsCell renders a number of comments in w cells: nothing for none, as in
// the first terminal UI, and ∞ for more than the cells hold.
func commentsCell(n, w int) string {
	text := fmt.Sprint(n)
	switch {
	case n <= 0:
		text = ""
	case len(text) > w:
		text = "∞"
	}
	return component.FitRight(text, w)
}
