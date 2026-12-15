// Prompt: an overlay asking for one line of text, in a popup or as a bar at the
// top of the screen. Used for titles, drafts, and the search of the bug list.

package component

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/style"
	"github.com/git-bug/git-bug/termui2/ui"
)

// minBarInputWidth is the narrowest the input of a prompt shown as a bar gets.
const minBarInputWidth = 10

// Prompt is an overlay asking for one line of text, such as a title or a query.
type Prompt struct {
	theme     *style.Theme
	title     string
	input     textinput.Model
	placement ui.Placement
	err       error

	validate func(string) error
	onChange func(string) tea.Msg
	onDone   func(string) tea.Msg
	onCancel func() tea.Msg

	history []string
	// histPos is the position in history while browsing it, len(history) for
	// the line being typed
	histPos int
	typed   string
}

// NewPrompt returns a prompt pre-filled with value. onDone gets the text once
// validated with enter.
func NewPrompt(theme *style.Theme, title, value string, onDone func(string) tea.Msg) *Prompt {
	input := newInput(theme)
	input.Prompt = ""
	input.SetValue(value)
	input.CursorEnd()
	return &Prompt{
		theme:     theme,
		title:     title,
		input:     input,
		placement: ui.Center,
		onDone:    onDone,
	}
}

// WithValidate makes the prompt check the text as it is typed: an error shows
// under it, and enter does nothing until the text is valid.
func (p *Prompt) WithValidate(validate func(string) error) *Prompt {
	p.validate = validate
	p.err = validate(p.input.Value())
	return p
}

// WithChange makes the prompt report the text each time it changes.
func (p *Prompt) WithChange(onChange func(string) tea.Msg) *Prompt {
	p.onChange = onChange
	return p
}

// WithCancel makes the prompt report that it was closed with escape.
func (p *Prompt) WithCancel(onCancel func() tea.Msg) *Prompt {
	p.onCancel = onCancel
	return p
}

// WithHistory lets up and down browse the earlier texts, the latest last.
func (p *Prompt) WithHistory(history []string) *Prompt {
	p.history = history
	p.histPos = len(history)
	return p
}

// AtTop shows the prompt as a bar of one line at the top of the screen, its
// error at the end of the line, to leave in sight what the text changes.
func (p *Prompt) AtTop() *Prompt {
	p.placement = ui.Top
	return p
}

func (p *Prompt) Init() tea.Cmd {
	return p.input.Focus()
}

func (p *Prompt) Placement() ui.Placement {
	return p.placement
}

func (p *Prompt) Update(msg tea.Msg) (tea.Cmd, bool) {
	keys := keymap.Prompt
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(k, keys.Cancel):
			if p.onCancel != nil {
				return ui.Cmd(p.onCancel()), true
			}
			return nil, true
		case key.Matches(k, keys.Done):
			if p.err != nil {
				return nil, false
			}
			return ui.Cmd(p.onDone(p.input.Value())), true
		case key.Matches(k, keys.Older):
			return p.browseHistory(true), false
		case key.Matches(k, keys.Newer):
			return p.browseHistory(false), false
		}
	}

	before := p.input.Value()
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	if p.input.Value() == before {
		return cmd, false
	}
	return tea.Batch(cmd, p.changed()), false
}

// browseHistory replaces the text with an earlier, or a later, one.
func (p *Prompt) browseHistory(up bool) tea.Cmd {
	if len(p.history) == 0 {
		return nil
	}
	if p.histPos == len(p.history) {
		p.typed = p.input.Value()
	}
	switch {
	case up && p.histPos > 0:
		p.histPos--
	case !up && p.histPos < len(p.history):
		p.histPos++
	default:
		return nil
	}
	if p.histPos == len(p.history) {
		p.input.SetValue(p.typed)
	} else {
		p.input.SetValue(p.history[p.histPos])
	}
	p.input.CursorEnd()
	return p.changed()
}

// changed validates the new text and reports it.
func (p *Prompt) changed() tea.Cmd {
	if p.validate != nil {
		p.err = p.validate(p.input.Value())
	}
	if p.onChange != nil {
		return ui.Cmd(p.onChange(p.input.Value()))
	}
	return nil
}

func (p *Prompt) View(width, _ int) string {
	if p.placement == ui.Top {
		return p.bar(width)
	}

	w := popupContentWidth(p.theme, width)
	p.input.SetWidth(w - cursorWidth)

	lines := []string{p.theme.Title.Render(p.title), p.input.View()}
	if p.err != nil {
		lines = append(lines, p.theme.Err.Width(w).Render(p.err.Error()))
	}
	return popup(p.theme, w, lines...)
}

// bar renders the prompt on one line across the screen.
func (p *Prompt) bar(width int) string {
	title := p.theme.Title.Render(p.title + ": ")
	var errText string
	if p.err != nil {
		errText = "  " + p.theme.Err.Render(OneLine(p.err.Error()))
	}
	// the input takes what the title leaves, less the error, but keeps at
	// least half of it
	room := max(width-ansi.StringWidth(title)-cursorWidth, minBarInputWidth)
	p.input.SetWidth(max(room-ansi.StringWidth(errText), room/2))
	line := title + p.input.View() + errText
	return Fit(line, width)
}
