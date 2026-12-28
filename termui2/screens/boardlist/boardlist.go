// Package boardlist is the screen listing the boards of the repository, the
// first one of the boards section of the terminal UI.
package boardlist

import (
	"cmp"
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

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/ui"
)

// Model is the screen listing the boards.
type Model struct {
	env    *ui.Env
	width  int
	height int

	rows    []row
	list    component.List
	loaded  bool
	err     error
	loadSeq int
}

// row is what the line of a board shows.
type row struct {
	id          entity.Id
	title       string
	description string
	columns     int
	items       int
	edited      time.Time
}

type loadedMsg struct {
	seq  int
	rows []row
	err  error
}

// New returns the screen listing the boards.
func New(env *ui.Env) *Model {
	return &Model{env: env}
}

func (m *Model) Title() string {
	return "Boards"
}

func (m *Model) Keys() help.KeyMap {
	return keymap.BoardList
}

// Pending is false: the screen changes nothing.
func (m *Model) Pending() bool {
	return false
}

func (m *Model) Init(ctx context.Context) tea.Cmd {
	return m.load(ctx)
}

// load lists the boards, the most recently changed first.
func (m *Model) load(ctx context.Context) tea.Cmd {
	m.loadSeq++
	seq, env := m.loadSeq, m.env
	return func() tea.Msg {
		var rows []row
		for _, id := range env.Repo.Boards().AllIds() {
			snap, err := env.Repo.Boards().ResolveSnapshot(ctx, id)
			if err != nil {
				return loadedMsg{seq: seq, err: err}
			}
			rows = append(rows, row{
				id:          id,
				title:       component.Sanitize(snap.Title),
				description: component.Sanitize(component.OneLine(snap.Description)),
				columns:     len(snap.Columns),
				items:       len(snap.Items),
				edited:      snap.EditTime(),
			})
		}
		// the most recently changed first
		slices.SortFunc(rows, func(a, b row) int {
			return cmp.Or(b.edited.Compare(a.edited), cmp.Compare(a.id, b.id))
		})
		return loadedMsg{seq: seq, rows: rows}
	}
}

func (m *Model) Update(ctx context.Context, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.list.SetHeight(m.height - 2)
	case ui.RefreshMsg:
		return m.load(ctx)
	case loadedMsg:
		if msg.seq != m.loadSeq {
			return nil
		}
		m.loaded, m.err = true, msg.err
		if msg.err == nil {
			current := m.current()
			m.rows = msg.rows
			m.list.SetLen(len(m.rows))
			if i := slices.IndexFunc(m.rows, func(r row) bool { return r.id == current }); i >= 0 {
				m.list.SetCursor(i)
			}
		}
	case tea.KeyPressMsg:
		keys := keymap.BoardList
		if m.list.Update(msg, keys.List) {
			return nil
		}
		if key.Matches(msg, keys.Open) && m.current() != "" {
			return ui.Cmd(ui.OpenBoardMsg{Id: m.current()})
		}
	}
	return nil
}

// current returns the board under the cursor, empty if there is none.
func (m *Model) current() entity.Id {
	i := m.list.Cursor()
	if i < 0 || i >= len(m.rows) {
		return ""
	}
	return m.rows[i].id
}

func (m *Model) View(width, _ int) string {
	theme := m.env.Theme
	switch {
	case !m.loaded:
		return "loading…"
	case m.err != nil:
		return theme.Err.Render(m.err.Error())
	case len(m.rows) == 0:
		return theme.Dim.Render("There is no board in this repository.")
	}

	widths := m.layout(width)
	titleWidth, columnsWidth, itemsWidth, updatedWidth := widths[0], widths[1], widths[2], widths[3]
	header := []string{component.Fit(titleHeader, titleWidth)}
	if columnsWidth > 0 {
		header = append(header, component.FitRight(columnsHeader, columnsWidth))
	}
	if itemsWidth > 0 {
		header = append(header, component.FitRight(itemsHeader, itemsWidth))
	}
	if updatedWidth > 0 {
		header = append(header, component.Fit(updatedHeader, updatedWidth))
	}
	lines := []string{
		theme.Dim.Render(component.Count(len(m.rows), "board")),
		theme.Header.Render(component.Fit(strings.Join(header, " "), width)),
	}

	start, end := m.list.Visible()
	for i := start; i < end; i++ {
		r := m.rows[i]
		base := lipgloss.NewStyle()
		if i == m.list.Cursor() {
			base = theme.Selected
		}
		dim := base.Foreground(theme.Muted)

		title := base.Bold(true).Render(ansi.Truncate(r.title, titleWidth, "…"))
		if room := titleWidth - ansi.StringWidth(title) - ansi.StringWidth(descriptionSep); r.description != "" && room > 0 {
			title += dim.Render(descriptionSep + ansi.Truncate(r.description, room, "…"))
		}
		if pad := titleWidth - ansi.StringWidth(title); pad > 0 {
			title += base.Render(strings.Repeat(" ", pad))
		}

		cells := []string{title}
		if columnsWidth > 0 {
			cells = append(cells, dim.Render(component.FitRight(fmt.Sprint(r.columns), columnsWidth)))
		}
		if itemsWidth > 0 {
			cells = append(cells, dim.Render(component.FitRight(fmt.Sprint(r.items), itemsWidth)))
		}
		if updatedWidth > 0 {
			cells = append(cells, dim.Render(component.Fit(humanize.Time(r.edited), updatedWidth)))
		}
		line := strings.Join(cells, base.Render(" "))
		if pad := width - ansi.StringWidth(line); pad > 0 {
			line += base.Render(strings.Repeat(" ", pad))
		}
		lines = append(lines, line)
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// The headers of the columns.
const (
	titleHeader   = "TITLE"
	columnsHeader = "COLUMNS"
	itemsHeader   = "ITEMS"
	updatedHeader = "UPDATED"
)

// minTitleWidth is the narrowest the title gets, before columns hide.
const minTitleWidth = 30

// descriptionSep separates the title of a board from its description.
const descriptionSep = " · "

// layout returns the widths of the columns for the boards listed, from their
// headers and from what they hold: the title, the counts of columns and of
// items, and the date of the last change. The title grows first, and the
// columns hide from the right when the table is narrow.
func (m *Model) layout(width int) []int {
	title, columns, items, updated := len(titleHeader), len(columnsHeader), len(itemsHeader), len(updatedHeader)
	for _, r := range m.rows {
		w := ansi.StringWidth(r.title)
		if r.description != "" {
			w += ansi.StringWidth(descriptionSep) + ansi.StringWidth(r.description)
		}
		title = max(title, w)
		columns = max(columns, len(fmt.Sprint(r.columns)))
		items = max(items, len(fmt.Sprint(r.items)))
		updated = max(updated, len(humanize.Time(r.edited)))
	}
	return component.LayoutTable(width, []component.TableColumn{
		{Min: minTitleWidth, Max: title, First: true},
		{Min: columns, Max: columns, Drop: 1},
		{Min: items, Max: items, Drop: 2},
		{Min: updated, Max: updated, Drop: 3},
	})
}
