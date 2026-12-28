package termui2

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/screens/boardlist"
	"github.com/git-bug/git-bug/termui2/screens/boardview"
	"github.com/git-bug/git-bug/termui2/screens/buglist"
	"github.com/git-bug/git-bug/termui2/screens/bugview"
	"github.com/git-bug/git-bug/termui2/screens/identityview"
	"github.com/git-bug/git-bug/termui2/style"
	"github.com/git-bug/git-bug/termui2/ui"
)

// app is the root model: the sections and their stacks of screens, the overlay,
// and the lines around the screen.
type app struct {
	// ctx is the context of the terminal UI, without a unit of work
	ctx context.Context
	env *ui.Env

	sections []*section
	current  int
	overlay  ui.Overlay

	width  int
	height int

	status    string
	statusErr bool
	// busy describes the pull or push running, empty if none is
	busy     string
	showHelp bool
	help     help.Model
	// forceQuit tells that committing on the way out failed: the next quit
	// leaves without committing
	forceQuit bool
	// changes reports the changes of the repository, nil if none is followed
	changes *changes
}

// section is a stack of screens, from its root screen, under a tab of the
// header.
type section struct {
	name string
	// key opens the section
	key   key.Binding
	root  func() ui.Screen
	stack []*frame
}

// frame is a screen in a stack, with its unit of work.
type frame struct {
	screen ui.Screen
	ctx    context.Context
	uow    *cache.UnitOfWork
}

type syncDoneMsg struct {
	text string
	err  error
}

func newApp(ctx context.Context, repo *cache.RepoCache) *app {
	env := &ui.Env{Repo: repo, Theme: style.New(true)}
	a := &app{ctx: ctx, env: env, help: help.New()}
	a.sections = []*section{
		{name: "Bugs", key: keymap.Global.Bugs, root: func() ui.Screen { return buglist.New(env) }},
		{name: "Boards", key: keymap.Global.Boards, root: func() ui.Screen { return boardlist.New(env) }},
	}
	return a
}

func (a *app) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, a.enterSection(0), a.waitChange())
}

// waitChange returns a command waiting for the next change of the repository,
// nil if none is followed.
func (a *app) waitChange() tea.Cmd {
	if a.changes == nil {
		return nil
	}
	return a.changes.wait()
}

// top returns the frame on top of the current section, nil before it opens.
func (a *app) top() *frame {
	stack := a.sections[a.current].stack
	if len(stack) == 0 {
		return nil
	}
	return stack[len(stack)-1]
}

// screenSize is the size left to the screen, between the header and the footer.
func (a *app) screenSize() tea.WindowSizeMsg {
	return tea.WindowSizeMsg{Width: a.width, Height: max(a.height-2, 1)}
}

// start gives the screen of f a new unit of work, and loads it.
func (a *app) start(f *frame) tea.Cmd {
	f.ctx, f.uow = cache.StartUnitOfWork(a.ctx)
	cmd := f.screen.Init(f.ctx)
	return tea.Batch(cmd, f.screen.Update(f.ctx, a.screenSize()))
}

// commitTop commits what the screen on top staged.
func (a *app) commitTop(ctx context.Context) error {
	f := a.top()
	if f == nil || f.uow == nil {
		return nil
	}
	if err := f.uow.Commit(ctx); err != nil {
		return fmt.Errorf("can't save the changes: %w", err)
	}
	return nil
}

// push opens a screen on top of the current one, which is committed first.
func (a *app) push(s ui.Screen) tea.Cmd {
	if err := a.commitTop(a.ctx); err != nil {
		return ui.Error(err)
	}
	f := &frame{screen: s}
	sec := a.sections[a.current]
	sec.stack = append(sec.stack, f)
	return a.start(f)
}

// atRoot tells whether the screen on top is the first one of its section.
func (a *app) atRoot() bool {
	return len(a.sections[a.current].stack) <= 1
}

// back leaves the screen on top, committing it, and reloads the one below. It does
// nothing on the first screen of a section.
func (a *app) back() tea.Cmd {
	if a.atRoot() {
		return nil
	}
	sec := a.sections[a.current]
	if err := a.commitTop(a.ctx); err != nil {
		return ui.Error(err)
	}
	sec.stack = sec.stack[:len(sec.stack)-1]
	return a.start(a.top())
}

// enterSection switches to the section i, committing the screen left.
func (a *app) enterSection(i int) tea.Cmd {
	if top := a.top(); top != nil {
		if i == a.current {
			return nil
		}
		if err := a.commitTop(a.ctx); err != nil {
			return ui.Error(err)
		}
	}
	a.current = i
	sec := a.sections[i]
	if len(sec.stack) == 0 {
		sec.stack = []*frame{{screen: sec.root()}}
	}
	return a.start(a.top())
}

func (a *app) quit() tea.Cmd {
	if a.forceQuit {
		return tea.Quit
	}
	if err := a.commitTop(a.ctx); err != nil {
		a.forceQuit = true
		return ui.Error(fmt.Errorf("%w; ctrl+c again to quit without saving", err))
	}
	return tea.Quit
}

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.help.SetWidth(a.width)
		var cmds []tea.Cmd
		for _, sec := range a.sections {
			for _, f := range sec.stack {
				if f.ctx != nil {
					cmds = append(cmds, f.screen.Update(f.ctx, a.screenSize()))
				}
			}
		}
		return a, tea.Batch(cmds...)

	case tea.BackgroundColorMsg:
		*a.env.Theme = *style.New(msg.IsDark())
		a.help.Styles = help.DefaultStyles(msg.IsDark())
		return a, nil

	case tea.KeyPressMsg:
		return a, a.handleKey(msg)

	case ui.StatusMsg:
		a.status, a.statusErr = msg.Text, msg.Err != nil
		if msg.Err != nil {
			a.status = msg.Err.Error()
		}
		return a, nil

	case ui.OverlayMsg:
		a.overlay = msg.Overlay
		return a, a.overlay.Init()

	case ui.OpenBugMsg:
		return a, a.push(bugview.New(a.env, msg.Id))
	case ui.NewBugMsg:
		return a, a.push(bugview.NewCreate(a.env, msg))
	case ui.OpenBoardMsg:
		return a, a.push(boardview.New(a.env, msg.Id))
	case ui.OpenIdentityMsg:
		return a, a.push(identityview.New(a.env, msg.Id))

	case syncDoneMsg:
		a.busy = ""
		a.status, a.statusErr = msg.text, msg.err != nil
		if msg.err != nil {
			a.status = msg.err.Error()
		}
		// show what the pull brought
		return a, a.restart()

	case changedMsg:
		// the screens below read the repository again when back on top
		cmds := []tea.Cmd{a.waitChange()}
		if top := a.top(); top != nil {
			cmds = append(cmds, top.screen.Update(top.ctx, ui.RefreshMsg{}))
		}
		return a, tea.Batch(cmds...)
	}

	// anything else is for the screen, and for the overlay if one is open
	var cmds []tea.Cmd
	if a.overlay != nil {
		cmd, done := a.overlay.Update(msg)
		if done {
			a.overlay = nil
		}
		cmds = append(cmds, cmd)
	}
	if top := a.top(); top != nil {
		cmds = append(cmds, top.screen.Update(top.ctx, msg))
	}
	return a, tea.Batch(cmds...)
}

func (a *app) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	keys := keymap.Global
	if key.Matches(msg, keys.Quit) {
		return a.quit()
	}
	a.forceQuit = false
	if a.overlay != nil {
		cmd, done := a.overlay.Update(msg)
		if done {
			a.overlay = nil
		}
		return cmd
	}
	a.status, a.statusErr = "", false
	if a.showHelp {
		a.showHelp = false
		return nil
	}

	switch {
	case key.Matches(msg, keys.Help):
		a.showHelp = true
		return nil
	case key.Matches(msg, keys.Leave):
		if a.atRoot() {
			return a.quit()
		}
		return a.back()
	case key.Matches(msg, keys.Back):
		return a.back()
	case key.Matches(msg, keys.NextSection):
		return a.enterSection((a.current + 1) % len(a.sections))
	case key.Matches(msg, keys.PrevSection):
		return a.enterSection((a.current + len(a.sections) - 1) % len(a.sections))
	case key.Matches(msg, keys.Pull):
		return a.sync(true)
	case key.Matches(msg, keys.Push):
		return a.sync(false)
	}
	for i, sec := range a.sections {
		if key.Matches(msg, sec.key) {
			return a.enterSection(i)
		}
	}

	top := a.top()
	if top == nil {
		return nil
	}
	return top.screen.Update(top.ctx, msg)
}

// sync pulls from the remote, or pushes to it, once the screen on top is
// committed.
func (a *app) sync(pull bool) tea.Cmd {
	if a.busy != "" {
		return ui.Status(a.busy)
	}
	if err := a.commitTop(a.ctx); err != nil {
		return ui.Error(err)
	}
	remote, err := a.remote()
	if err != nil {
		return ui.Error(err)
	}

	repo, ctx := a.env.Repo, a.ctx
	if pull {
		a.busy = "Pulling from " + remote + "…"
		return func() tea.Msg {
			return pullFrom(ctx, repo, remote)
		}
	}
	a.busy = "Pushing to " + remote + "…"
	return func() tea.Msg {
		if _, err := repo.Push(ctx, remote); err != nil {
			return syncDoneMsg{err: fmt.Errorf("push to %s: %w", remote, err)}
		}
		return syncDoneMsg{text: "Pushed to " + remote}
	}
}

// pullFrom fetches from the remote and merges what it brought, summing up the
// result.
func pullFrom(ctx context.Context, repo *cache.RepoCache, remote string) syncDoneMsg {
	if _, err := repo.Fetch(ctx, remote); err != nil {
		return syncDoneMsg{err: fmt.Errorf("fetch from %s: %w", remote, err)}
	}
	var updated, created int
	var errs []error
	for result := range repo.MergeAll(ctx, remote) {
		switch {
		case result.Err != nil:
			errs = append(errs, result.Err)
		case result.Status == entity.MergeStatusNew:
			created++
		case result.Status == entity.MergeStatusUpdated:
			updated++
		case result.Status == entity.MergeStatusInvalid || result.Status == entity.MergeStatusConflict:
			errs = append(errs, fmt.Errorf("%s: %s", result.Id.Human(), result.Reason))
		}
	}
	if len(errs) > 0 {
		return syncDoneMsg{err: fmt.Errorf("pull from %s: %w", remote, errors.Join(errs...))}
	}
	return syncDoneMsg{text: fmt.Sprintf("Pulled from %s: %d new, %d updated", remote, created, updated)}
}

// remote returns the remote to sync with: the one the git config names, or else
// origin.
func (a *app) remote() (string, error) {
	cfg, err := a.env.Repo.Config().Read()
	if err != nil {
		return "", err
	}
	return cfg.Value("git-bug.remote", "origin"), nil
}

func (a *app) View() tea.View {
	v := tea.NewView(a.render())
	v.AltScreen = true
	v.WindowTitle = "git-bug"
	return v
}

func (a *app) render() string {
	if a.width == 0 {
		return ""
	}
	size := a.screenSize()
	var body string
	if top := a.top(); top != nil {
		body = top.screen.View(size.Width, size.Height)
	}
	if a.showHelp {
		body = a.fullHelp()
	}
	body = lipgloss.NewStyle().Width(size.Width).Height(size.Height).MaxHeight(size.Height).Render(body)

	view := lipgloss.JoinVertical(lipgloss.Left, a.header(), body, a.footer())
	if a.overlay == nil {
		return view
	}

	o := a.overlay.View(a.width, a.height)
	ow, oh := lipgloss.Size(o)
	x := max((a.width-ow)/2, 0)
	var y int
	if a.overlay.Placement() == ui.Top {
		y = 1
	} else {
		y = max((a.height-oh)/2, 0)
	}
	return lipgloss.NewCanvas(a.width, a.height).
		Compose(lipgloss.NewCompositor(
			lipgloss.NewLayer(view),
			lipgloss.NewLayer(o).X(x).Y(y).Z(1),
		)).
		Render()
}

// header shows the sections, the screens open in the current one, and whether
// changes wait to be committed.
func (a *app) header() string {
	theme := a.env.Theme
	var tabs []string
	for i, sec := range a.sections {
		label := fmt.Sprintf(" %s %s ", sec.key.Help().Key, sec.name)
		if i == a.current {
			tabs = append(tabs, theme.SelectedTab.Render(label))
		} else {
			tabs = append(tabs, theme.Tab.Render(label))
		}
	}
	line := strings.Join(tabs, " ")

	// the breadcrumb starts from the first screen of the section, apart from the
	// tabs
	if stack := a.sections[a.current].stack; len(stack) > 1 {
		line += theme.Dim.Render(" │ ") + stack[0].screen.Title()
		for _, f := range stack[1:] {
			line += theme.Dim.Render(" › ") + f.screen.Title()
		}
	}

	var right string
	switch {
	case a.busy != "":
		right = theme.Dim.Render(a.busy)
	case a.top() != nil && a.top().screen.Pending():
		right = theme.Warn("pending, saved on leaving", lipgloss.NewStyle())
	}
	room := a.width - ansi.StringWidth(right) - 1
	line = ansi.Truncate(line, room, "…")
	if pad := room - ansi.StringWidth(line); pad > 0 {
		line += strings.Repeat(" ", pad)
	}
	return line + " " + right
}

// footer shows the status, or else the main keys of the screen, and on its right
// the keys to leave and to see them all.
func (a *app) footer() string {
	theme := a.env.Theme
	if a.status != "" {
		style := theme.Dim
		if a.statusErr {
			style = theme.Err
		}
		return ansi.Truncate(style.Render(firstLine(a.status)), a.width, "…")
	}

	right := a.help.ShortHelpView(a.globalKeys().Short())
	// the keys of the screen take what is left, a cell apart
	room := a.width - lipgloss.Width(right) - 1
	var left string
	if top := a.top(); top != nil && room > 0 {
		h := a.help
		h.SetWidth(room)
		left = h.ShortHelpView(top.screen.Keys().ShortHelp())
	}
	return left + component.FitRight(right, a.width-lipgloss.Width(left))
}

// globalKeys returns the global keys, Leave telling whether it goes back or
// quits.
func (a *app) globalKeys() keymap.GlobalKeys {
	keys := keymap.Global
	if a.atRoot() {
		keys.Leave.SetHelp(keys.Leave.Help().Key, "quit")
	}
	return keys
}

// firstLine keeps the first line of a status, which has to fit on one line.
func firstLine(status string) string {
	line, _, _ := strings.Cut(status, "\n")
	return line
}

// fullHelp shows every key: those of the screen, then the global ones.
func (a *app) fullHelp() string {
	var columns [][]key.Binding
	if top := a.top(); top != nil {
		columns = top.screen.Keys().FullHelp()
	}
	columns = append(columns, a.globalKeys().Full())
	return lipgloss.JoinVertical(lipgloss.Left,
		a.env.Theme.Title.Render("Keys"),
		"",
		a.help.FullHelpView(columns),
		"",
		a.env.Theme.Dim.Render("Changes are saved when leaving a screen. Press any key to close."),
	)
}

// restart commits the screen on top, and loads it again with a new unit of
// work.
func (a *app) restart() tea.Cmd {
	if err := a.commitTop(a.ctx); err != nil {
		return ui.Error(err)
	}
	return a.start(a.top())
}
