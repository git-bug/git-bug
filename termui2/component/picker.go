// Picker: an overlay choosing one item, or several, in a list filtered as one
// types, fuzzily. The bug actions use it for labels, assignees, dependencies,
// boards and columns; the board screen to add a bug.

package component

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/style"
	"github.com/git-bug/git-bug/termui2/ui"
)

// PickItem is one choice of a picker.
type PickItem struct {
	// Key identifies the item in the result.
	Key string
	// Text is what the filter matches, and what shows unless Render is set.
	Text string
	// Render is the styled rendering of the item, if any.
	Render string
	// Selected tells whether the item starts selected, in a multi-select picker.
	Selected bool
}

// BugItems returns the items picking among bugs: each shows its status, its id
// and its title, and the filter matches its id and its title. The most recently
// changed come first, the likeliest to be picked.
func BugItems(theme *style.Theme, excerpts []*cache.BugExcerpt) []PickItem {
	excerpts = slices.Clone(excerpts)
	slices.SortFunc(excerpts, func(a, b *cache.BugExcerpt) int {
		return cmp.Or(cmp.Compare(b.EditUnixTime, a.EditUnixTime), cmp.Compare(a.Id(), b.Id()))
	})
	items := make([]PickItem, len(excerpts))
	for i, excerpt := range excerpts {
		id := excerpt.Id().Human()
		title := Sanitize(OneLine(excerpt.Title))
		items[i] = PickItem{
			Key:    excerpt.Id().String(),
			Text:   id + " " + title,
			Render: theme.StatusIcon(excerpt.Status, lipgloss.NewStyle()) + " " + theme.Id.Render(id) + " " + title,
		}
	}
	return items
}

// Picker is an overlay choosing one item, or several, in a list filtered as one
// types: labels, identities, bugs or boards. Space doesn't type in the filter:
// the filter matches letters in order, which makes spaces needless.
type Picker struct {
	theme  *style.Theme
	title  string
	items  []PickItem
	filter textinput.Model
	list   List

	// shown are the indexes of the items matching the filter, in order
	shown []int
	multi bool
	// allowNew offers to create an item named as the filter, when none is
	allowNew bool
	// toggled tells whether an item was toggled with space or tab: enter then
	// only saves
	toggled bool

	onDone func(keys []string) tea.Msg
}

// NewPicker returns a picker of one item: onDone gets its key.
func NewPicker(theme *style.Theme, title string, items []PickItem, onDone func(key string) tea.Msg) *Picker {
	return newPicker(theme, title, items, false, func(keys []string) tea.Msg {
		return onDone(keys[0])
	})
}

// NewMultiPicker returns a picker of several items: onDone gets the keys of the
// items selected in the end, in the order of the items. Space or tab toggles the
// item under the cursor, and enter saves. Until an item is toggled, enter toggles
// the item under the cursor before saving, which picks an item as in a picker of
// one.
func NewMultiPicker(theme *style.Theme, title string, items []PickItem, onDone func(keys []string) tea.Msg) *Picker {
	return newPicker(theme, title, items, true, onDone)
}

func newPicker(theme *style.Theme, title string, items []PickItem, multi bool, onDone func([]string) tea.Msg) *Picker {
	filter := newInput(theme)
	filter.Prompt = "/ "
	filter.Placeholder = "filter"

	p := &Picker{
		theme:  theme,
		title:  title,
		items:  slices.Clone(items),
		filter: filter,
		multi:  multi,
		onDone: onDone,
	}
	p.refilter()
	return p
}

// AllowNew offers to create an item named as the filter when no item has that
// name. Its key is the name.
func (p *Picker) AllowNew() *Picker {
	p.allowNew = true
	p.refilter()
	return p
}

func (p *Picker) Init() tea.Cmd {
	return p.filter.Focus()
}

func (p *Picker) Placement() ui.Placement {
	return ui.Center
}

func (p *Picker) Update(msg tea.Msg) (tea.Cmd, bool) {
	keys := keymap.Picker
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(k, keys.Cancel):
			return nil, true
		case p.list.Update(k, keys.List):
			return nil, false
		case key.Matches(k, keys.Toggle):
			if p.multi {
				p.toggle()
			}
			return nil, false
		case key.Matches(k, keys.Done):
			return p.done()
		}
	}

	before := p.filter.Value()
	var cmd tea.Cmd
	p.filter, cmd = p.filter.Update(msg)
	if p.filter.Value() != before {
		p.refilter()
	}
	return cmd, false
}

// done closes the picker with its result, if it has one.
func (p *Picker) done() (tea.Cmd, bool) {
	cursor := p.list.Cursor()
	if !p.multi {
		if cursor < 0 {
			return nil, false
		}
		if p.creating(cursor) {
			return ui.Cmd(p.onDone([]string{p.newName()})), true
		}
		return ui.Cmd(p.onDone([]string{p.items[p.shown[cursor]].Key})), true
	}

	if !p.toggled {
		p.toggle()
	}
	var keys []string
	for _, item := range p.items {
		if item.Selected {
			keys = append(keys, item.Key)
		}
	}
	return ui.Cmd(p.onDone(keys)), true
}

// toggle selects or deselects the item under the cursor, creating it if it is
// the one to create.
func (p *Picker) toggle() {
	cursor := p.list.Cursor()
	if cursor < 0 {
		return
	}
	p.toggled = true
	if p.creating(cursor) {
		p.items = append(p.items, PickItem{Key: p.newName(), Text: p.newName(), Selected: true})
		p.refilter()
		return
	}
	item := &p.items[p.shown[cursor]]
	item.Selected = !item.Selected
}

// newName is the name of the item to create, the filter.
func (p *Picker) newName() string {
	return strings.TrimSpace(p.filter.Value())
}

// creating tells whether the line i of the list is the one creating an item: the
// last one, after the items matching the filter, when it is offered.
func (p *Picker) creating(i int) bool {
	return i == len(p.shown) && p.offersNew()
}

// offersNew tells whether the list ends with a line creating an item.
func (p *Picker) offersNew() bool {
	name := p.newName()
	if !p.allowNew || name == "" {
		return false
	}
	return !slices.ContainsFunc(p.items, func(item PickItem) bool {
		return strings.EqualFold(item.Text, name)
	})
}

// refilter recomputes the items matching the filter, case ignored: first those
// containing it, then those containing its letters in order, with others between
// them.
func (p *Picker) refilter() {
	filter := strings.ToLower(p.filter.Value())
	var inOrder []int
	p.shown = p.shown[:0]
	for i, item := range p.items {
		text := strings.ToLower(item.Text)
		switch {
		case strings.Contains(text, filter):
			p.shown = append(p.shown, i)
		case containsInOrder(text, filter):
			inOrder = append(inOrder, i)
		}
	}
	p.shown = append(p.shown, inOrder...)
	n := len(p.shown)
	if p.offersNew() {
		n++
	}
	p.list.SetLen(n)
	p.list.SetCursor(0)
}

// containsInOrder tells whether text contains the letters of s in the same order,
// with any others between them.
func containsInOrder(text, s string) bool {
	for _, r := range s {
		i := strings.IndexRune(text, r)
		if i < 0 {
			return false
		}
		text = text[i+utf8.RuneLen(r):]
	}
	return true
}

func (p *Picker) View(width, height int) string {
	w := popupContentWidth(p.theme, width)
	p.filter.SetWidth(w - lipgloss.Width(p.filter.Prompt) - cursorWidth)

	lines := []string{p.theme.Title.Render(p.title), p.filter.View()}
	hint := p.theme.Dim.Render(p.hint())
	// the list takes the height that the rest of the popup leaves on the screen
	rest := p.theme.Popup.GetVerticalFrameSize() + len(lines) + lipgloss.Height(hint) + popupScreenMargin
	p.list.SetHeight(max(min(p.list.Len(), height-rest), 1))

	start, end := p.list.Visible()
	for i := start; i < end; i++ {
		var line string
		if p.creating(i) {
			line = fmt.Sprintf("+ create %q", p.newName())
		} else {
			item := p.items[p.shown[i]]
			line = item.Text
			if item.Render != "" {
				line = item.Render
			}
			if p.multi {
				box := "[ ] "
				if item.Selected {
					box = "[x] "
				}
				line = box + line
			}
		}
		line = ansi.Truncate(line, w, "…")
		if i == p.list.Cursor() {
			line = p.theme.Selected.Width(w).Render(line)
		}
		lines = append(lines, line)
	}
	if p.list.Len() == 0 {
		lines = append(lines, p.theme.Dim.Render("nothing matches"))
	}

	lines = append(lines, hint)
	return popup(p.theme, w, lines...)
}

// hint tells what the keys of the picker do.
func (p *Picker) hint() string {
	keys := keymap.Picker
	if !p.multi {
		return hint(keys.Done, keys.Cancel)
	}
	done := keys.Done
	if p.toggled {
		done.SetHelp(done.Help().Key, "save")
	} else {
		done.SetHelp(done.Help().Key, "toggle and save")
	}
	return hint(keys.Toggle, done, keys.Cancel)
}
