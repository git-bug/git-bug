// Text helpers shared by the screens: fitting styled text in cells, and
// sanitizing what others wrote before it reaches the terminal.

package component

import (
	"fmt"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/termui2/style"
)

// Fit returns s cut, or padded with spaces, to exactly w cells. Styles and
// wide characters are accounted for.
func Fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// FitRight returns s cut, or padded with spaces on its left, to exactly w cells.
func FitRight(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s = strings.Repeat(" ", pad) + s
	}
	return s
}

// OneLine returns the first line of s, for a text that has to fit on one line.
func OneLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// Sanitize removes from a text that others wrote, such as a title or a comment,
// what could drive the terminal: escape sequences, and the control characters
// but newlines and tabs.
func Sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
}

// cursorWidth is the cell a text input takes after its text, for the cursor.
const cursorWidth = 1

// newInput returns a text input in the colors of the theme. Its cursor doesn't
// blink, which spares the terminal UI waking up twice a second.
func newInput(theme *style.Theme) textinput.Model {
	input := textinput.New()
	styles := textinput.DefaultStyles(theme.IsDark)
	styles.Cursor.Blink = false
	input.SetStyles(styles)
	return input
}

// Count returns n followed by noun, in the plural unless n is 1.
func Count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
