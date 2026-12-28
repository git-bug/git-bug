// Package identityview is the screen of an identity: who it is, the labels of its
// recent bugs, and the open bugs it is assigned, created and took part in, each
// under a tab, in a list of the bugs. It opens from the people of a bug, and
// changes nothing.
package identityview

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/keymap"
	"github.com/git-bug/git-bug/termui2/screens/buglist"
	"github.com/git-bug/git-bug/termui2/ui"
)

// tab chooses the bugs listed: those assigned to the identity, those it created,
// or those it took part in.
type tab int

const (
	assignedTab tab = iota
	createdTab
	participatedTab
)

// tabs are the names of the tabs, and the qualifiers of the queries listing
// their bugs.
var tabs = [...]struct{ name, qualifier string }{
	assignedTab:     {"Assigned", "assignee"},
	createdTab:      {"Created", "author"},
	participatedTab: {"Participated", "participant"},
}

// tabCount is the number of tabs.
const tabCount = tab(len(tabs))

// maxLabels is how many of its labels the screen shows.
const maxLabels = 3

// recentBugs is how many of the bugs of the identity its labels come from, those
// updated last, to tell what it works on lately.
const recentBugs = 20

// Model is the screen of an identity.
type Model struct {
	env    *ui.Env
	id     entity.Id
	width  int
	height int

	tab  tab
	list *buglist.Model

	// loadSeq numbers the loads, to only take the last one
	loadSeq int
	data    *data
	err     error
}

// data is what the screen shows of the identity, read at once.
type data struct {
	name, login, email string
	protected          bool
	// open counts the open bugs of each tab
	open [len(tabs)]int
	// labels are the labels most common among the recent bugs of the identity,
	// the most common first
	labels []common.Label
}

type loadedMsg struct {
	seq  int
	data *data
	err  error
}

// New returns the screen of the identity id, listing the open bugs assigned to
// it.
func New(env *ui.Env, id entity.Id) *Model {
	return &Model{env: env, id: id, list: buglist.New(env)}
}

func (m *Model) Title() string {
	if m.data != nil {
		return ansi.Truncate(m.data.name, 30, "…")
	}
	return m.id.Human()
}

func (m *Model) Keys() help.KeyMap {
	return keymap.Identity
}

// Pending is false: the screen changes nothing.
func (m *Model) Pending() bool {
	return false
}

func (m *Model) Init(ctx context.Context) tea.Cmd {
	if m.data == nil {
		return tea.Batch(m.load(ctx), m.list.SetQuery(ctx, m.query()))
	}
	// back on the screen: the list keeps what was searched in it
	return tea.Batch(m.load(ctx), m.list.Init(ctx))
}

// query returns the query of the bugs of the tab shown: those open, for the tab
// to count them.
func (m *Model) query() string {
	return "status:open " + tabs[m.tab].qualifier + ":" + m.id.Human()
}

func (m *Model) load(ctx context.Context) tea.Cmd {
	m.loadSeq++
	seq := m.loadSeq
	env, id := m.env, m.id
	return func() tea.Msg {
		d, err := load(ctx, env, id)
		return loadedMsg{seq: seq, data: d, err: err}
	}
}

// load reads the identity, counts its open bugs, and finds the labels of its
// recent ones.
func load(ctx context.Context, env *ui.Env, id entity.Id) (*data, error) {
	identity, err := env.Repo.Identities().Resolve(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &data{
		name:      component.Sanitize(identity.Name()),
		login:     component.Sanitize(identity.Login()),
		email:     component.Sanitize(identity.Email()),
		protected: identity.IsProtected(),
	}
	if d.name == "" {
		d.name, d.login = d.login, ""
	}

	var bugs []*cache.BugExcerpt
	for _, bugId := range env.Repo.Bugs().AllIds() {
		excerpt, err := env.Repo.Bugs().ResolveExcerpt(ctx, bugId)
		if err != nil {
			return nil, err
		}
		in := [len(tabs)]bool{
			assignedTab:     slices.Contains(excerpt.Assignees, id),
			createdTab:      excerpt.AuthorId == id,
			participatedTab: slices.Contains(excerpt.Participants, id),
		}
		if !slices.Contains(in[:], true) {
			continue
		}
		bugs = append(bugs, excerpt)
		for t, ok := range in {
			if ok && excerpt.Status == common.OpenStatus {
				d.open[t]++
			}
		}
	}
	d.labels = recentLabels(bugs)
	return d, nil
}

// recentLabels returns the labels most common among the bugs updated last, the
// most common first. It sorts bugs.
func recentLabels(bugs []*cache.BugExcerpt) []common.Label {
	slices.SortFunc(bugs, func(a, b *cache.BugExcerpt) int {
		return cmp.Or(cmp.Compare(b.EditUnixTime, a.EditUnixTime), cmp.Compare(b.EditLamportTime, a.EditLamportTime))
	})
	counts := map[common.Label]int{}
	for _, b := range bugs[:min(len(bugs), recentBugs)] {
		for _, l := range b.Labels {
			counts[l]++
		}
	}
	labels := slices.SortedFunc(maps.Keys(counts), func(a, b common.Label) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b))
	})
	return labels[:min(len(labels), maxLabels)]
}

func (m *Model) Update(ctx context.Context, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m.sizeList(ctx)

	case loadedMsg:
		if msg.seq != m.loadSeq {
			return nil
		}
		m.data, m.err = msg.data, msg.err
		// the list gets what the header leaves
		return m.sizeList(ctx)

	case ui.RefreshMsg:
		return tea.Batch(m.load(ctx), m.list.Update(ctx, msg))

	case tea.KeyPressMsg:
		keys := keymap.Identity
		switch {
		case key.Matches(msg, keys.PrevTab):
			return m.setTab(ctx, (m.tab+tabCount-1)%tabCount)
		case key.Matches(msg, keys.NextTab):
			return m.setTab(ctx, (m.tab+1)%tabCount)
		}
	}
	// the rest is for the list, such as what it loads and what its search
	// brings
	return m.list.Update(ctx, msg)
}

func (m *Model) setTab(ctx context.Context, t tab) tea.Cmd {
	m.tab = t
	return m.list.SetQuery(ctx, m.query())
}

func (m *Model) sizeList(ctx context.Context) tea.Cmd {
	h := m.height - lipgloss.Height(m.header(m.width))
	return m.list.Update(ctx, tea.WindowSizeMsg{Width: m.width, Height: max(h, 1)})
}

func (m *Model) View(width, height int) string {
	switch {
	case m.err != nil:
		return m.env.Theme.Err.Render(m.err.Error())
	case m.data == nil:
		return "loading…"
	}
	header := m.header(width)
	return header + "\n" + m.list.View(width, height-lipgloss.Height(header))
}

// header renders who the identity is, its labels, and the tabs after the keys
// changing them, a blank line above.
func (m *Model) header(width int) string {
	theme := m.env.Theme
	d := m.data
	if d == nil {
		return ""
	}

	who := theme.Person.Bold(true).Render(d.name) + "  "
	if d.login != "" {
		who += theme.Dim.Render("@" + d.login + " · ")
	}
	who += theme.Id.Render(m.id.Human())
	if d.protected {
		who += theme.Dim.Render(" · protected")
	}
	lines := []string{who}
	if d.email != "" {
		lines = append(lines, theme.Dim.Render(d.email))
	}

	if len(d.labels) > 0 {
		var line strings.Builder
		line.WriteString(theme.Header.Render("MOSTLY ON"))
		for _, l := range d.labels {
			line.WriteString("  " + m.env.Label(l, lipgloss.NewStyle()))
		}
		lines = append(lines, line.String())
	}

	names := []string{theme.Dim.Render(keymap.Identity.PrevTab.Help().Key)}
	for t := range tabs {
		label := fmt.Sprintf(" %s %d ", tabs[t].name, d.open[t])
		if tab(t) == m.tab {
			names = append(names, theme.SelectedTab.Render(label))
		} else {
			names = append(names, theme.Tab.Render(label))
		}
	}
	lines = append(lines, "", strings.Join(names, " "))

	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "…")
	}
	return strings.Join(lines, "\n")
}
