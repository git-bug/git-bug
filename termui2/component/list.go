// Package component holds the building blocks of the screens of the terminal UI,
// which know nothing of the entities: a scrolling list, a picker, a prompt and a
// confirmation.
package component

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/git-bug/git-bug/termui2/keymap"
)

// List is the scrolling state of a list too long to show at once: the item under
// the cursor and the first one shown. It renders nothing: the screen renders the
// items between Visible's bounds, which keeps a long list cheap to show.
type List struct {
	len    int
	height int
	cursor int
	offset int
}

// SetLen sets the number of items, keeping the cursor on one of them.
func (l *List) SetLen(n int) {
	l.len = n
	l.clamp()
}

// Len returns the number of items.
func (l *List) Len() int {
	return l.len
}

// SetHeight sets the number of items shown at once.
func (l *List) SetHeight(h int) {
	l.height = max(h, 1)
	l.clamp()
}

// Cursor returns the index of the item under the cursor, -1 for an empty list.
func (l *List) Cursor() int {
	if l.len == 0 {
		return -1
	}
	return l.cursor
}

// SetCursor moves the cursor to the item i, scrolling to show it.
func (l *List) SetCursor(i int) {
	l.cursor = i
	l.clamp()
}

// Visible returns the bounds of the items shown, start included and end
// excluded.
func (l *List) Visible() (start, end int) {
	return l.offset, min(l.offset+l.height, l.len)
}

// Update moves the cursor on one of the keys, and tells whether it was one. The
// page keys turn a page: the items shown and the cursor move by a page, the
// cursor keeping its place on the screen, or else going to the first or the last
// item at the ends.
func (l *List) Update(msg tea.KeyPressMsg, keys keymap.ListKeys) bool {
	switch {
	case key.Matches(msg, keys.Up):
		l.cursor--
	case key.Matches(msg, keys.Down):
		l.cursor++
	case key.Matches(msg, keys.PageUp):
		l.cursor -= l.height
		l.offset -= l.height
	case key.Matches(msg, keys.PageDown):
		l.cursor += l.height
		l.offset += l.height
	case key.Matches(msg, keys.Home):
		l.cursor = 0
	case key.Matches(msg, keys.End):
		l.cursor = l.len - 1
	default:
		return false
	}
	l.clamp()
	return true
}

// clamp keeps the cursor on an item and the window around the cursor.
func (l *List) clamp() {
	l.height = max(l.height, 1)
	l.cursor = max(min(l.cursor, l.len-1), 0)
	if l.cursor < l.offset {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+l.height {
		l.offset = l.cursor - l.height + 1
	}
	// no blank space at the end while there are items above
	l.offset = max(min(l.offset, l.len-l.height), 0)
}
