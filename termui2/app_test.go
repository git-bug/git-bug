package termui2

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/query"
	"github.com/git-bug/git-bug/repository/repotest"
	"github.com/git-bug/git-bug/termui2/ui"
)

func TestApp(t *testing.T) {
	ctx := t.Context()

	// newRepo returns a repository with two open bugs and a closed one, and a
	// board holding the first bug in its column Todo.
	newRepo := func(t *testing.T) (repo *cache.RepoCache, first, second, closed, sprint entity.Id) {
		repo, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = repo.Close() })

		user, err := repo.Identities().New(ctx, "Ann", "ann@example.com")
		require.NoError(t, err)
		require.NoError(t, repo.SetUserIdentity(ctx, user))

		newBug := func(title, message string) *cache.BugCache {
			b, _, err := repo.Bugs().New(ctx, title, message)
			require.NoError(t, err)
			return b
		}
		b1 := newBug("crash on start", "It **crashes** when starting.")
		require.NoError(t, b1.Commit(ctx))
		b2 := newBug("slow search", "Searching takes ages.")
		require.NoError(t, b2.Commit(ctx))
		b3 := newBug("typo in the readme", "")
		_, err = b3.Close(ctx)
		require.NoError(t, err)
		require.NoError(t, b3.Commit(ctx))

		bd, _, err := repo.Boards().New(ctx, "Sprint", "the current sprint")
		require.NoError(t, err)
		_, _, err = bd.AddColumn(ctx, "Todo", false, "", "")
		require.NoError(t, err)
		require.NoError(t, bd.Commit(ctx))

		snap := bd.Snapshot()
		_, _, err = bd.AddColumn(ctx, "Done", false, snap.Columns[0].Id, "")
		require.NoError(t, err)
		_, _, err = bd.AddItemEntity(ctx, board.Reference{Namespace: bug.Namespace, Id: b1.Id()}, snap.Columns[0].Id, "", "")
		require.NoError(t, err)
		require.NoError(t, bd.Commit(ctx))

		return repo, b1.Id(), b2.Id(), b3.Id(), bd.Id()
	}

	// start opens the terminal UI on repo, in a terminal of 120x30.
	start := func(t *testing.T, repo *cache.RepoCache) *app {
		a := newApp(ctx, repo)
		run(a, a.Init())
		run(a, ui.Cmd(tea.WindowSizeMsg{Width: 120, Height: 30}))
		return a
	}

	// committedBug reads a bug as the repository holds it, out of any unit of
	// work.
	committedBug := func(t *testing.T, repo *cache.RepoCache, id entity.Id) *bug.Snapshot {
		snap, err := repo.Bugs().ResolveSnapshot(ctx, id)
		require.NoError(t, err)
		return snap
	}

	t.Run("lists the open bugs", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(t, repo)

		screen := render(a)
		require.Contains(t, screen, "crash on start")
		require.Contains(t, screen, "slow search")
		require.NotContains(t, screen, "typo in the readme")
		require.Contains(t, screen, "status:open · 2 bugs")
	})

	t.Run("shows the status only when the bugs listed mix it", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(t, repo)
		require.NotContains(t, render(a), "STATUS", "the query tells the status")

		press(a, "/", "ctrl+u", "enter")
		screen := render(a)
		require.Contains(t, screen, "STATUS")
		require.Contains(t, screen, "closed")
	})

	t.Run("searches as one types", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(t, repo)

		press(a, "/")
		require.Contains(t, render(a), "Search")
		press(a, "ctrl+u")
		typeText(a, "status:closed")
		// the list follows the query being typed, the prompt still open
		require.Contains(t, render(a), "typo in the readme")
		require.NotContains(t, render(a), "crash on start")

		press(a, "enter")
		require.Nil(t, a.overlay)
		require.Contains(t, render(a), "status:closed · 1 bug")

		press(a, "/", "ctrl+u")
		typeText(a, "status:")
		require.Contains(t, render(a), "status", "the error of the query shows")
		press(a, "esc")
		require.Contains(t, render(a), "status:closed · 1 bug", "escape goes back to the last query")
	})

	t.Run("closes a bug from its status, saved on leaving", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(t, repo)

		selectRow(t, a, "crash on start")
		// the sidebar starts on the status
		press(a, "enter", "right", "e")
		require.Contains(t, render(a), "pending")
		require.Equal(t, common.OpenStatus, committedBug(t, repo, first).Status)

		press(a, "q")
		require.Equal(t, common.ClosedStatus, committedBug(t, repo, first).Status)
		require.NotContains(t, render(a), "pending")
		require.NotContains(t, render(a), "crash on start", "the list shows the open bugs")
	})

	t.Run("opens a bug and goes back", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(t, repo)

		selectRow(t, a, "crash on start")
		press(a, "enter")
		screen := render(a)
		require.Contains(t, screen, "It crashes when starting.")
		require.Contains(t, screen, "LABELS")
		require.Contains(t, screen, "Sprint · Todo", "the sidebar shows the board")

		press(a, "q")
		require.Contains(t, render(a), "status:open · 2 bugs")
	})

	t.Run("changes the labels of a bug in its screen", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(t, repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "l")
		require.Contains(t, render(a), "Labels")
		typeText(a, "urgent")
		require.Contains(t, render(a), `+ create "urgent"`)
		press(a, "enter")

		require.Nil(t, a.overlay)
		require.Contains(t, render(a), "urgent")
		require.Empty(t, committedBug(t, repo, first).Labels)

		press(a, "q")
		require.Equal(t, []common.Label{"urgent"}, committedBug(t, repo, first).Labels)
	})

	t.Run("adds a dependency, which blocks the bug", func(t *testing.T) {
		repo, first, second, _, _ := newRepo(t)
		a := start(t, repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "d")
		typeText(a, "slow")
		press(a, "enter")
		require.Contains(t, render(a), "blocked")

		press(a, "q")
		require.Equal(t, []entity.Id{second}, committedBug(t, repo, first).Dependencies)
	})

	t.Run("offers to assign the user first", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		// sorted before the user
		_, err := repo.Identities().New(ctx, "Aaron", "aaron@example.com")
		require.NoError(t, err)
		user, err := repo.GetUserIdentity(ctx)
		require.NoError(t, err)
		a := start(t, repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "a")
		require.Regexp(t, `Ann \w+ \(me\)(.|\n)*Aaron`, render(a))
		press(a, "enter", "q")
		require.Equal(t, []entity.Id{user.Id()}, committedBug(t, repo, first).Assignees)
	})

	t.Run("creates a bug", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(t, repo)

		run(a, ui.Cmd(ui.NewBugMsg{Title: "new one", Message: "a message"}))
		require.Contains(t, render(a), "new one")
		require.Contains(t, render(a), "pending")

		press(a, "q")
		q, err := query.Parse(`title:"new one"`)
		require.NoError(t, err)
		ids, err := repo.Bugs().Query(ctx, q)
		require.NoError(t, err)
		require.Len(t, ids, 1)
		require.Contains(t, render(a), "new one", "the list shows the new bug")
	})

	t.Run("moves a card to the next column", func(t *testing.T) {
		repo, first, _, _, sprint := newRepo(t)
		a := start(t, repo)

		press(a, "2", "enter")
		screen := render(a)
		require.Contains(t, screen, "Todo")
		require.Contains(t, screen, "Done")
		require.Contains(t, screen, "crash on start")

		press(a, "shift+right")
		require.Contains(t, render(a), "pending")

		columnOf := func() string {
			snap, err := repo.Boards().ResolveSnapshot(ctx, sprint)
			require.NoError(t, err)
			for _, item := range snap.Items {
				if item.Entity.Id == first {
					for _, c := range snap.Columns {
						if c.Id == item.Column {
							return c.Name
						}
					}
				}
			}
			return ""
		}
		require.Equal(t, "Todo", columnOf())
		press(a, "q")
		require.Equal(t, "Done", columnOf())
	})

	t.Run("adds a draft to a board", func(t *testing.T) {
		repo, _, _, _, sprint := newRepo(t)
		a := start(t, repo)

		press(a, "2", "enter", "n")
		typeText(a, "write the docs")
		press(a, "enter")
		require.Contains(t, render(a), "write the docs")

		press(a, "q")
		snap, err := repo.Boards().ResolveSnapshot(ctx, sprint)
		require.NoError(t, err)
		require.True(t, slices.ContainsFunc(snap.Items, func(item board.Item) bool {
			return item.IsDraft() && item.Title == "write the docs"
		}))
	})

	t.Run("opens a bug from the sidebar of another", func(t *testing.T) {
		repo, first, second, _, _ := newRepo(t)
		b, err := repo.Bugs().Resolve(ctx, first)
		require.NoError(t, err)
		_, err = b.AddDependency(ctx, second)
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))

		a := start(t, repo)
		selectRow(t, a, "crash on start")
		// status, labels, assignees, then dependencies
		press(a, "enter", "right", "down", "down", "down", "enter")
		require.Contains(t, render(a), "Searching takes ages.")
		require.Len(t, a.sections[0].stack, 3)
	})

	t.Run("shows how to leave and get help, however narrow", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(t, repo)
		run(a, ui.Cmd(tea.WindowSizeMsg{Width: 60, Height: 20}))

		lines := strings.Split(render(a), "\n")
		footer := lines[len(lines)-1]
		require.Contains(t, footer, "q quit • ? help")
		require.Contains(t, footer, "enter open")

		selectRow(t, a, "crash on start")
		press(a, "enter")
		lines = strings.Split(render(a), "\n")
		require.Contains(t, lines[len(lines)-1], "q back • ? help")
	})

	t.Run("goes through the sections with tab", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(t, repo)

		press(a, "tab")
		require.Equal(t, 1, a.current)
		press(a, "tab")
		require.Equal(t, 0, a.current)
		press(a, "shift+tab")
		require.Equal(t, 1, a.current)
	})
}

// run runs cmd, and the commands that the messages it brings lead to, until
// there is none left.
func run(a *app, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			run(a, c)
		}
	default:
		_, next := a.Update(msg)
		run(a, next)
	}
}

// press presses the keys, one after the other.
func press(a *app, keys ...string) {
	for _, k := range keys {
		run(a, ui.Cmd(keyPress(k)))
	}
}

// typeText types text, one key at a time.
func typeText(a *app, text string) {
	for _, r := range text {
		run(a, ui.Cmd(tea.KeyPressMsg{Code: r, Text: string(r)}))
	}
}

// namedKeys are the keys that type no text, by the name tea gives them.
var namedKeys = map[string]rune{
	"enter":  tea.KeyEnter,
	"esc":    tea.KeyEscape,
	"tab":    tea.KeyTab,
	"up":     tea.KeyUp,
	"down":   tea.KeyDown,
	"left":   tea.KeyLeft,
	"right":  tea.KeyRight,
	"home":   tea.KeyHome,
	"end":    tea.KeyEnd,
	"pgup":   tea.KeyPgUp,
	"pgdown": tea.KeyPgDown,
}

// keyPress returns the press of a key named as tea names it, such as "a",
// "enter", "ctrl+u" or "shift+right".
func keyPress(k string) tea.KeyPressMsg {
	var mod tea.KeyMod
	if rest, ok := strings.CutPrefix(k, "ctrl+"); ok {
		k, mod = rest, tea.ModCtrl
	} else if rest, ok := strings.CutPrefix(k, "shift+"); ok {
		k, mod = rest, tea.ModShift
	}
	if code, ok := namedKeys[k]; ok {
		return tea.KeyPressMsg{Code: code, Mod: mod}
	}
	r, _ := utf8.DecodeRuneInString(k)
	if mod != 0 {
		return tea.KeyPressMsg{Code: r, Mod: mod}
	}
	return tea.KeyPressMsg{Code: r, Text: k}
}

// render returns the screen, without its styles.
func render(a *app) string {
	return ansi.Strip(a.render())
}

// selectRow moves the cursor of the list of the bugs to the bug titled title.
func selectRow(t *testing.T, a *app, title string) {
	t.Helper()
	press(a, "home")
	for range 10 {
		for _, line := range strings.Split(a.render(), "\n") {
			if strings.Contains(ansi.Strip(line), title) && strings.Contains(line, "\x1b[48") {
				return
			}
		}
		press(a, "down")
	}
	t.Fatalf("no row titled %q", title)
}
