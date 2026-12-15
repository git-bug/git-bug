// Popup: the frame the overlays show in, and its size on the screen.

package component

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	"github.com/git-bug/git-bug/termui2/style"
)

// The width of the content of a popup: maxPopupWidth when the screen has the
// room, and never less than minPopupWidth.
const (
	maxPopupWidth = 64
	minPopupWidth = 20
)

// popupScreenMargin is the lines a popup leaves on the screen, for the header
// and the footer to stay in sight.
const popupScreenMargin = 2

// popupContentWidth returns the width of the content of a popup, for the popup to
// fit in a screen of the given width.
func popupContentWidth(theme *style.Theme, screenWidth int) int {
	return max(min(maxPopupWidth, screenWidth-theme.Popup.GetHorizontalFrameSize()), minPopupWidth)
}

// popup renders lines in the frame of a popup, its content w cells wide.
func popup(theme *style.Theme, w int, lines ...string) string {
	frame := theme.Popup
	return frame.Width(w + frame.GetHorizontalFrameSize()).Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}

// hint tells what keys do, on the last line of a popup.
func hint(bindings ...key.Binding) string {
	parts := make([]string, len(bindings))
	for i, b := range bindings {
		parts[i] = b.Help().Key + " " + b.Help().Desc
	}
	return strings.Join(parts, " · ")
}
