// The text of the comments, rendered from Markdown.

package bugview

import (
	"fmt"
	"image/color"
	"io"
	"regexp"
	"strings"

	"charm.land/glamour/v2"
	mdansi "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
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
			out = collapseBlankLines(trimPadding(rendered))
			out = strings.ReplaceAll(out, codeMark, lipgloss.NewStyle().Foreground(theme.CodeColor).Render(codeBar))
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
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(markdownStyle(theme, width)),
		glamour.WithWordWrap(width),
		glamour.WithChromaFormatter(codeFormatter),
		// a link shows its text only, the address in the hyperlink
		glamour.WithHyperlinkMode(mdansi.HyperlinkModeInline),
	)
	if err != nil {
		return nil
	}
	return r
}

// listLevelIndent is how far each level of a list is indented under the one
// that holds it.
const listLevelIndent = 2

// markdownStyle returns the style of the comments in width cells, following the
// colors of the rest of the UI: the text in the color of the terminal, the
// headings bold with no marks and right above their text, the top one in the
// accent color and from the third one dim, the code in the color of code, what
// is of secondary importance dim. The code blocks keep the highlighting of
// glamour's own style, aligned with the text, a bar on their left.
func markdownStyle(theme *style.Theme, width int) mdansi.StyleConfig {
	base := styles.LightStyleConfig
	if theme.IsDark {
		base = styles.DarkStyleConfig
	}
	muted := hexColor(theme.Muted)
	minor := mdansi.StyleBlock{StylePrimitive: mdansi.StylePrimitive{Color: muted}}
	codeBlock := base.CodeBlock
	codeBlock.Margin = nil

	return mdansi.StyleConfig{
		// glamour counts each indent as one cell: a bar of one cell keeps the
		// lines of a quote within the width
		BlockQuote: mdansi.StyleBlock{
			StylePrimitive: mdansi.StylePrimitive{Color: muted},
			Indent:         new(uint(1)),
			IndentToken:    new("▏"),
		},
		List: mdansi.StyleList{LevelIndent: listLevelIndent},

		Heading: mdansi.StyleBlock{StylePrimitive: mdansi.StylePrimitive{Bold: new(true)}},
		H1:      mdansi.StyleBlock{StylePrimitive: mdansi.StylePrimitive{Color: hexColor(theme.Accent)}},
		H3:      minor,
		H4:      minor,
		H5:      minor,
		H6:      minor,

		Strikethrough:  mdansi.StylePrimitive{CrossedOut: new(true)},
		Emph:           mdansi.StylePrimitive{Italic: new(true)},
		Strong:         mdansi.StylePrimitive{Bold: new(true)},
		HorizontalRule: mdansi.StylePrimitive{Color: hexColor(theme.Subtle), Format: "\n" + strings.Repeat("─", width) + "\n"},

		Item:        mdansi.StylePrimitive{BlockPrefix: "• "},
		Enumeration: mdansi.StylePrimitive{BlockPrefix: ". "},
		// a done task checked in the color of an open bug, a task to do dim
		Task: mdansi.StyleTask{
			Ticked:   lipgloss.NewStyle().Foreground(theme.Open).Render("[✓]") + " ",
			Unticked: theme.Dim.Render("[ ]") + " ",
		},

		// the text of a link in the accent color, underlined; a bare address
		// shows dim and underlined
		LinkText:  mdansi.StylePrimitive{Color: hexColor(theme.Accent)},
		Link:      mdansi.StylePrimitive{Color: muted, Underline: new(true)},
		ImageText: mdansi.StylePrimitive{Color: muted, Format: "Image: {{.text}} →"},
		Image:     mdansi.StylePrimitive{Color: muted, Underline: new(true)},

		Code:      mdansi.StyleBlock{StylePrimitive: mdansi.StylePrimitive{Color: hexColor(theme.CodeColor)}},
		CodeBlock: codeBlock,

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

// collapseBlankLines leaves one blank line where the renderer puts several, and
// none at the start and at the end.
func collapseBlankLines(s string) string {
	var lines []string
	blank := false
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(ansi.Strip(line)) == "" {
			blank = len(lines) > 0
			continue
		}
		if blank {
			lines = append(lines, "")
			blank = false
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// codeBar marks each line of a code block, on its left, in the color of code.
const codeBar = "▎"

// codeMark starts each line of a code block as formatCode writes it, render
// putting codeBar in its place in the color of the theme. A character of the
// private use area, it takes one cell as codeBar does.
const codeMark = ""

// codeFormatter is the name glamour finds formatCode by, in the formatters of
// chroma.
const codeFormatter = "git-bug-termui2-code"

func init() {
	formatters.Register(codeFormatter, chroma.FormatterFunc(formatCode))
}

// formatCode writes code highlighted in 256 colors, as glamour does, each line
// after codeMark and a space. The tokens are cut at the ends of the lines, for
// the mark to start a line out of the color of a token.
func formatCode(w io.Writer, style *chroma.Style, it chroma.Iterator) error {
	var tokens []chroma.Token
	lineStart := true
	for t := it(); t != chroma.EOF; t = it() {
		for _, piece := range strings.SplitAfter(t.Value, "\n") {
			if piece == "" {
				continue
			}
			if lineStart {
				tokens = append(tokens, chroma.Token{Type: chroma.Text, Value: codeMark + " "})
			}
			tokens = append(tokens, chroma.Token{Type: t.Type, Value: piece})
			lineStart = strings.HasSuffix(piece, "\n")
		}
	}
	return formatters.TTY256.Format(w, style, chroma.Literator(tokens...))
}
