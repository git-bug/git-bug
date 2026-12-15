package bugview

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/util/timestamp"
)

// rendered is the timeline and the sidebar rendered in lines, for a width and a
// state of the screen.
type rendered struct {
	key renderKey
	// main is the column under the header: the title, which has no line there,
	// then the timeline, and the sidebar under it when the screen is narrow
	main column
	// side is the sidebar when it is beside the timeline, empty otherwise, and
	// sideWidth its width
	side      column
	sideWidth int
}

type renderKey struct {
	width, version int
	cursor         stop
	dark           bool
}

// rendered returns the rendering of the screen in its current state, rendering
// it again only when that state changed.
func (m *Model) rendered() *rendered {
	key := renderKey{
		width:   m.width,
		version: m.version,
		cursor:  m.cursor,
		dark:    m.env.Theme.IsDark,
	}
	if m.render != nil && m.render.key == key {
		return m.render
	}

	r := &rendered{key: key}
	r.main.add(stop{kind: titleStop})
	sections := m.sideSections()
	if m.wide() {
		r.sideWidth = m.sideWidth(sections)
		m.timeline(&r.main, m.width-r.sideWidth-lipgloss.Width(gutter))
		m.sidebar(&r.side, r.sideWidth, sections)
	} else {
		m.timeline(&r.main, m.width)
		m.sidebar(&r.main, m.width, sections)
	}
	m.render = r
	return r
}

// locate returns the column holding the stop and its index there, and whether
// the screen shows it.
func (r *rendered) locate(s stop) (*column, int, bool) {
	for _, c := range []*column{&r.main, &r.side} {
		if i := slices.Index(c.stops, s); i >= 0 {
			return c, i, true
		}
	}
	return nil, 0, false
}

// eventBullet starts the line of an event, the lines it wraps to aligned after
// it. A change of status starts with the icon of the new status instead.
const eventBullet = "•"

// commentIndent is how far the text of a comment is indented under its header,
// aligned with the text of the events.
const commentIndent = 2

// maxTextWidth is the widest the text of a comment wraps at, for its lines to
// stay readable on a wide terminal.
const maxTextWidth = 100

// timeline renders the comments and the events of the bug. A comment stands
// apart, a blank line around it, while the events between two comments follow
// each other line after line. The headers of the comments and the bullets of
// the events align, in the margin of the cursor.
func (m *Model) timeline(c *column, width int) {
	theme := m.env.Theme
	comments := 0
	bullet := theme.Dim.Render(eventBullet)
	// afterComment tells whether the last item rendered is a comment
	afterComment := false

	gap := func() {
		if len(c.lines) > 0 {
			c.lines = append(c.lines, "")
		}
	}
	// event renders an event dim, but for its author and what what renders in
	// color
	event := func(bullet string, author identity.Interface, at timestamp.Timestamp, what string) {
		if afterComment {
			gap()
		}
		afterComment = false
		margin := theme.Item
		indent := lipgloss.Width(bullet) + 1
		text := theme.Person.Render(shortName(author)) + " " + what + theme.Dim.Render(" · "+humanize.Time(at.Time()))
		wrapped := strings.Split(lipgloss.Wrap(text, width-margin.GetHorizontalFrameSize()-indent, " "), "\n")
		for i, line := range wrapped {
			if i == 0 {
				wrapped[i] = bullet + " " + line
			} else {
				wrapped[i] = strings.Repeat(" ", indent) + line
			}
		}
		c.lines = append(c.lines, strings.Split(margin.Render(strings.Join(wrapped, "\n")), "\n")...)
	}
	comment := func(item *bug.CommentTimelineItem, verb string) {
		gap()
		c.add(stop{kind: commentStop, index: comments}, m.comment(comments, width, item, verb)...)
		comments++
		afterComment = true
	}
	dim := theme.Dim.Render

	for _, item := range m.data.snap.Timeline {
		switch item := item.(type) {
		case *bug.CreateTimelineItem:
			comment(&item.CommentTimelineItem, "opened")
		case *bug.AddCommentTimelineItem:
			comment(&item.CommentTimelineItem, "commented")
		case *bug.LabelChangeTimelineItem:
			event(bullet, item.Author, item.UnixTime, m.change("added", m.labels(item.Added), "removed", m.labels(item.Removed)))
		case *bug.SetStatusTimelineItem:
			what := "reopened the bug"
			if item.Status == common.ClosedStatus {
				what = "closed the bug"
			}
			event(theme.StatusIcon(item.Status, lipgloss.NewStyle()), item.Author, item.UnixTime, dim(what))
		case *bug.SetTitleTimelineItem:
			event(bullet, item.Author, item.UnixTime, dim("changed the title from "+strconv.Quote(component.Sanitize(item.Was))+" to ")+
				lipgloss.NewStyle().Bold(true).Render(strconv.Quote(component.Sanitize(item.Title))))
		case *bug.AssigneeChangeTimelineItem:
			event(bullet, item.Author, item.UnixTime, m.change("assigned", m.names(item.Added), "unassigned", m.names(item.Removed)))
		case *bug.DependencyChangeTimelineItem:
			event(bullet, item.Author, item.UnixTime, m.change("added", m.dependencies(item.Added), "removed", m.dependencies(item.Removed)))
		}
	}
}

// comment renders the comment index in width cells: its header, a rule to the
// edge after it, then a blank line and its text indented, all of it in the
// margin of the cursor.
func (m *Model) comment(index, width int, c *bug.CommentTimelineItem, verb string) []string {
	theme := m.env.Theme
	frame := theme.ItemFrame(m.cursor == stop{kind: commentStop, index: index}).Width(width)
	inner := width - frame.GetHorizontalFrameSize()
	indent := lipgloss.NewStyle().PaddingLeft(commentIndent)

	head := theme.Person.Bold(true).Render(shortName(c.Author)) +
		theme.Dim.Render(" "+verb+" · "+humanize.Time(c.CreatedAt.Time()))
	if c.Edited() {
		head += theme.Dim.Render(" · edited")
	}
	head = ansi.Truncate(head, inner, "…")
	if rest := inner - ansi.StringWidth(head) - 1; rest > 0 {
		head += " " + lipgloss.NewStyle().Foreground(theme.Subtle).Render(strings.Repeat("─", rest))
	}

	body := theme.Dim.Render("No description.")
	if !c.MessageIsEmpty() {
		body = m.markdown.render(component.Sanitize(c.Message), min(inner-commentIndent, maxTextWidth), theme)
	}
	return strings.Split(frame.Render(head+"\n\n"+indent.Render(body)), "\n")
}

// change tells what an event added and removed, each after its verb, leaving
// out what is empty. The words are dim, what changed in color.
func (m *Model) change(addVerb, added, removeVerb, removed string) string {
	dim := m.env.Theme.Dim.Render
	var parts []string
	if added != "" {
		parts = append(parts, dim(addVerb+" ")+added)
	}
	if removed != "" {
		parts = append(parts, dim(removeVerb+" ")+removed)
	}
	return strings.Join(parts, dim(" and "))
}

// labels renders labels, empty if there are none.
func (m *Model) labels(labels []common.Label) string {
	rendered := make([]string, len(labels))
	for i, l := range labels {
		rendered[i] = m.env.Label(l, lipgloss.NewStyle())
	}
	return strings.Join(rendered, m.env.Theme.Dim.Render(", "))
}

// dependencies renders the bugs ids, after the noun naming them, empty if
// there are none.
func (m *Model) dependencies(ids []entity.Id) string {
	if len(ids) == 0 {
		return ""
	}
	lines := make([]string, len(ids))
	for i, id := range ids {
		lines[i] = m.relativeLine(m.data.related[id])
	}
	noun := "the dependency "
	if len(ids) > 1 {
		noun = "the dependencies "
	}
	return m.env.Theme.Dim.Render(noun) + strings.Join(lines, m.env.Theme.Dim.Render(", "))
}

// names renders the names of the identities ids, empty if there are none.
func (m *Model) names(ids []entity.Id) string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = m.env.Theme.Person.Render(m.data.names[id])
	}
	return strings.Join(names, m.env.Theme.Dim.Render(", "))
}

// sideSection is a section of the sidebar: a heading over entries, one a line.
type sideSection struct {
	sec section
	// stops tells whether the cursor stops on the section, to change it
	stops   bool
	heading string
	entries []string
}

// maxParticipants is the most lines the participants take: past it, the last
// one tells how many more there are.
const maxParticipants = 5

// sideSections returns what the sidebar shows: what describes the bug, in
// sections the cursor stops on, whose heading tells the key changing it, then
// the participants.
func (m *Model) sideSections() []sideSection {
	theme := m.env.Theme
	d := m.data
	keys := keymap.Bug

	heading := func(name string, k key.Binding) string {
		h := theme.Header.Render(name)
		if k.Enabled() {
			h += theme.Dim.Render(" " + k.Help().Key)
		}
		return h
	}

	var labels []string
	for _, l := range d.snap.Labels {
		labels = append(labels, m.env.Label(l, lipgloss.NewStyle()))
	}
	var assignees []string
	for _, assignee := range d.snap.Assignees {
		assignees = append(assignees, theme.Person.Render(d.names[assignee]))
	}
	var dependencies []string
	for _, dependency := range d.snap.Dependencies {
		dependencies = append(dependencies, m.relativeLine(d.related[dependency]))
	}
	sections := []sideSection{
		{sec: statusSection, stops: true, heading: heading("STATUS", keys.Status), entries: []string{m.statusLine()}},
		{sec: labelsSection, stops: true, heading: heading("LABELS", keys.Labels), entries: labels},
		{sec: assigneesSection, stops: true, heading: heading("ASSIGNEES", keys.Assignees), entries: assignees},
		{sec: dependenciesSection, stops: true, heading: heading("DEPENDENCIES", keys.Dependencies), entries: dependencies},
	}

	if len(d.dependents) > 0 {
		var dependents []string
		for _, dependent := range d.dependents {
			dependents = append(dependents, m.relativeLine(d.related[dependent]))
		}
		// changed on the bugs needing this one
		sections = append(sections, sideSection{sec: dependentsSection, stops: true, heading: heading("NEEDED BY", key.NewBinding(key.WithDisabled())), entries: dependents})
	}

	var boards []string
	for _, p := range d.boards {
		boards = append(boards, m.boardLine(p))
	}
	shown, more := d.participants, 0
	if len(shown) > maxParticipants {
		shown, more = shown[:maxParticipants-1], len(shown)-maxParticipants+1
	}
	var participants []string
	for _, p := range shown {
		participants = append(participants, theme.Person.Render(p))
	}
	if more > 0 {
		participants = append(participants, theme.Dim.Render("+"+strconv.Itoa(more)+" more"))
	}
	return append(sections,
		sideSection{sec: boardsSection, stops: true, heading: heading("BOARDS", keys.Boards), entries: boards},
		sideSection{heading: theme.Header.Render("PARTICIPANTS"), entries: participants},
	)
}

// sideWidth returns the width of the sidebar beside the timeline: that of its
// widest heading or entry, maxSidebarWidth at most, the longer entries then cut.
func (m *Model) sideWidth(sections []sideSection) int {
	w := 0
	for _, s := range sections {
		w = max(w, ansi.StringWidth(s.heading))
		for _, entry := range s.entries {
			w = max(w, ansi.StringWidth(entry))
		}
	}
	return min(w+m.env.Theme.Item.GetHorizontalFrameSize(), maxSidebarWidth)
}

// sidebar renders the sections in width cells, a blank line apart, each entry
// cut to fit. Each section the cursor stops on is framed on its left.
func (m *Model) sidebar(c *column, width int, sections []sideSection) {
	theme := m.env.Theme
	for _, s := range sections {
		if len(c.lines) > 0 && c.lines[len(c.lines)-1] != "" {
			c.lines = append(c.lines, "")
		}
		frame := theme.ItemFrame(s.stops && m.cursor == sectionStopOf(s.sec)).Width(width)
		inner := width - frame.GetHorizontalFrameSize()
		lines := []string{s.heading}
		if len(s.entries) == 0 {
			lines = append(lines, theme.Dim.Render("none"))
		}
		for _, entry := range s.entries {
			lines = append(lines, ansi.Truncate(entry, inner, "…"))
		}
		rendered := strings.Split(frame.Render(strings.Join(lines, "\n")), "\n")
		if s.stops {
			c.add(sectionStopOf(s.sec), rendered...)
		} else {
			c.lines = append(c.lines, rendered...)
		}
	}
}
