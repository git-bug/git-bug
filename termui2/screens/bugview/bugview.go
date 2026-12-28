// Package bugview is the screen of a bug: its timeline of comments and events,
// and a sidebar with its status, labels, assignees, dependencies and boards. It
// opens from the list of the bugs, from another bug, or from a board.
package bugview

import (
	"context"
	"fmt"
	"math"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"

	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/ui"
)

// maxSidebarWidth is the widest the sidebar gets, shown beside the timeline when
// the screen is at least wideWidth wide, and under it otherwise.
const (
	maxSidebarWidth = 34
	wideWidth       = 100
)

// gutter separates the timeline from the sidebar beside it, whose sections are
// framed already.
const gutter = "  "

// headerGap is the blank line between the header and what is under it.
const headerGap = 1

// titleLines are the lines the title takes at most in the header.
const titleLines = 2

// Model is the screen of a bug.
type Model struct {
	env    *ui.Env
	staged ui.Staged
	id     entity.Id
	// create is the bug to stage when the screen opens, nil for a bug that
	// exists already
	create *ui.NewBugMsg
	width  int
	height int

	data *data
	err  error
	// loadSeq numbers the loads, to only take the last one: a load running
	// when the screen reads the bug again is outdated
	loadSeq int
	// version counts the loads, for the rendering to follow them
	version int

	// cursor is the stop under the cursor, and timelineStop and sidebarStop
	// the last one of each side, for ← and → to come back to them
	cursor       stop
	timelineStop stop
	sidebarStop  stop
	// offset is the first line of the main column shown, and sideOffset that of
	// the sidebar when it is beside the timeline
	offset     int
	sideOffset int

	markdown markdown
	render   *rendered
}

// New returns the screen of the bug id.
func New(env *ui.Env, id entity.Id) *Model {
	return &Model{
		env:          env,
		id:           id,
		cursor:       firstStop,
		timelineStop: firstStop,
		sidebarStop:  sectionStopOf(statusSection),
	}
}

// NewCreate returns the screen of a new bug, staged when the screen opens.
func NewCreate(env *ui.Env, create ui.NewBugMsg) *Model {
	m := New(env, "")
	m.create = &create
	return m
}

type (
	loadedMsg struct {
		id   entity.Id
		seq  int
		data *data
		err  error
	}
	commentTag struct{}
	editTag    struct{ target entity.CombinedId }
)

// Title names the bug by its id: the title of the bug is in the header of the
// screen, right under the breadcrumb.
func (m *Model) Title() string {
	return m.id.Human()
}

func (m *Model) Keys() help.KeyMap {
	return keymap.Bug
}

func (m *Model) Pending() bool {
	return m.staged.Pending()
}

func (m *Model) Init(ctx context.Context) tea.Cmd {
	m.staged.Reset()
	if m.create != nil {
		b, _, err := m.env.Repo.Bugs().New(ctx, m.create.Title, m.create.Message)
		m.create = nil
		if err != nil {
			m.err = err
			return nil
		}
		m.staged.Add(b)
		m.id = b.Id()
	}

	m.loadSeq++
	env, id, seq := m.env, m.id, m.loadSeq
	return func() tea.Msg {
		d, err := load(ctx, env, id)
		return loadedMsg{id: id, seq: seq, data: d, err: err}
	}
}

// reload reads the bug again, after a change.
func (m *Model) reload(ctx context.Context) {
	m.loadSeq++
	d, err := load(ctx, m.env, m.id)
	m.loaded(d, err)
}

func (m *Model) loaded(d *data, err error) {
	m.err = err
	if err != nil {
		return
	}
	m.data = d
	m.version++
	// a stop may be gone, such as Needed by
	if !d.has(m.timelineStop) {
		m.timelineStop = firstStop
	}
	if !d.has(m.sidebarStop) {
		m.sidebarStop = sectionStopOf(statusSection)
	}
	if m.cursor.kind == sectionStop {
		m.cursor = m.sidebarStop
	} else {
		m.cursor = m.timelineStop
	}
	m.clampOffsets()
}

func (m *Model) Update(ctx context.Context, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.reveal()
		return nil

	case loadedMsg:
		// the screen of another bug may have started it
		if msg.id == m.id && msg.seq == m.loadSeq {
			m.loaded(msg.data, msg.err)
		}
		return nil

	case ui.EditedMsg:
		return m.edited(ctx, msg)

	case ui.RefreshMsg:
		// once loaded: the first load is under way
		if m.data != nil {
			m.reload(ctx)
		}
		return nil

	case tea.KeyPressMsg:
		return m.handleKey(ctx, msg)
	}

	if cmd, ok := apply(ctx, m.env, &m.staged, msg); ok {
		m.reload(ctx)
		return cmd
	}
	return nil
}

func (m *Model) handleKey(ctx context.Context, msg tea.KeyPressMsg) tea.Cmd {
	if !m.ready() {
		return nil
	}
	keys := keymap.Bug
	switch {
	case key.Matches(msg, keys.Down):
		m.move(down)
	case key.Matches(msg, keys.Up):
		m.move(up)
	case key.Matches(msg, keys.PageDown):
		m.page(1)
	case key.Matches(msg, keys.PageUp):
		m.page(-1)
	case key.Matches(msg, keys.Home):
		m.moveTo(func(c *column) int { return 0 }, 0)
	case key.Matches(msg, keys.End):
		m.moveTo(func(c *column) int { return len(c.stops) - 1 }, math.MaxInt)
	case key.Matches(msg, keys.Timeline):
		m.focus(true)
	case key.Matches(msg, keys.Sidebar):
		m.focus(false)

	case key.Matches(msg, keys.Edit):
		return m.edit(ctx, m.cursor)
	case key.Matches(msg, keys.Open):
		return m.open()
	case key.Matches(msg, keys.Comment):
		return ui.EditComment(m.env.Repo, "", commentTag{})
	case key.Matches(msg, keys.Title):
		return m.edit(ctx, stop{kind: titleStop})
	case key.Matches(msg, keys.Status):
		return m.edit(ctx, sectionStopOf(statusSection))
	case key.Matches(msg, keys.Labels):
		return m.edit(ctx, sectionStopOf(labelsSection))
	case key.Matches(msg, keys.Assignees):
		return m.edit(ctx, sectionStopOf(assigneesSection))
	case key.Matches(msg, keys.Dependencies):
		return m.edit(ctx, sectionStopOf(dependenciesSection))
	case key.Matches(msg, keys.Boards):
		return m.edit(ctx, sectionStopOf(boardsSection))
	}
	return nil
}

// edit changes what the stop shows: it opens the editor on a comment, or the
// overlay changing the title or a section, and changes the status right away.
func (m *Model) edit(ctx context.Context, s stop) tea.Cmd {
	var cmd tea.Cmd
	var err error
	switch s.kind {
	case titleStop:
		cmd, err = pickTitle(ctx, m.env, m.id)
	case commentStop:
		c := m.data.comments[s.index]
		return ui.EditComment(m.env.Repo, c.Message, editTag{target: c.CombinedId()})
	case sectionStop:
		switch section(s.index) {
		case statusSection:
			if err := toggleStatus(ctx, m.env, &m.staged, m.id); err != nil {
				return ui.Error(err)
			}
			m.reload(ctx)
		case labelsSection:
			cmd, err = pickLabels(ctx, m.env, m.id)
		case assigneesSection:
			cmd, err = pickAssignees(ctx, m.env, m.id)
		case dependenciesSection:
			cmd, err = pickDependencies(ctx, m.env, m.id)
		case dependentsSection:
			return ui.Status("Needed by changes on the bugs needing this one: open one to change its dependencies")
		case boardsSection:
			cmd, err = pickBoard(ctx, m.env, m.id)
		}
	}
	if err != nil {
		return ui.Error(err)
	}
	return cmd
}

// open opens what the section under the cursor refers to: the bug, the board or
// the person right away, or a picker to choose one when it refers to several.
func (m *Model) open() tea.Cmd {
	if m.cursor.kind != sectionStop {
		return nil
	}
	theme := m.env.Theme
	d := m.data
	var items []component.PickItem
	targets := map[string]tea.Msg{}
	addBug := func(id entity.Id) {
		r := d.related[id]
		items = append(items, component.PickItem{Key: id.String(), Text: id.Human() + " " + r.title, Render: m.relativeLine(r)})
		targets[id.String()] = ui.OpenBugMsg{Id: id}
	}
	addPerson := func(id entity.Id) {
		name := d.names[id]
		items = append(items, component.PickItem{Key: id.String(), Text: name + " " + id.Human(),
			Render: theme.Person.Render(name) + " " + theme.Id.Render(id.Human())})
		targets[id.String()] = ui.OpenIdentityMsg{Id: id}
	}

	switch section(m.cursor.index) {
	case assigneesSection:
		for _, assignee := range d.snap.Assignees {
			addPerson(assignee)
		}
	case participantsSection:
		for _, participant := range d.participants {
			addPerson(participant)
		}
	case dependenciesSection:
		for _, dependency := range d.snap.Dependencies {
			addBug(dependency)
		}
	case dependentsSection:
		for _, dependent := range d.dependents {
			addBug(dependent)
		}
	case boardsSection:
		for _, p := range d.boards {
			items = append(items, component.PickItem{Key: p.id.String(), Text: p.title, Render: m.boardLine(p)})
			targets[p.id.String()] = ui.OpenBoardMsg{Id: p.id}
		}
	}

	switch len(items) {
	case 0:
		return nil
	case 1:
		return ui.Cmd(targets[items[0].Key])
	}
	picker := component.NewPicker(m.env.Theme, "Open", items, func(key string) tea.Msg {
		return targets[key]
	})
	return ui.Cmd(ui.OverlayMsg{Overlay: picker})
}

// edited stages a comment written in the editor.
func (m *Model) edited(ctx context.Context, msg ui.EditedMsg) tea.Cmd {
	if msg.Err != nil {
		return ui.Error(msg.Err)
	}
	if msg.Empty {
		return ui.Status("Empty message, nothing changed")
	}
	b, err := m.env.Repo.Bugs().Resolve(ctx, m.id)
	if err != nil {
		return ui.Error(err)
	}

	switch tag := msg.Tag.(type) {
	case commentTag:
		m.staged.Add(b)
		if _, _, err := b.AddComment(ctx, msg.Message); err != nil {
			return ui.Error(err)
		}
		m.reload(ctx)
		// show the new comment
		m.cursor = stop{kind: commentStop, index: len(m.data.comments) - 1}
		m.reveal()
	case editTag:
		for _, c := range m.data.comments {
			if c.CombinedId() == tag.target && c.Message == msg.Message {
				return ui.Status("Nothing changed")
			}
		}
		m.staged.Add(b)
		if _, err := b.EditComment(ctx, tag.target, msg.Message); err != nil {
			return ui.Error(err)
		}
		m.reload(ctx)
	}
	return nil
}

// ready tells whether the screen has what it renders from: the bug, and its
// size.
func (m *Model) ready() bool {
	return m.data != nil && m.width > 0
}

// wide tells whether the sidebar shows beside the timeline, and not above it.
func (m *Model) wide() bool {
	return m.width >= wideWidth
}

// at returns the column of the cursor, the index of its stop there, and the
// first line of the column shown. Loading keeps the cursor on a stop the screen
// shows.
func (m *Model) at() (*column, int, *int) {
	r := m.rendered()
	c, i, _ := r.locate(m.cursor)
	if c == &r.side {
		return c, i, &m.sideOffset
	}
	return c, i, &m.offset
}

// move moves the cursor down or up its column.
func (m *Model) move(step func(spans []span, sel, offset, h int) (int, int)) {
	c, i, offset := m.at()
	i, *offset = step(c.spans, i, *offset, m.bodyHeight())
	m.setCursor(c.stops[i])
	m.clampOffsets()
}

// moveTo moves the cursor to a stop of its column, chosen by index, and shows
// the column from offset.
func (m *Model) moveTo(index func(c *column) int, offset int) {
	c, _, o := m.at()
	*o = offset
	m.setCursor(c.stops[index(c)])
	m.clampOffsets()
}

// page scrolls the column of the cursor by a screen, up or down, and moves the
// cursor to the first stop shown.
func (m *Model) page(direction int) {
	c, _, offset := m.at()
	*offset += direction * m.bodyHeight()
	m.clampOffsets()
	for i, s := range c.spans {
		if s.end > *offset || i == len(c.spans)-1 {
			m.setCursor(c.stops[i])
			return
		}
	}
}

// focus moves the cursor to the timeline or to the sidebar, where it last was.
func (m *Model) focus(timeline bool) {
	if timeline {
		m.setCursor(m.timelineStop)
	} else {
		m.setCursor(m.sidebarStop)
	}
	m.reveal()
}

// setCursor moves the cursor to a stop, remembering it for its side.
func (m *Model) setCursor(s stop) {
	m.cursor = s
	if s.kind == sectionStop {
		m.sidebarStop = s
	} else {
		m.timelineStop = s
	}
}

// reveal scrolls the column of the cursor the least for its stop to show: all
// of it if it fits, or else as much of it as the screen holds.
func (m *Model) reveal() {
	if !m.ready() {
		return
	}
	c, i, offset := m.at()
	s, h := c.spans[i], m.bodyHeight()
	switch {
	case s.end-s.start > h:
		*offset = min(max(*offset, s.start), s.end-h)
	case s.start < *offset:
		*offset = s.start
	case s.end > *offset+h:
		*offset = s.end - h
	}
	m.clampOffsets()
}

func (m *Model) clampOffsets() {
	if !m.ready() {
		return
	}
	r := m.rendered()
	h := m.bodyHeight()
	m.offset = max(min(m.offset, len(r.main.lines)-h), 0)
	m.sideOffset = max(min(m.sideOffset, len(r.side.lines)-h), 0)
}

// bodyHeight is the height of the columns, below the header.
func (m *Model) bodyHeight() int {
	if m.data == nil {
		return 1
	}
	return max(m.height-lipgloss.Height(m.header(m.width))-headerGap, 1)
}

func (m *Model) View(width, height int) string {
	switch {
	case m.err != nil && m.data == nil:
		return m.env.Theme.Err.Render(m.err.Error())
	case m.data == nil:
		return "loading…"
	}

	r := m.rendered()
	h := m.bodyHeight()
	body := window(r.main.lines, m.offset, h)
	if m.wide() {
		body = lipgloss.JoinHorizontal(lipgloss.Top,
			lipgloss.NewStyle().Width(width-r.sideWidth-lipgloss.Width(gutter)).Height(h).Render(body),
			gutter,
			window(r.side.lines, m.sideOffset, h),
		)
	}

	view := m.header(width) + strings.Repeat("\n", headerGap+1) + body
	if m.err != nil {
		view = lipgloss.JoinVertical(lipgloss.Left, view, m.env.Theme.Err.Render(m.err.Error()))
	}
	return view
}

// window returns the h lines from offset.
func window(lines []string, offset, h int) string {
	end := min(offset+h, len(lines))
	if offset >= end {
		return ""
	}
	return strings.Join(lines[offset:end], "\n")
}

// header renders the title of the bug, framed as the stop it is, and under it
// its status and what describes it.
func (m *Model) header(width int) string {
	theme := m.env.Theme
	d := m.data
	frame := theme.ItemFrame(m.cursor.kind == titleStop).Width(width)
	title := lipgloss.NewStyle().Bold(true).
		Width(width - frame.GetHorizontalFrameSize()).
		MaxHeight(titleLines).
		Render(d.title)
	info := theme.Status(d.snap.Status, lipgloss.NewStyle()) +
		theme.Dim.Render(" · ") + theme.Id.Render(m.id.Human()) +
		theme.Dim.Render(" · opened by ") + theme.Person.Render(d.author) +
		theme.Dim.Render(fmt.Sprintf(" %s · %s", humanize.Time(d.snap.CreateTime), component.Count(len(d.comments)-1, "comment")))
	// aligned with the title, in its frame
	indent := strings.Repeat(" ", frame.GetHorizontalFrameSize())
	return lipgloss.JoinVertical(lipgloss.Left, frame.Render(title), ansi.Truncate(indent+info, width, "…"))
}

// shortName returns the name of an identity, or else its login.
func shortName(i identity.Interface) string {
	if name := i.Name(); name != "" {
		return component.Sanitize(name)
	}
	return component.Sanitize(i.Login())
}

// relativeLine returns what a dependency, or a dependent, shows: its status
// and its title.
func (m *Model) relativeLine(r relative) string {
	theme := m.env.Theme
	if !r.known {
		return theme.Id.Render(r.id.Human()) + theme.Dim.Render(" (unknown)")
	}
	return theme.StatusIcon(r.status, lipgloss.NewStyle()) + " " + theme.Id.Render(r.id.Human()) + " " + r.title
}

// boardLine returns what a board holding the bug shows: its title and the
// column of the bug.
func (m *Model) boardLine(p place) string {
	return p.title + m.env.Theme.Dim.Render(" · "+p.column)
}

// statusLine tells whether the bug is ready to be worked on.
func (m *Model) statusLine() string {
	theme := m.env.Theme
	line := theme.Status(m.data.snap.Status, lipgloss.NewStyle())
	if m.data.snap.Status == common.OpenStatus && len(m.data.snap.Dependencies) > 0 {
		if m.data.ready {
			line += theme.Dim.Render(" · ready")
		} else {
			line += theme.Dim.Render(" · ") + theme.Warn("blocked", lipgloss.NewStyle())
		}
	}
	return line
}
