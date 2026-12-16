// The text of the comments, rendered from Markdown.

package bugview

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"

	"charm.land/glamour/v2"
	mdansi "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/termui2/style"
)

// markdown renders the comments, keeping what it rendered for as long as the
// width and the theme stay the same.
type markdown struct {
	renderer *glamour.TermRenderer
	width    int
	theme    *style.Theme
	cache    map[string]string
}

func (md *markdown) render(text string, width int, theme *style.Theme) string {
	if md.cache == nil || md.width != width || md.theme != theme {
		md.width, md.theme = width, theme
		md.cache = map[string]string{}
		md.renderer = newRenderer(width, theme)
	}
	if out, ok := md.cache[text]; ok {
		return out
	}

	out := ""
	if md.renderer != nil {
		if rendered, err := md.renderer.Render(text); err == nil {
			out = trimPadding(strings.Trim(rendered, "\n"))
		}
	}
	if out == "" {
		out = ansi.Wrap(text, width, " ")
	}
	md.cache[text] = out
	return out
}

// newRenderer returns a Markdown renderer in the style of theme. It returns nil
// if the renderer can't be built, the comments then showing as plain text.
func newRenderer(width int, theme *style.Theme) *glamour.TermRenderer {
	r, err := glamour.NewTermRenderer(glamour.WithStyles(markdownStyle(theme)), glamour.WithWordWrap(width))
	if err != nil {
		return nil
	}
	return r
}

// listLevelIndent is how far each level of a list is indented under the one
// that holds it.
const listLevelIndent = 2

// markdownStyle returns the style of the comments, following the colors of the
// rest of the UI: the text in the color of the terminal, the headings bold, the
// code in the color of code, what is of secondary importance dim. The code
// blocks keep the highlighting of glamour's own style.
func markdownStyle(theme *style.Theme) mdansi.StyleConfig {
	base := styles.LightStyleConfig
	if theme.IsDark {
		base = styles.DarkStyleConfig
	}
	muted := hexColor(theme.Muted)
	heading := func(marks string) mdansi.StyleBlock {
		return mdansi.StyleBlock{StylePrimitive: mdansi.StylePrimitive{Prefix: marks + " "}}
	}

	return mdansi.StyleConfig{
		BlockQuote: mdansi.StyleBlock{
			StylePrimitive: mdansi.StylePrimitive{Color: muted},
			Indent:         new(uint(1)),
			IndentToken:    new("│ "),
		},
		List: mdansi.StyleList{LevelIndent: listLevelIndent},

		Heading: mdansi.StyleBlock{StylePrimitive: mdansi.StylePrimitive{BlockSuffix: "\n", Bold: new(true)}},
		H1:      heading("#"),
		H2:      heading("##"),
		H3:      heading("###"),
		H4:      heading("####"),
		H5:      heading("#####"),
		H6:      heading("######"),

		Strikethrough:  mdansi.StylePrimitive{CrossedOut: new(true)},
		Emph:           mdansi.StylePrimitive{Italic: new(true)},
		Strong:         mdansi.StylePrimitive{Bold: new(true)},
		HorizontalRule: mdansi.StylePrimitive{Color: muted, Format: "\n--------\n"},

		Item:        mdansi.StylePrimitive{BlockPrefix: "• "},
		Enumeration: mdansi.StylePrimitive{BlockPrefix: ". "},
		Task:        mdansi.StyleTask{Ticked: "[✓] ", Unticked: "[ ] "},

		// the text of a link in the accent color, its address after it dim and
		// underlined, which marks a bare address as a link too
		LinkText:  mdansi.StylePrimitive{Color: hexColor(theme.Accent)},
		Link:      mdansi.StylePrimitive{Color: muted, Underline: new(true)},
		ImageText: mdansi.StylePrimitive{Color: muted, Format: "Image: {{.text}} →"},
		Image:     mdansi.StylePrimitive{Color: muted, Underline: new(true)},

		Code:      mdansi.StyleBlock{StylePrimitive: mdansi.StylePrimitive{Color: hexColor(theme.CodeColor)}},
		CodeBlock: base.CodeBlock,

		DefinitionDescription: mdansi.StylePrimitive{BlockPrefix: "\n→ "},
	}
}

// hexColor returns c as glamour takes it: #RRGGBB.
func hexColor(c color.Color) *string {
	r, g, b, _ := c.RGBA()
	// RGBA gives 16 bits a channel
	return new(fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8))
}

// padding matches the end of a line made of spaces and styles only.
var padding = regexp.MustCompile(`(?:\x1b\[[0-9;]*m| )+$`)

// trimPadding removes the spaces the renderer pads each line with, each one
// styled on its own, which would weigh on every render of the screen.
func trimPadding(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = padding.ReplaceAllString(line, "\x1b[m")
	}
	return strings.Join(lines, "\n")
}
