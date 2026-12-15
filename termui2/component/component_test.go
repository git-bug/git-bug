package component

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/style"
)

func TestList(t *testing.T) {
	press := func(l *List, keys ...rune) {
		for _, k := range keys {
			l.Update(tea.KeyPressMsg{Code: k}, keymap.List)
		}
	}

	t.Run("scrolls to keep the cursor shown", func(t *testing.T) {
		var l List
		l.SetLen(10)
		l.SetHeight(3)
		press(&l, tea.KeyDown, tea.KeyDown, tea.KeyDown)
		require.Equal(t, 3, l.Cursor())
		start, end := l.Visible()
		require.Equal(t, [2]int{1, 4}, [2]int{start, end})

		press(&l, tea.KeyEnd)
		start, end = l.Visible()
		require.Equal(t, [2]int{7, 10}, [2]int{start, end})
		press(&l, tea.KeyHome)
		require.Equal(t, 0, l.Cursor())
	})

	t.Run("turns the pages with the arrows, the cursor keeping its place", func(t *testing.T) {
		var l List
		l.SetLen(10)
		l.SetHeight(3)
		// shown returns the bounds of the items shown, and the cursor
		shown := func() [3]int {
			start, end := l.Visible()
			return [3]int{start, end, l.Cursor()}
		}

		press(&l, tea.KeyDown, tea.KeyRight)
		require.Equal(t, [3]int{3, 6, 4}, shown())
		press(&l, tea.KeyRight)
		require.Equal(t, [3]int{6, 9, 7}, shown())
		press(&l, tea.KeyRight)
		require.Equal(t, [3]int{7, 10, 9}, shown(), "the last page ends on the last item")
		press(&l, tea.KeyRight)
		require.Equal(t, [3]int{7, 10, 9}, shown())

		press(&l, tea.KeyLeft)
		require.Equal(t, [3]int{4, 7, 6}, shown())
		press(&l, tea.KeyLeft)
		require.Equal(t, [3]int{1, 4, 3}, shown())
		press(&l, tea.KeyLeft)
		require.Equal(t, [3]int{0, 3, 0}, shown(), "the first page starts on the first item")
	})

	t.Run("keeps the cursor on an item when the list shrinks", func(t *testing.T) {
		var l List
		l.SetLen(10)
		l.SetHeight(4)
		l.SetCursor(9)
		l.SetLen(2)
		require.Equal(t, 1, l.Cursor())
		start, end := l.Visible()
		require.Equal(t, [2]int{0, 2}, [2]int{start, end})
	})

	t.Run("has no cursor when empty", func(t *testing.T) {
		var l List
		l.SetHeight(4)
		press(&l, tea.KeyDown)
		require.Equal(t, -1, l.Cursor())
	})
}

func TestPicker(t *testing.T) {
	theme := style.New(true)
	items := []PickItem{
		{Key: "bug", Text: "bug", Selected: true},
		{Key: "perf", Text: "performance"},
		{Key: "doc", Text: "documentation"},
	}

	// run feeds the keys to the picker, and returns what it delivered once
	// closed, nil while it is open.
	run := func(p *Picker, keys ...tea.KeyPressMsg) tea.Msg {
		p.Init()
		p.View(80, 24)
		for _, k := range keys {
			cmd, done := p.Update(k)
			if done {
				if cmd == nil {
					return "canceled"
				}
				return cmd()
			}
		}
		return nil
	}
	text := func(s string) []tea.KeyPressMsg {
		var keys []tea.KeyPressMsg
		for _, r := range s {
			keys = append(keys, tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		return keys
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	down := tea.KeyPressMsg{Code: tea.KeyDown}
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}

	t.Run("picks the item under the cursor, after filtering", func(t *testing.T) {
		p := NewPicker(theme, "Pick", items, func(key string) tea.Msg { return key })
		require.Equal(t, "doc", run(p, append(text("doc"), enter)...))
	})

	t.Run("filters on letters in order, case ignored", func(t *testing.T) {
		p := NewPicker(theme, "Pick", items, func(key string) tea.Msg { return key })
		run(p, text("DCMT")...)
		view := ansi.Strip(p.View(80, 24))
		require.Contains(t, view, "documentation")
		require.NotContains(t, view, "performance")
	})

	t.Run("lists the items containing the filter first", func(t *testing.T) {
		// performance has the letters of "on" in order, documentation ends with it
		p := NewPicker(theme, "Pick", items, func(key string) tea.Msg { return key })
		require.Equal(t, "doc", run(p, append(text("on"), enter)...))
	})

	t.Run("toggles with space, which doesn't type in the filter", func(t *testing.T) {
		p := NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys })
		require.Equal(t, []string{"bug", "perf"}, run(p, down, space, enter))

		p = NewPicker(theme, "Pick", items, func(key string) tea.Msg { return key })
		run(p, text("per f")...)
		require.Contains(t, ansi.Strip(p.View(80, 24)), "/ perf")
	})

	t.Run("toggles items, and saves them all", func(t *testing.T) {
		p := NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys })
		require.Equal(t, []string{"perf"}, run(p, tab, down, tab, enter))
	})

	t.Run("toggles the item under the cursor on enter, until tab is used", func(t *testing.T) {
		p := NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys })
		require.Equal(t, []string{"bug", "perf"}, run(p, down, enter))

		p = NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys })
		require.Equal(t, []string{"bug", "perf"}, run(p, down, tab, down, enter))
	})

	t.Run("creates an item named as the filter", func(t *testing.T) {
		p := NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys }).AllowNew()
		require.Equal(t, []string{"bug", "urgent"}, run(p, append(text("urgent"), enter)...))
	})

	t.Run("offers the creation after the items matching the filter", func(t *testing.T) {
		p := NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys }).AllowNew()
		require.Equal(t, []string{"bug", "perf"}, run(p, append(text("perfor"), enter)...))

		p = NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys }).AllowNew()
		require.Equal(t, []string{"bug", "perfor"}, run(p, append(text("perfor"), down, enter)...))
	})

	t.Run("offers no creation for a name taken", func(t *testing.T) {
		p := NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys }).AllowNew()
		run(p, text("BUG")...)
		require.NotContains(t, ansi.Strip(p.View(80, 24)), "create")
	})

	t.Run("cancels with escape", func(t *testing.T) {
		p := NewMultiPicker(theme, "Pick", items, func(keys []string) tea.Msg { return keys })
		require.Equal(t, "canceled", run(p, tab, esc))
	})
}

func TestPrompt(t *testing.T) {
	theme := style.New(true)
	up := tea.KeyPressMsg{Code: tea.KeyUp}
	down := tea.KeyPressMsg{Code: tea.KeyDown}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}

	t.Run("browses the history and comes back to the text typed", func(t *testing.T) {
		p := NewPrompt(theme, "Search", "typed", func(s string) tea.Msg { return s }).
			WithHistory([]string{"first", "second"})
		p.Update(up)
		p.Update(up)
		cmd, done := p.Update(enter)
		require.True(t, done)
		require.Equal(t, "first", cmd())

		p = NewPrompt(theme, "Search", "typed", func(s string) tea.Msg { return s }).
			WithHistory([]string{"first", "second"})
		p.Update(up)
		p.Update(down)
		cmd, _ = p.Update(enter)
		require.Equal(t, "typed", cmd())
	})

	t.Run("doesn't validate an invalid text", func(t *testing.T) {
		errEmpty := errors.New("empty")
		p := NewPrompt(theme, "Title", "", func(s string) tea.Msg { return s }).
			WithValidate(func(s string) error {
				if s == "" {
					return errEmpty
				}
				return nil
			})
		_, done := p.Update(enter)
		require.False(t, done)
		require.Contains(t, ansi.Strip(p.View(80, 24)), errEmpty.Error())
	})
}

func TestLayoutTable(t *testing.T) {
	// a table of an id, a title growing first, then a name and a date, hidden
	// in that order when the table is narrow
	columns := []TableColumn{
		{Min: 7, Max: 7},
		{Min: 20, Max: 40, First: true},
		{Min: 10, Max: 16, Drop: 1},
		{Min: 12, Max: 12, Drop: 2},
	}
	// minimums, with the spaces between the columns
	const minimums = 7 + 20 + 10 + 12 + 3

	t.Run("gives each column its minimum", func(t *testing.T) {
		require.Equal(t, []int{7, 20, 10, 12}, LayoutTable(minimums, columns))
	})

	t.Run("hides columns in their drop order when the minimums don't fit", func(t *testing.T) {
		// the title takes the room of the date, less a cell
		require.Equal(t, []int{7, 32, 10, 0}, LayoutTable(minimums-1, columns))
		// then that of the name
		require.Equal(t, []int{7, 29, 0, 0}, LayoutTable(7+20+10, columns))
	})

	t.Run("shrinks the first columns when nothing else can go", func(t *testing.T) {
		require.Equal(t, []int{7, 5, 0, 0}, LayoutTable(13, columns))
	})

	t.Run("grows the first columns first, then the others", func(t *testing.T) {
		require.Equal(t, []int{7, 30, 10, 12}, LayoutTable(minimums+10, columns))
		require.Equal(t, []int{7, 40, 13, 12}, LayoutTable(minimums+23, columns))
	})

	t.Run("grows the other columns whole, the lowest drop first", func(t *testing.T) {
		others := []TableColumn{
			{Min: 20, Max: 20, First: true},
			{Min: 10, Max: 16, Drop: 2},
			{Min: 3, Max: 10, Drop: 1},
		}
		// minimums, with the spaces between the columns
		const minimums = 20 + 10 + 3 + 2
		// the last column grows first, whole, and the second one gets what
		// remains
		require.Equal(t, []int{20, 12, 10}, LayoutTable(minimums+9, others))
		// the last column doesn't fit whole: the second one, which does, grows
		// rather than both falling short
		require.Equal(t, []int{20, 16, 3}, LayoutTable(minimums+6, others))
	})

	t.Run("leaves the room past every maximum at the end", func(t *testing.T) {
		require.Equal(t, []int{7, 40, 16, 12}, LayoutTable(200, columns))
	})

	t.Run("hides a column with no width at all", func(t *testing.T) {
		withEmpty := append([]TableColumn{{}}, columns...)
		require.Equal(t, []int{0, 7, 20, 10, 12}, LayoutTable(minimums, withEmpty))
	})
}
