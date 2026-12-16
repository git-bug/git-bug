// Confirm: an overlay asking a yes or no before an action that can't be
// undone, such as removing a card from a board.

package component

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/style"
	"github.com/git-bug/git-bug/termui2/ui"
)

// Confirm is an overlay asking to confirm an action that can't be undone.
type Confirm struct {
	theme    *style.Theme
	question string
	onYes    func() tea.Msg
}

// NewConfirm returns a confirmation: onYes runs on y, and n or escape cancel.
func NewConfirm(theme *style.Theme, question string, onYes func() tea.Msg) *Confirm {
	return &Confirm{theme: theme, question: question, onYes: onYes}
}

func (c *Confirm) Init() tea.Cmd {
	return nil
}

func (c *Confirm) Placement() ui.Placement {
	return ui.Center
}

func (c *Confirm) Update(msg tea.Msg) (tea.Cmd, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil, false
	}
	switch {
	case key.Matches(k, keymap.Confirm.Yes):
		return ui.Cmd(c.onYes()), true
	case key.Matches(k, keymap.Confirm.No):
		return nil, true
	}
	return nil, false
}

func (c *Confirm) View(width, _ int) string {
	w := popupContentWidth(c.theme, width)
	return popup(c.theme, w,
		lipgloss.NewStyle().Width(w).Render(c.question),
		"",
		c.theme.Dim.Render(hint(keymap.Confirm.Yes, keymap.Confirm.No)),
	)
}
