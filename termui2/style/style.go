// Package style holds the colors and styles of the terminal UI, for a dark or a
// light terminal background. Every screen and component renders with them.
//
// The color of a text tells what kind of thing it is: an id, a person, a date.
// The state of a thing, such as the status of a bug, shows in its words, and in
// the color of a glyph of one cell before them, as a label shows its own color
// in a box. The exceptions: the cursor, in the accent color, and the errors.
//
// The colors are the hues of the first terminal UI, toned down, each in a
// variant for a light background and one for a dark one. lipgloss degrades them
// to what the terminal shows.
package style

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/entities/common"
)

// Theme is the set of colors and styles for one terminal background.
type Theme struct {
	IsDark bool

	// Accent is the color of the cursor, and of the titles of the screens.
	Accent color.Color
	// Muted is the color of the text of secondary importance, and Subtle that
	// of the frames.
	Muted  color.Color
	Subtle color.Color
	// IdColor is the color of the ids of entities, and PersonColor that of
	// the names of people.
	IdColor     color.Color
	PersonColor color.Color
	// CodeColor is the color of code, in the text of a comment.
	CodeColor color.Color
	// Open and Closed are the colors of the statuses of bugs.
	Open   color.Color
	Closed color.Color
	// Error is the color of errors, and Warning that of warnings, such as a
	// blocked bug.
	Error       color.Color
	Warning     color.Color
	SelectionBg color.Color

	// Title is the title of a screen, or of a popup.
	Title lipgloss.Style
	// Header is the header of a table, or of a section of a sidebar.
	Header lipgloss.Style
	// Selected is the line or the item under the cursor.
	Selected lipgloss.Style
	// Dim is text of secondary importance: dates, counts, separators.
	Dim lipgloss.Style
	// Id is the id of an entity, such as a bug or an identity.
	Id lipgloss.Style
	// Person is the name of a person.
	Person lipgloss.Style
	// Tab is a tab, such as a section of the terminal UI, and SelectedTab the
	// one shown.
	Tab         lipgloss.Style
	SelectedTab lipgloss.Style
	// Err is an error message.
	Err lipgloss.Style
	// Popup is the frame of a popup.
	Popup lipgloss.Style
	// Panel is the frame of a panel, such as a column of a board.
	Panel lipgloss.Style
	// FocusedPanel is the frame of the panel with the focus.
	FocusedPanel lipgloss.Style
	// Item is the margin on the left of what the cursor stops on, such as a
	// comment or a card, where the cursor shows.
	Item lipgloss.Style
	// SelectedItem is the margin of the item under the cursor: a thick bar in
	// the accent color, for the cursor to show without its color too.
	SelectedItem lipgloss.Style
}

// New returns the theme for a dark or a light background.
func New(isDark bool) *Theme {
	ld := lipgloss.LightDark(isDark)

	t := &Theme{
		IsDark:      isDark,
		Accent:      ld(lipgloss.Color("#3B5BA5"), lipgloss.Color("#7AA2D6")),
		Muted:       ld(lipgloss.Color("#6C6C6C"), lipgloss.Color("#8A8A8A")),
		Subtle:      ld(lipgloss.Color("#D0D0D0"), lipgloss.Color("#444444")),
		IdColor:     ld(lipgloss.Color("#177982"), lipgloss.Color("#53BCC6")),
		PersonColor: ld(lipgloss.Color("#913091"), lipgloss.Color("#D279D2")),
		CodeColor:   ld(lipgloss.Color("#A0561F"), lipgloss.Color("#E69875")),
		Open:        ld(lipgloss.Color("#4F7F3A"), lipgloss.Color("#A7C080")),
		Closed:      ld(lipgloss.Color("#6E5BA6"), lipgloss.Color("#A99BD8")),
		Error:       ld(lipgloss.Color("#B3261E"), lipgloss.Color("#E67E80")),
		Warning:     ld(lipgloss.Color("#9A6A10"), lipgloss.Color("#DBBC7F")),
		SelectionBg: ld(lipgloss.Color("#DCE6F5"), lipgloss.Color("#2E3A4E")),
	}

	t.Title = lipgloss.NewStyle().Bold(true).Foreground(t.Accent)
	t.Header = lipgloss.NewStyle().Bold(true).Foreground(t.Muted)
	t.Selected = lipgloss.NewStyle().Background(t.SelectionBg)
	t.Dim = lipgloss.NewStyle().Foreground(t.Muted)
	t.Id = lipgloss.NewStyle().Foreground(t.IdColor)
	t.Person = lipgloss.NewStyle().Foreground(t.PersonColor)
	t.Tab = t.Dim
	t.SelectedTab = lipgloss.NewStyle().Bold(true).Foreground(t.Accent).Reverse(true)
	t.Err = lipgloss.NewStyle().Foreground(t.Error)
	t.Popup = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Accent).
		Padding(0, 1)
	t.Panel = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Subtle)
	t.FocusedPanel = t.Panel.BorderForeground(t.Accent)
	t.Item = lipgloss.NewStyle().
		Border(lipgloss.HiddenBorder(), false, false, false, true).
		PaddingLeft(1)
	t.SelectedItem = t.Item.
		Border(lipgloss.ThickBorder(), false, false, false, true).
		BorderForeground(t.Accent)

	return t
}

// ItemFrame returns the margin of an item the cursor stops on.
func (t *Theme) ItemFrame(selected bool) lipgloss.Style {
	if selected {
		return t.SelectedItem
	}
	return t.Item
}

// StatusColor returns the color of the status of a bug.
func (t *Theme) StatusColor(s common.Status) color.Color {
	switch s {
	case common.OpenStatus:
		return t.Open
	case common.ClosedStatus:
		return t.Closed
	default:
		return t.Muted
	}
}

// Status renders the status of a bug on base: its icon in its color, then its
// name.
func (t *Theme) Status(s common.Status, base lipgloss.Style) string {
	return t.StatusIcon(s, base) + base.Render(" "+s.String())
}

// StatusWidth returns the cells Status takes.
func StatusWidth(s common.Status) int {
	return ansi.StringWidth(StatusIcon(s)) + 1 + ansi.StringWidth(s.String())
}

// StatusIcon returns the status of a bug as a single cell, to color with
// StatusColor.
func StatusIcon(s common.Status) string {
	switch s {
	case common.OpenStatus:
		return "●"
	case common.ClosedStatus:
		return "✓"
	default:
		return "?"
	}
}

// StatusIcon renders the status of a bug on base as a single cell in its
// color.
func (t *Theme) StatusIcon(s common.Status, base lipgloss.Style) string {
	return base.Foreground(t.StatusColor(s)).Render(StatusIcon(s))
}

// warningDot shows a warning, in the warning color.
const warningDot = "●"

// Warn renders a warning on base, such as a blocked bug: a dot in the warning
// color, then the text.
func (t *Theme) Warn(text string, base lipgloss.Style) string {
	return base.Foreground(t.Warning).Render(warningDot) + base.Render(" "+text)
}

// WarnWidth returns the cells Warn takes for text.
func WarnWidth(text string) int {
	return ansi.StringWidth(warningDot) + 1 + ansi.StringWidth(text)
}

// LabelBox renders the box of a label on base, one cell in its color.
func (t *Theme) LabelBox(c common.LabelColor, base lipgloss.Style) string {
	rgba := c.RGBA()
	return base.Foreground(color.RGBA{R: rgba.R, G: rgba.G, B: rgba.B, A: 255}).Render("◼")
}
