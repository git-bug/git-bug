// Package keymap holds every key of the terminal UI, by context. A screen gets the
// global keys first, then its own; a popup takes every key while it is open, and
// has only its own. Within a context, no key does two things: the tests check it.
//
// Navigation is on the arrows, Home/End and PgUp/PgDn only, which leaves the
// letters to the actions.
//
// When two keys show as one entry in the help, such as ↑ and ↓, the first one
// carries the help of both, and the second one has none.
package keymap

import (
	"charm.land/bubbles/v2/key"
)

// GlobalKeys work on every screen.
type GlobalKeys struct {
	// Leave goes back to the previous screen, or quits on the first one.
	Leave key.Binding
	// Back goes back to the previous screen.
	Back        key.Binding
	Quit        key.Binding
	Help        key.Binding
	NextSection key.Binding
	PrevSection key.Binding
	Bugs        key.Binding
	Boards      key.Binding
	Pull        key.Binding
	Push        key.Binding
}

var Global = GlobalKeys{
	Leave:       key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "back")),
	Back:        key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	Quit:        key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	Help:        key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
	NextSection: key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next section")),
	PrevSection: key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous section")),
	Bugs:        key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "bugs")),
	Boards:      key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "boards")),
	Pull:        key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "pull")),
	Push:        key.NewBinding(key.WithKeys("P"), key.WithHelp("P", "push")),
}

// Short returns the global keys the footer always shows: leave and help.
func (k GlobalKeys) Short() []key.Binding {
	return []key.Binding{k.Leave, k.Help}
}

// Full returns every global key, for the help.
func (k GlobalKeys) Full() []key.Binding {
	return []key.Binding{k.Leave, k.Back, k.Quit, k.NextSection, k.PrevSection, k.Bugs, k.Boards, k.Pull, k.Push, k.Help}
}

// ListKeys move in a list of the screens. As in the first terminal UI, ← and →
// turn the pages.
type ListKeys struct {
	Up, Down, PageUp, PageDown, Home, End key.Binding
}

var List = ListKeys{
	Up:       key.NewBinding(key.WithKeys("up"), key.WithHelp("↑↓", "move")),
	Down:     key.NewBinding(key.WithKeys("down")),
	PageUp:   key.NewBinding(key.WithKeys("left", "pgup"), key.WithHelp("←→", "page")),
	PageDown: key.NewBinding(key.WithKeys("right", "pgdown")),
	Home:     key.NewBinding(key.WithKeys("home"), key.WithHelp("home/end", "first/last")),
	End:      key.NewBinding(key.WithKeys("end")),
}

// BugListKeys are the keys of the list of the bugs, which finds and opens bugs:
// it changes none.
type BugListKeys struct {
	List              ListKeys
	Open, Search, New key.Binding
}

var BugList = BugListKeys{
	List:   List,
	Open:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
	Search: key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
	New:    key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new bug")),
}

func (k BugListKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.List.Up, k.List.PageUp, k.Open, k.Search, k.New}
}

func (k BugListKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.List.Up, k.List.PageUp, k.List.Home, k.Open, k.Search, k.New}}
}

// IdentityKeys are the keys of the screen of an identity: its tabs choose the
// bugs of the list under them. ← and → change the tab, which leaves the pages of
// the list to PgUp and PgDn.
type IdentityKeys struct {
	BugList          BugListKeys
	PrevTab, NextTab key.Binding
}

var Identity = IdentityKeys{
	BugList: BugListKeys{
		List: ListKeys{
			Up:       List.Up,
			Down:     List.Down,
			PageUp:   key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup/pgdn", "page")),
			PageDown: key.NewBinding(key.WithKeys("pgdown")),
			Home:     List.Home,
			End:      List.End,
		},
		Open:   BugList.Open,
		Search: BugList.Search,
		New:    BugList.New,
	},
	PrevTab: key.NewBinding(key.WithKeys("left"), key.WithHelp("←→", "tabs")),
	NextTab: key.NewBinding(key.WithKeys("right")),
}

func (k IdentityKeys) ShortHelp() []key.Binding {
	return append([]key.Binding{k.PrevTab}, k.BugList.ShortHelp()...)
}

func (k IdentityKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{append([]key.Binding{k.PrevTab}, k.BugList.FullHelp()[0]...)}
}

// BoardListKeys are the keys of the list of the boards.
type BoardListKeys struct {
	List ListKeys
	Open key.Binding
}

var BoardList = BoardListKeys{
	List: List,
	Open: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
}

func (k BoardListKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.List.Up, k.Open}
}

func (k BoardListKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.List.Up, k.List.PageUp, k.List.Home, k.Open}}
}

// BugKeys are the keys of the screen of a bug. One selects a comment, the title,
// or a section of the sidebar, then edits it or opens what it refers to. The
// letters of the actions are shortcuts to the same editions.
type BugKeys struct {
	// Up and Down move from one item to the next, scrolling through an item
	// taller than the screen first.
	Up, Down, PageUp, PageDown, Home, End key.Binding
	// Timeline and Sidebar move between the two.
	Timeline, Sidebar key.Binding

	Open, Edit, Comment key.Binding

	Status, Title, Labels, Assignees, Dependencies, Boards key.Binding
}

var Bug = BugKeys{
	Up:       key.NewBinding(key.WithKeys("up"), key.WithHelp("↑↓", "move")),
	Down:     key.NewBinding(key.WithKeys("down")),
	PageUp:   key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup/pgdn", "scroll")),
	PageDown: key.NewBinding(key.WithKeys("pgdown")),
	Home:     key.NewBinding(key.WithKeys("home"), key.WithHelp("home/end", "first/last")),
	End:      key.NewBinding(key.WithKeys("end")),
	Timeline: key.NewBinding(key.WithKeys("left"), key.WithHelp("←→", "timeline/sidebar")),
	Sidebar:  key.NewBinding(key.WithKeys("right")),

	Open:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
	Edit:    key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit")),
	Comment: key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "comment")),

	Status:       key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "close/reopen")),
	Title:        key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "title")),
	Labels:       key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "labels")),
	Assignees:    key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "assignees")),
	Dependencies: key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "dependencies")),
	Boards:       key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "boards")),
}

func (k BugKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Timeline, k.Edit, k.Open, k.Comment}
}

func (k BugKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Timeline, k.PageUp, k.Home, k.Edit, k.Open, k.Comment},
		{k.Status, k.Title, k.Labels, k.Assignees, k.Dependencies, k.Boards},
	}
}

// BoardKeys are the keys of the screen of a board, which moves, adds and removes
// its cards: a card opens to change its bug.
type BoardKeys struct {
	Left, Up, Down, Right, Home, End      key.Binding
	MoveLeft, MoveUp, MoveDown, MoveRight key.Binding

	Open, Add, Draft, Edit, Remove key.Binding
}

var Board = BoardKeys{
	Left:      key.NewBinding(key.WithKeys("left"), key.WithHelp("←↑↓→", "move")),
	Up:        key.NewBinding(key.WithKeys("up")),
	Down:      key.NewBinding(key.WithKeys("down")),
	Right:     key.NewBinding(key.WithKeys("right")),
	Home:      key.NewBinding(key.WithKeys("home"), key.WithHelp("home/end", "first/last card")),
	End:       key.NewBinding(key.WithKeys("end")),
	MoveLeft:  key.NewBinding(key.WithKeys("shift+left"), key.WithHelp("shift+←↑↓→", "move the card")),
	MoveUp:    key.NewBinding(key.WithKeys("shift+up")),
	MoveDown:  key.NewBinding(key.WithKeys("shift+down")),
	MoveRight: key.NewBinding(key.WithKeys("shift+right")),

	Open:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
	Add:    key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add a bug")),
	Draft:  key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new draft")),
	Edit:   key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit the draft")),
	Remove: key.NewBinding(key.WithKeys("D"), key.WithHelp("D", "remove the card")),
}

func (k BoardKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.Left, k.MoveLeft, k.Open, k.Add, k.Draft}
}

func (k BoardKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Left, k.Home, k.MoveLeft, k.Open, k.Add, k.Draft, k.Edit, k.Remove}}
}

// PickerKeys are the keys of a picker. The other keys type in its filter, which
// takes ←, →, Home and End.
type PickerKeys struct {
	List ListKeys
	// Toggle selects or deselects an item, in a picker of several. Space never
	// types in the filter, which matches letters in order without it.
	Toggle key.Binding
	Done   key.Binding
	Cancel key.Binding
}

var Picker = PickerKeys{
	List: ListKeys{
		Up:       key.NewBinding(key.WithKeys("up")),
		Down:     key.NewBinding(key.WithKeys("down")),
		PageUp:   key.NewBinding(key.WithKeys("pgup")),
		PageDown: key.NewBinding(key.WithKeys("pgdown")),
	},
	Toggle: key.NewBinding(key.WithKeys("space", "tab"), key.WithHelp("space", "toggle")),
	Done:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "pick")),
	Cancel: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
}

// PromptKeys are the keys of a prompt. The other keys type in its text.
type PromptKeys struct {
	Done, Cancel key.Binding
	// Older and Newer browse the earlier texts, when the prompt has a history.
	Older, Newer key.Binding
}

var Prompt = PromptKeys{
	Done:   key.NewBinding(key.WithKeys("enter")),
	Cancel: key.NewBinding(key.WithKeys("esc")),
	Older:  key.NewBinding(key.WithKeys("up")),
	Newer:  key.NewBinding(key.WithKeys("down")),
}

// ConfirmKeys are the keys of a confirmation.
type ConfirmKeys struct {
	Yes, No key.Binding
}

var Confirm = ConfirmKeys{
	Yes: key.NewBinding(key.WithKeys("y", "Y"), key.WithHelp("y", "confirm")),
	No:  key.NewBinding(key.WithKeys("n", "N", "esc", "q"), key.WithHelp("n", "cancel")),
}
