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
	// side is the sidebar when it is beside the timeline, empty otherwise
	side column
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
	if m.wide() {
		m.timeline(&r.main, m.width-sidebarWidth-lipgloss.Width(gutter))
		m.sidebar(&r.side, sidebarWidth)
	} else {
		m.timeline(&r.main, m.width)
		m.sidebar(&r.main, m.width)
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

// commentIndent is how far the text of a comment is indented under its
// header, as in the first terminal UI.
const commentIndent = 4

// timeline renders the comments and the events of the bug, a blank line
// between two of them. Their headers align, in the margin of the cursor.
func (m *Model) timeline(c *column, width int) {
	theme := m.env.Theme
	comments := 0
	bullet := theme.Dim.Render(eventBullet)

	gap := func() {
		if len(c.lines) > 0 {
			c.lines = append(c.lines, "")
		}
	}
	event := func(bullet string, author identity.Interface, at timestamp.Timestamp, what string) {
		gap()
		margin := theme.Item
		indent := lipgloss.Width(bullet) + 1
		text := theme.Person.Render(shortName(author)) + " " + what + theme.Dim.Render(" · "+humanize.Time(at.Time()))
		wrapped := strings.Split(ansi.Wrap(text, width-margin.GetHorizontalFrameSize()-indent, " "), "\n")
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
	}

	for _, item := range m.data.snap.Timeline {
		switch item := item.(type) {
		case *bug.CreateTimelineItem:
			comment(&item.CommentTimelineItem, "opened")
		case *bug.AddCommentTimelineItem:
			comment(&item.CommentTimelineItem, "commented")
		case *bug.LabelChangeTimelineItem:
			event(bullet, item.Author, item.UnixTime, m.labelChange(item.Added, item.Removed))
		case *bug.SetStatusTimelineItem:
			what := "reopened the bug"
			if item.Status == common.ClosedStatus {
				what = "closed the bug"
			}
			event(theme.StatusIcon(item.Status, lipgloss.NewStyle()), item.Author, item.UnixTime, what)
		case *bug.SetTitleTimelineItem:
			event(bullet, item.Author, item.UnixTime, "changed the title from "+
				theme.Dim.Render(strconv.Quote(component.Sanitize(item.Was)))+" to "+
				lipgloss.NewStyle().Bold(true).Render(strconv.Quote(component.Sanitize(item.Title))))
		case *bug.AssigneeChangeTimelineItem:
			event(bullet, item.Author, item.UnixTime, m.assigneeChange(item.Added, item.Removed))
		case *bug.AddDependencyTimelineItem:
			event(bullet, item.Author, item.UnixTime, "added the dependency "+m.relativeLine(m.data.related[item.Dependency]))
		case *bug.RemoveDependencyTimelineItem:
			event(bullet, item.Author, item.UnixTime, "removed the dependency "+m.relativeLine(m.data.related[item.Dependency]))
		}
	}
}

// comment renders the comment index in width cells: its header, a blank line,
// then its text indented, all of it in the margin of the cursor.
func (m *Model) comment(index, width int, c *bug.CommentTimelineItem, verb string) []string {
	theme := m.env.Theme
	frame := theme.ItemFrame(m.cursor == stop{kind: commentStop, index: index}).Width(width)
	indent := lipgloss.NewStyle().PaddingLeft(commentIndent)

	head := theme.Person.Bold(true).Render(shortName(c.Author)) +
		theme.Dim.Render(" "+verb+" "+humanize.Time(c.CreatedAt.Time()))
	if c.Edited() {
		head += theme.Dim.Render(" · edited")
	}
	body := theme.Dim.Render("No description.")
	if !c.MessageIsEmpty() {
		body = m.markdown.render(component.Sanitize(c.Message), width-frame.GetHorizontalFrameSize()-commentIndent, theme)
	}
	return strings.Split(frame.Render(head+"\n\n"+indent.Render(body)), "\n")
}

func (m *Model) labelChange(added, removed []common.Label) string {
	var parts []string
	if len(added) > 0 {
		parts = append(parts, "added "+m.labels(added))
	}
	if len(removed) > 0 {
		parts = append(parts, "removed "+m.labels(removed))
	}
	return strings.Join(parts, " and ")
}

func (m *Model) labels(labels []common.Label) string {
	rendered := make([]string, len(labels))
	for i, l := range labels {
		rendered[i] = m.env.Label(l, lipgloss.NewStyle())
	}
	return strings.Join(rendered, ", ")
}

func (m *Model) assigneeChange(added, removed []entity.Id) string {
	var parts []string
	if len(added) > 0 {
		parts = append(parts, "assigned "+m.names(added))
	}
	if len(removed) > 0 {
		parts = append(parts, "unassigned "+m.names(removed))
	}
	return strings.Join(parts, " and ")
}

func (m *Model) names(ids []entity.Id) string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = m.env.Theme.Person.Render(m.data.names[id])
	}
	return strings.Join(names, ", ")
}

// sidebar renders what describes the bug in sections, one entry a line. Each
// section the cursor stops on is framed on its left, and its heading tells the
// key changing it.
func (m *Model) sidebar(c *column, width int) {
	theme := m.env.Theme
	d := m.data
	keys := keymap.Bug

	// gap puts a blank line before what follows, unless there is one
	gap := func() {
		if len(c.lines) > 0 && c.lines[len(c.lines)-1] != "" {
			c.lines = append(c.lines, "")
		}
	}
	section := func(sec section, name string, k key.Binding, entries ...string) {
		gap()
		frame := theme.ItemFrame(m.cursor == sectionStopOf(sec)).Width(width)
		inner := width - frame.GetHorizontalFrameSize()
		heading := theme.Header.Render(name)
		if k.Enabled() {
			heading += theme.Dim.Render(" " + k.Help().Key)
		}
		lines := []string{heading}
		if len(entries) == 0 {
			lines = append(lines, theme.Dim.Render("none"))
		}
		for _, entry := range entries {
			lines = append(lines, ansi.Truncate(entry, inner, "…"))
		}
		c.add(sectionStopOf(sec), strings.Split(frame.Render(strings.Join(lines, "\n")), "\n")...)
	}

	section(statusSection, "STATUS", keys.Status, m.statusLine())

	var labels []string
	for _, l := range d.snap.Labels {
		labels = append(labels, m.env.Label(l, lipgloss.NewStyle()))
	}
	section(labelsSection, "LABELS", keys.Labels, labels...)

	var assignees []string
	for _, assignee := range d.snap.Assignees {
		assignees = append(assignees, theme.Person.Render(d.names[assignee]))
	}
	section(assigneesSection, "ASSIGNEES", keys.Assignees, assignees...)

	var dependencies []string
	for _, dependency := range d.snap.Dependencies {
		dependencies = append(dependencies, m.relativeLine(d.related[dependency]))
	}
	section(dependenciesSection, "DEPENDENCIES", keys.Dependencies, dependencies...)

	if len(d.dependents) > 0 {
		var dependents []string
		for _, dependent := range d.dependents {
			dependents = append(dependents, m.relativeLine(d.related[dependent]))
		}
		// changed on the bugs needing this one
		section(dependentsSection, "NEEDED BY", key.NewBinding(key.WithDisabled()), dependents...)
	}

	var boards []string
	for _, p := range d.boards {
		boards = append(boards, m.boardLine(p))
	}
	section(boardsSection, "BOARDS", keys.Boards, boards...)

	// not a stop: aligned with the content of the sections
	gap()
	indent := lipgloss.NewStyle().PaddingLeft(theme.Item.GetHorizontalFrameSize())
	var participants []string
	for _, p := range d.participants {
		participants = append(participants, theme.Person.Render(p))
	}
	wrapped := ansi.Wrap(strings.Join(participants, ", "), width-indent.GetHorizontalFrameSize(), " ")
	c.lines = append(c.lines, strings.Split(indent.Render(theme.Header.Render("PARTICIPANTS")+"\n"+wrapped), "\n")...)
}
