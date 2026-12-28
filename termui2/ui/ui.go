// Package ui holds what the screens of the terminal UI share with its root model:
// the contracts of a screen and of an overlay, the messages to navigate and to
// report, and the environment the screens read from.
package ui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/style"
)

// Env is what every screen reads from: the repository and the theme.
type Env struct {
	Repo *cache.RepoCache
	// Theme follows the background of the terminal, which is only known once
	// the terminal answered: read it at each render.
	Theme *style.Theme
}

// Label renders a label on base, the style of the text around it: a box in its
// color, then its name.
func (e *Env) Label(name common.Label, base lipgloss.Style) string {
	return e.LabelBox(name, base) + base.Render(" "+name.String())
}

// Labels renders labels on base, in w cells at most: with their names when they
// fit, or else as boxes alone, cut when even those don't fit.
func (e *Env) Labels(labels []common.Label, w int, base lipgloss.Style) string {
	sep := base.Render(" ")
	parts := make([]string, len(labels))
	for i, l := range labels {
		parts[i] = e.Label(l, base)
	}
	if res := strings.Join(parts, sep); ansi.StringWidth(res) <= w {
		return res
	}
	for i, l := range labels {
		parts[i] = e.LabelBox(l, base)
	}
	return ansi.Truncate(strings.Join(parts, sep), w, "…")
}

// LabelsWidth returns the cells Labels takes to show the labels with their
// names.
func LabelsWidth(labels []common.Label) int {
	// a box of one cell, a space and the name, then a space before the next
	w := 0
	for _, l := range labels {
		w += labelBoxWidth + 1 + ansi.StringWidth(l.String())
	}
	return w + max(len(labels)-1, 0)
}

// labelBoxWidth is the cells LabelBox takes.
const labelBoxWidth = 1

// LabelBox renders a label on base as a box in its color alone, where its name
// has no room. Its color is the one the project config sets, or else the one
// derived from its name.
func (e *Env) LabelBox(name common.Label, base lipgloss.Style) string {
	return e.Theme.LabelBox(e.Repo.ProjectConfig().Snapshot().Labels.Color(name), base)
}

// Screen is one page of the terminal UI, such as the list of the bugs or a bug.
//
// The root model holds the screens in a stack, and gives each one a unit of work
// (see cache.UnitOfWork) carried by the ctx of Init and Update: what a screen
// stages is committed when the screen is left, so that the changes made on it
// form one action. A screen stages synchronously, in Update, with the ctx it is
// given: a command running later could stage on a unit of work already
// committed.
type Screen interface {
	// Init loads the screen. It is called when the screen opens, and each time
	// it comes back on top, with a new unit of work: the screen reloads then.
	Init(ctx context.Context) tea.Cmd
	// Update handles a message: a key, the result of a command of the screen, or
	// a RefreshMsg.
	Update(ctx context.Context, msg tea.Msg) tea.Cmd
	// View renders the screen in the given size. It only reads what the screen
	// loaded.
	View(width, height int) string
	// Title names the screen, for the breadcrumb.
	Title() string
	// Keys are the keys of the screen, for the footer and the help. The global
	// keys come on top.
	Keys() help.KeyMap
	// Pending tells whether the screen staged changes not committed yet.
	Pending() bool
}

// Placement is where an overlay shows on the screen.
type Placement int

const (
	Center Placement = iota
	Top
)

// Overlay is a popup over the screen that takes all the keys while open: a
// picker, a prompt or a confirmation.
type Overlay interface {
	// Init is called when the overlay opens.
	Init() tea.Cmd
	// Update handles a message. done closes the overlay; cmd then delivers its
	// result to the screen that opened it.
	Update(msg tea.Msg) (cmd tea.Cmd, done bool)
	// View renders the overlay, within the given size of the screen.
	View(width, height int) string
	Placement() Placement
}

// OpenBugMsg opens the screen of a bug on top of the current one.
type OpenBugMsg struct{ Id entity.Id }

// NewBugMsg opens the screen of a new bug, staged with this title and message.
type NewBugMsg struct{ Title, Message string }

// OpenBoardMsg opens the screen of a board on top of the current one.
type OpenBoardMsg struct{ Id entity.Id }

// OpenIdentityMsg opens the screen of an identity on top of the current one.
type OpenIdentityMsg struct{ Id entity.Id }

// OverlayMsg opens an overlay.
type OverlayMsg struct{ Overlay Overlay }

// RefreshMsg tells the screen on top that the repository changed, possibly
// outside of the terminal UI: it reads again what it shows, with the unit of
// work it has, keeping what it staged and its cursor.
type RefreshMsg struct{}

// StatusMsg shows a message, or an error, in the status line.
type StatusMsg struct {
	Text string
	Err  error
}

// Cmd returns a command delivering msg.
func Cmd(msg tea.Msg) tea.Cmd {
	return func() tea.Msg { return msg }
}

// Status returns a command showing text in the status line.
func Status(text string) tea.Cmd {
	return Cmd(StatusMsg{Text: text})
}

// Error returns a command showing err in the status line.
func Error(err error) tea.Cmd {
	return Cmd(StatusMsg{Err: err})
}

// Staged tracks the entities a screen changed, to tell whether it has changes not
// committed yet.
type Staged struct {
	views []interface{ NeedCommit() bool }
}

// Add records an entity the screen changed.
func (s *Staged) Add(view interface{ NeedCommit() bool }) {
	s.views = append(s.views, view)
}

// Pending tells whether one of the entities has changes not committed yet.
func (s *Staged) Pending() bool {
	for _, v := range s.views {
		if v.NeedCommit() {
			return true
		}
	}
	return false
}

// Reset forgets the entities, for a new unit of work.
func (s *Staged) Reset() {
	s.views = nil
}
