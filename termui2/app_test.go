package termui2

import (
	"fmt"
	"regexp"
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

// fixture is a repository with a few bugs and a board, all created by Ann, the
// user.
type fixture struct {
	repo *cache.RepoCache

	// bugOnBoard is open, and the only card of the board, in its column Todo
	bugOnBoard testBug
	// otherBug is open, and on no board
	otherBug testBug
	// closedBug is closed, and on no board
	closedBug testBug

	// board is titled Sprint, and has two columns, Todo then Done
	board entity.Id
}

// testBug is a bug of the fixture, and what its screen shows of it.
type testBug struct {
	id          entity.Id
	title       string
	description string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := t.Context()
	repo, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = repo.Close() })

	user, err := repo.Identities().New(ctx, "Ann", "ann@example.com")
	require.NoError(t, err)
	require.NoError(t, repo.SetUserIdentity(ctx, user))

	newBug := func(title, description string) testBug {
		b, _, err := repo.Bugs().New(ctx, title, description)
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
		return testBug{id: b.Id(), title: title, description: description}
	}
	f := fixture{
		repo:       repo,
		bugOnBoard: newBug("crash on start", "It **crashes** when starting."),
		otherBug:   newBug("slow search", "Searching takes ages."),
		closedBug:  newBug("typo in the readme", ""),
	}
	// the screen shows its Markdown rendered
	f.bugOnBoard.description = "It crashes when starting."
	change(t, repo, f.closedBug.id, func(b *cache.BugCache) error {
		_, err := b.Close(ctx)
		return err
	})

	bd, _, err := repo.Boards().New(ctx, "Sprint", "the current sprint")
	require.NoError(t, err)
	_, _, err = bd.AddColumn(ctx, "Todo", false, "", "")
	require.NoError(t, err)
	require.NoError(t, bd.Commit(ctx))
	_, _, err = bd.AddColumn(ctx, "Done", false, bd.Snapshot().Columns[0].Id, "")
	require.NoError(t, err)
	require.NoError(t, bd.Commit(ctx))
	f.board = bd.Id()
	addCard(t, repo, f.board, f.bugOnBoard.id, "Todo")

	return f
}

// change changes a bug out of the terminal UI, and commits it.
func change(t *testing.T, repo *cache.RepoCache, id entity.Id, f func(b *cache.BugCache) error) {
	t.Helper()
	b, err := repo.Bugs().Resolve(t.Context(), id)
	require.NoError(t, err)
	require.NoError(t, f(b))
	require.NoError(t, b.Commit(t.Context()))
}

// addComments adds n comments to a bug, "comment 01" and so on, committed.
func addComments(t *testing.T, repo *cache.RepoCache, id entity.Id, n int) {
	t.Helper()
	change(t, repo, id, func(b *cache.BugCache) error {
		for i := range n {
			if _, _, err := b.AddComment(t.Context(), fmt.Sprintf("comment %02d", i+1)); err != nil {
				return err
			}
		}
		return nil
	})
}

// addCard adds a bug at the end of a column of the board, committed.
func addCard(t *testing.T, repo *cache.RepoCache, boardId, bugId entity.Id, column string) {
	t.Helper()
	b, err := repo.Boards().Resolve(t.Context(), boardId)
	require.NoError(t, err)
	_, _, err = b.AddItemEntity(t.Context(), board.Reference{Namespace: bug.Namespace, Id: bugId}, columnOf(t, b.Snapshot(), column), "", "")
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context()))
}

// columnOf returns the id of the column of the board named name.
func columnOf(t *testing.T, snap *board.Snapshot, name string) entity.Id {
	t.Helper()
	for _, c := range snap.Columns {
		if c.Name == name {
			return c.Id
		}
	}
	t.Fatalf("no column %q", name)
	return ""
}

// committedBug reads a bug as the repository holds it, out of any unit of
// work.
func committedBug(t *testing.T, repo *cache.RepoCache, id entity.Id) *bug.Snapshot {
	t.Helper()
	snap, err := repo.Bugs().ResolveSnapshot(t.Context(), id)
	require.NoError(t, err)
	return snap
}

// committedCards returns the cards of a column of the board, in order, as the
// repository holds them: the id of a bug, the title of a draft.
func committedCards(t *testing.T, repo *cache.RepoCache, boardId entity.Id, column string) []string {
	t.Helper()
	snap, err := repo.Boards().ResolveSnapshot(t.Context(), boardId)
	require.NoError(t, err)
	var res []string
	for _, item := range snap.ItemsOf(columnOf(t, snap, column)) {
		if item.IsDraft() {
			res = append(res, item.Title)
		} else {
			res = append(res, item.Entity.Id.String())
		}
	}
	return res
}

// start opens the terminal UI on repo, in a terminal of 120x30.
func start(t *testing.T, repo *cache.RepoCache) *app {
	a := newApp(t.Context(), repo)
	run(a, a.Init())
	resize(a, 120, 30)
	return a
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

// resize changes the size of the terminal.
func resize(a *app, width, height int) {
	run(a, ui.Cmd(tea.WindowSizeMsg{Width: width, Height: height}))
}

// keyPress returns the press of a key named as tea names it, such as "a",
// "enter", "ctrl+u" or "shift+right".
func keyPress(k string) tea.KeyPressMsg {
	// the keys that type no text, by the name tea gives them
	named := map[string]rune{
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
	var mod tea.KeyMod
	if rest, ok := strings.CutPrefix(k, "ctrl+"); ok {
		k, mod = rest, tea.ModCtrl
	} else if rest, ok := strings.CutPrefix(k, "shift+"); ok {
		k, mod = rest, tea.ModShift
	}
	if code, ok := named[k]; ok {
		return tea.KeyPressMsg{Code: code, Mod: mod}
	}
	r, _ := utf8.DecodeRuneInString(k)
	if mod != 0 {
		return tea.KeyPressMsg{Code: r, Mod: mod}
	}
	return tea.KeyPressMsg{Code: r, Text: k}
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

// paste pastes text: the input it goes into changes once. A search waits for
// a pause after each change, which makes it slow to type.
func paste(a *app, text string) {
	run(a, ui.Cmd(tea.PasteMsg{Content: text}))
}

// selectBug moves the cursor of the list of the bugs to a bug.
func selectBug(t *testing.T, a *app, b testBug) {
	t.Helper()
	press(a, "home")
	for range 10 {
		for _, line := range strings.Split(a.render(), "\n") {
			// the row under the cursor has a background
			if strings.Contains(ansi.Strip(line), b.title) && strings.Contains(line, "\x1b[48") {
				return
			}
		}
		press(a, "down")
	}
	t.Fatalf("no row titled %q", b.title)
}

// selectSection moves the cursor of the screen of a bug to the section of its
// sidebar under heading, such as "LABELS".
func selectSection(t *testing.T, a *app, heading string) {
	t.Helper()
	press(a, "right", "home")
	for range 10 {
		if strings.Contains(render(a), "┃ "+heading) {
			return
		}
		press(a, "down")
	}
	t.Fatalf("no section %q", heading)
}

// render returns the screen, without its styles.
func render(a *app) string {
	return ansi.Strip(a.render())
}

// listEnds returns the first and the last lines of the list of the bugs: its
// query, and how many bugs it lists.
func listEnds(a *app) [2]string {
	lines := strings.Split(render(a), "\n")
	// the sections above the screen and the keys below
	return [2]string{strings.TrimSpace(lines[1]), strings.TrimSpace(lines[len(lines)-2])}
}

func TestApp(t *testing.T) {
	ctx := t.Context()

	t.Run("closes a bug from its status, saved on leaving", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		selectSection(t, a, "STATUS")
		press(a, "e")
		require.Contains(t, render(a), "pending")
		require.Equal(t, common.OpenStatus, committedBug(t, f.repo, f.bugOnBoard.id).Status)

		press(a, "q")
		require.Equal(t, common.ClosedStatus, committedBug(t, f.repo, f.bugOnBoard.id).Status)
		require.NotContains(t, render(a), "pending")
		require.NotContains(t, render(a), f.bugOnBoard.title, "the list shows the open bugs")
	})

	t.Run("saves the changes on quitting", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "x")
		require.Equal(t, common.OpenStatus, committedBug(t, f.repo, f.bugOnBoard.id).Status)

		_, cmd := a.Update(keyPress("ctrl+c"))
		require.Equal(t, tea.QuitMsg{}, cmd())
		require.Equal(t, common.ClosedStatus, committedBug(t, f.repo, f.bugOnBoard.id).Status)
	})

	t.Run("saves the changes of the section left", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "x", "tab")
		require.Equal(t, common.ClosedStatus, committedBug(t, f.repo, f.bugOnBoard.id).Status)

		press(a, "1")
		screen := render(a)
		require.Contains(t, screen, f.bugOnBoard.description, "the section comes back on the bug")
		require.NotContains(t, screen, "pending")
	})

	t.Run("shows a bug created outside once told of the change", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		b, _, err := f.repo.Bugs().New(ctx, "made elsewhere", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
		require.NotContains(t, render(a), "made elsewhere")

		run(a, ui.Cmd(changedMsg{}))
		require.Contains(t, render(a), "made elsewhere")
	})

	t.Run("refreshes a bug keeping what it staged", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "l")
		typeText(a, "urgent")
		press(a, "enter")

		change(t, f.repo, f.bugOnBoard.id, func(b *cache.BugCache) error {
			_, _, err := b.AddComment(ctx, "a comment made elsewhere")
			return err
		})
		require.NotContains(t, render(a), "a comment made elsewhere")

		run(a, ui.Cmd(changedMsg{}))
		screen := render(a)
		require.Contains(t, screen, "a comment made elsewhere")
		require.Contains(t, screen, "urgent", "the staged label still shows")
		require.Contains(t, screen, "pending")

		press(a, "q")
		snap := committedBug(t, f.repo, f.bugOnBoard.id)
		require.Equal(t, []common.Label{"urgent"}, snap.Labels)
		require.Len(t, snap.Comments, 2)
	})

	t.Run("shows how to leave and get help, however narrow", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)
		resize(a, 60, 20)

		lines := strings.Split(render(a), "\n")
		footer := lines[len(lines)-1]
		require.Contains(t, footer, "q quit • ? help")
		require.Contains(t, footer, "enter open")

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		lines = strings.Split(render(a), "\n")
		require.Contains(t, lines[len(lines)-1], "q back • ? help")
	})

	t.Run("goes through the sections with tab", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		press(a, "tab")
		require.Equal(t, 1, a.current)
		press(a, "tab")
		require.Equal(t, 0, a.current)
		press(a, "shift+tab")
		require.Equal(t, 1, a.current)
	})

	t.Run("shows the sections in the header, under their keys", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		header, _, _ := strings.Cut(render(a), "\n")
		require.True(t, strings.HasPrefix(header, " 1 Bugs   2 Boards "), header)
		press(a, "2")
		require.Equal(t, 1, a.current)
	})

	t.Run("shows every key of each screen in the help, in a terminal of 80x24", func(t *testing.T) {
		for name, keys := range map[string][]string{
			"list of the bugs":   nil,
			"bug":                {"enter"},
			"identity":           {"enter", "right", "end", "enter"},
			"list of the boards": {"2"},
			"board":              {"2", "enter"},
		} {
			t.Run(name, func(t *testing.T) {
				f := newFixture(t)
				a := start(t, f.repo)
				press(a, keys...)
				resize(a, 80, 24)
				before := a.top()

				press(a, "?")
				screen := render(a)
				for _, column := range append(a.top().screen.Keys().FullHelp(), a.globalKeys().Full()) {
					for _, k := range column {
						require.Regexp(t, regexp.QuoteMeta(k.Help().Key)+` +`+regexp.QuoteMeta(k.Help().Desc), screen)
					}
				}
				require.Contains(t, screen, "Press any key to close.")

				// the key closing the help does nothing else
				press(a, "q")
				require.NotContains(t, render(a), "Press any key to close.")
				require.Same(t, before, a.top())
			})
		}
	})
}

func TestBugList(t *testing.T) {
	ctx := t.Context()

	t.Run("lists the open bugs", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		screen := render(a)
		require.Contains(t, screen, f.bugOnBoard.title)
		require.Contains(t, screen, f.otherBug.title)
		require.NotContains(t, screen, f.closedBug.title)
		require.Equal(t, [2]string{"status:open", "2 bugs"}, listEnds(a))
	})

	t.Run("shows the status of the bugs after their id, blocked for those waiting", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)
		screen := render(a)
		require.Regexp(t, `ID +STATUS +TITLE`, screen)
		require.Contains(t, screen, f.bugOnBoard.id.Human()+" ● open "+f.bugOnBoard.title)

		press(a, "/", "ctrl+u", "enter")
		require.Contains(t, render(a), "closed "+f.closedBug.title)

		change(t, f.repo, f.bugOnBoard.id, func(b *cache.BugCache) error {
			_, _, err := b.ChangeDependencies(ctx, []entity.Id{f.otherBug.id}, nil)
			return err
		})
		run(a, ui.Cmd(changedMsg{}))
		screen = render(a)
		require.Contains(t, screen, f.bugOnBoard.id.Human()+" ● blocked "+f.bugOnBoard.title)
		require.Equal(t, 1, strings.Count(screen, "blocked"), "the title has nothing after it")
	})

	t.Run("shows the labels lined up on the right, as boxes when the names don't fit", func(t *testing.T) {
		f := newFixture(t)
		label := func(id entity.Id, labels ...string) {
			change(t, f.repo, id, func(b *cache.BugCache) error {
				_, _, err := b.ChangeLabels(ctx, labels, nil)
				return err
			})
		}
		label(f.bugOnBoard.id, "bug")
		label(f.otherBug.id, "performance", "regression", "search")

		a := start(t, f.repo)
		// labelsEnd returns the cell where the labels end on the row of the bug
		// titled title.
		labelsEnd := func(title, labels string) int {
			for line := range strings.SplitSeq(render(a), "\n") {
				if strings.Contains(line, title) {
					i := strings.Index(line, labels)
					require.GreaterOrEqual(t, i, 0, "the row of %q shows %q", title, labels)
					return ansi.StringWidth(line[:i] + labels)
				}
			}
			t.Fatalf("no row titled %q", title)
			return 0
		}
		require.Equal(t, labelsEnd(f.bugOnBoard.title, "◼ bug"), labelsEnd(f.otherBug.title, "◼ performance ◼ regression ◼ search"))

		resize(a, 60, 20)
		screen := render(a)
		require.Contains(t, screen, "◼ ◼ ◼")
		require.NotContains(t, screen, "performance")
	})

	t.Run("shows at the bottom which bugs show, when they don't all fit", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)
		press(a, "/", "ctrl+u", "enter")
		require.Equal(t, [2]string{"", "3 bugs"}, listEnds(a))

		// the screen keeps two rows for the bugs
		resize(a, 120, 7)
		require.Equal(t, "1–2 of 3 bugs", listEnds(a)[1])
		press(a, "pgdown")
		require.Equal(t, "2–3 of 3 bugs", listEnds(a)[1])
	})

	t.Run("searches as one types", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		press(a, "/")
		require.Contains(t, render(a), "Search")
		press(a, "ctrl+u")
		paste(a, "status:closed")
		// the list follows the query being typed, the prompt still open
		require.Contains(t, render(a), f.closedBug.title)
		require.NotContains(t, render(a), f.bugOnBoard.title)

		press(a, "enter")
		require.Nil(t, a.overlay)
		require.Equal(t, [2]string{"status:closed", "1 bug"}, listEnds(a))

		press(a, "/", "ctrl+u")
		paste(a, "status:")
		require.Contains(t, render(a), "status", "the error of the query shows")
		press(a, "esc")
		require.Equal(t, [2]string{"status:closed", "1 bug"}, listEnds(a), "escape goes back to the last query")
	})

	t.Run("types a new term after the query", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		press(a, "/")
		// a word of the title of the bug on the board
		paste(a, "crash")
		press(a, "enter")
		require.Equal(t, [2]string{"status:open crash", "1 bug"}, listEnds(a))
	})

	t.Run("creates a bug", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		run(a, ui.Cmd(ui.NewBugMsg{Title: "new one", Message: "a message"}))
		require.Contains(t, render(a), "new one")
		require.Contains(t, render(a), "pending")

		press(a, "q")
		q, err := query.Parse(`title:"new one"`)
		require.NoError(t, err)
		ids, err := f.repo.Bugs().Query(ctx, q)
		require.NoError(t, err)
		require.Len(t, ids, 1)
		require.Contains(t, render(a), "new one", "the list shows the new bug")
	})

	t.Run("keeps the search and the cursor of the list when coming back to it", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)
		// every bug, the closed one too
		press(a, "/", "ctrl+u", "enter")

		// the last one is neither the first row, nor listed by default
		press(a, "end", "enter")
		opened := a.top().screen.Title()
		require.Len(t, a.sections[0].stack, 2)
		press(a, "q")
		require.Equal(t, [2]string{"", "3 bugs"}, listEnds(a))
		press(a, "enter")
		require.Equal(t, opened, a.top().screen.Title(), "back from a bug")

		press(a, "q", "tab", "tab")
		require.Equal(t, [2]string{"", "3 bugs"}, listEnds(a))
		press(a, "enter")
		require.Equal(t, opened, a.top().screen.Title(), "back from another section")
	})
}

func TestBug(t *testing.T) {
	ctx := t.Context()

	t.Run("opens a bug and goes back", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		screen := render(a)
		require.Contains(t, screen, f.bugOnBoard.description)
		require.Contains(t, screen, "LABELS")
		require.Contains(t, screen, "Sprint · Todo", "the sidebar shows the board")

		press(a, "q")
		require.Equal(t, [2]string{"status:open", "2 bugs"}, listEnds(a))
	})

	t.Run("scrolls a long bug by pages, and to its ends", func(t *testing.T) {
		f := newFixture(t)
		addComments(t, f.repo, f.bugOnBoard.id, 20)

		a := start(t, f.repo)
		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		require.Contains(t, render(a), f.bugOnBoard.description)
		require.NotContains(t, render(a), "comment 20")

		press(a, "end")
		require.Contains(t, render(a), "comment 20")
		require.NotContains(t, render(a), f.bugOnBoard.description)

		press(a, "home")
		require.Contains(t, render(a), f.bugOnBoard.description)

		press(a, "pgdown")
		screen := render(a)
		require.NotContains(t, screen, f.bugOnBoard.description)
		require.NotContains(t, screen, "comment 20")
		press(a, "pgup")
		require.Contains(t, render(a), f.bugOnBoard.description)
	})

	t.Run("changes the title of a bug", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "t", "ctrl+u")
		typeText(a, "a new title")
		press(a, "enter")
		require.Contains(t, render(a), "a new title")
		require.Equal(t, f.bugOnBoard.title, committedBug(t, f.repo, f.bugOnBoard.id).Title)

		press(a, "q")
		require.Equal(t, "a new title", committedBug(t, f.repo, f.bugOnBoard.id).Title)
	})

	t.Run("changes the labels of a bug in its screen", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "l")
		require.Contains(t, render(a), "Labels")
		typeText(a, "urgent")
		require.Contains(t, render(a), `+ create "urgent"`)
		press(a, "enter")

		require.Nil(t, a.overlay)
		require.Contains(t, render(a), "urgent")
		require.Empty(t, committedBug(t, f.repo, f.bugOnBoard.id).Labels)

		press(a, "q")
		require.Equal(t, []common.Label{"urgent"}, committedBug(t, f.repo, f.bugOnBoard.id).Labels)
	})

	t.Run("adds a dependency, which blocks the bug", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "d")
		typeText(a, f.otherBug.id.Human())
		press(a, "enter")
		require.Contains(t, render(a), "blocked")

		press(a, "q")
		require.Equal(t, []entity.Id{f.otherBug.id}, committedBug(t, f.repo, f.bugOnBoard.id).Dependencies)
	})

	t.Run("offers to assign the user first", func(t *testing.T) {
		f := newFixture(t)
		// sorted before the user
		_, err := f.repo.Identities().New(ctx, "Aaron", "aaron@example.com")
		require.NoError(t, err)
		user, err := f.repo.GetUserIdentity(ctx)
		require.NoError(t, err)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "a")
		require.Regexp(t, `Ann \w+ \(me\)(.|\n)*Aaron`, render(a))
		press(a, "enter", "q")
		require.Equal(t, []entity.Id{user.Id()}, committedBug(t, f.repo, f.bugOnBoard.id).Assignees)
	})

	t.Run("puts a bug on a board, or moves it there when on it already", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.otherBug)
		press(a, "enter", "b")
		require.Contains(t, render(a), "Add to the board")
		press(a, "enter")
		require.Contains(t, render(a), "Column of Sprint")
		typeText(a, "done")
		press(a, "enter")
		require.Contains(t, render(a), "Sprint · Done")
		require.Empty(t, committedCards(t, f.repo, f.board, "Done"))

		press(a, "q")
		require.Equal(t, []string{f.otherBug.id.String()}, committedCards(t, f.repo, f.board, "Done"))

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "b")
		require.Contains(t, render(a), "Sprint · in Todo")
		press(a, "enter")
		typeText(a, "done")
		press(a, "enter", "q")
		require.Empty(t, committedCards(t, f.repo, f.board, "Todo"))
		require.Equal(t, []string{f.otherBug.id.String(), f.bugOnBoard.id.String()}, committedCards(t, f.repo, f.board, "Done"))
	})

	t.Run("opens a bug from the sidebar of another", func(t *testing.T) {
		f := newFixture(t)
		change(t, f.repo, f.bugOnBoard.id, func(b *cache.BugCache) error {
			_, _, err := b.ChangeDependencies(ctx, []entity.Id{f.otherBug.id}, nil)
			return err
		})

		a := start(t, f.repo)
		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		selectSection(t, a, "DEPENDENCIES")
		press(a, "enter")
		require.Contains(t, render(a), f.otherBug.description)
		require.Len(t, a.sections[0].stack, 3)
	})

	t.Run("keeps a bug scrolled when coming back to it", func(t *testing.T) {
		f := newFixture(t)
		addComments(t, f.repo, f.bugOnBoard.id, 20)
		change(t, f.repo, f.bugOnBoard.id, func(b *cache.BugCache) error {
			_, _, err := b.ChangeDependencies(ctx, []entity.Id{f.otherBug.id}, nil)
			return err
		})
		a := start(t, f.repo)
		comments := func() []string {
			return regexp.MustCompile(`comment \d\d`).FindAllString(render(a), -1)
		}

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter", "pgdown", "pgdown")
		shown := comments()
		require.NotEmpty(t, shown)
		require.NotContains(t, shown, "comment 01")
		require.NotContains(t, shown, "comment 20")

		selectSection(t, a, "DEPENDENCIES")
		press(a, "enter")
		require.Equal(t, f.otherBug.id.Human(), a.top().screen.Title())
		press(a, "q")
		require.Equal(t, shown, comments(), "back from a bug")
		press(a, "enter")
		require.Equal(t, f.otherBug.id.Human(), a.top().screen.Title(), "the cursor is still on the dependencies")

		press(a, "q", "tab", "tab")
		require.Equal(t, shown, comments(), "back from another section")
	})

	t.Run("shows an assignee absent from the repository, to remove it", func(t *testing.T) {
		f := newFixture(t)
		absent := entity.DeriveId([]byte("absent"))
		change(t, f.repo, f.bugOnBoard.id, func(b *cache.BugCache) error {
			_, _, err := b.ChangeAssignees(ctx, []entity.Id{absent}, nil)
			return err
		})
		a := start(t, f.repo)

		require.Contains(t, render(a), absent.Human(), "in the list of the bugs")
		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		require.Regexp(t, `ASSIGNEES a *\n.*`+absent.Human()+` \(unknown\)`, render(a))

		selectSection(t, a, "ASSIGNEES")
		press(a, "enter")
		require.Contains(t, render(a), "identity doesn't exist")
		press(a, "q", "a")
		typeText(a, absent.Human())
		require.Contains(t, render(a), absent.Human()+" (unknown)")
		press(a, "enter")
		require.Regexp(t, `ASSIGNEES a *\n.*none`, render(a))
		press(a, "q")
		require.Empty(t, committedBug(t, f.repo, f.bugOnBoard.id).Assignees)
	})

	t.Run("shows a dependency absent from the repository, which blocks the bug, to remove it", func(t *testing.T) {
		f := newFixture(t)
		absent := entity.DeriveId([]byte("absent"))
		change(t, f.repo, f.bugOnBoard.id, func(b *cache.BugCache) error {
			_, _, err := b.ChangeDependencies(ctx, []entity.Id{absent}, nil)
			return err
		})
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		require.Contains(t, render(a), "blocked")
		require.Regexp(t, `DEPENDENCIES d *\n.*`+absent.Human()+` \(unknown\)`, render(a))

		selectSection(t, a, "DEPENDENCIES")
		press(a, "enter")
		require.Contains(t, render(a), "bug doesn't exist")
		press(a, "q", "d")
		typeText(a, absent.Human())
		require.Contains(t, render(a), absent.Human()+" (unknown)")
		press(a, "enter")
		require.Regexp(t, `DEPENDENCIES d *\n.*none`, render(a))
		require.NotContains(t, render(a), "blocked")
		press(a, "q")
		require.Empty(t, committedBug(t, f.repo, f.bugOnBoard.id).Dependencies)
	})
}

func TestIdentity(t *testing.T) {
	ctx := t.Context()

	t.Run("opens the assignee of a bug, on the bugs assigned to them", func(t *testing.T) {
		f := newFixture(t)
		change(t, f.repo, f.bugOnBoard.id, func(b *cache.BugCache) error {
			_, _, err := b.ChangeAssignees(ctx, []entity.Id{b.Snapshot().Author.Id()}, nil)
			return err
		})
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		selectSection(t, a, "ASSIGNEES")
		press(a, "enter")
		screen := render(a)
		require.Contains(t, screen, " Assigned 1   Created 2   Participated 2 ")
		require.Contains(t, screen, "status:open assignee:")
		require.Contains(t, screen, f.bugOnBoard.title)
		require.NotContains(t, screen, f.otherBug.title)
	})

	t.Run("opens a participant of a bug, and goes back", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		selectSection(t, a, "PARTICIPANTS")
		press(a, "enter")
		require.Contains(t, render(a), " Assigned 0   Created 2   Participated 2 ")

		press(a, "right")
		screen := render(a)
		require.Contains(t, screen, f.bugOnBoard.title)
		require.Contains(t, screen, f.otherBug.title)

		press(a, "q")
		require.Contains(t, render(a), f.bugOnBoard.description, "back on the bug")
		press(a, "enter")
		require.Contains(t, render(a), " Assigned 0   Created 2 ", "the cursor is still on the participants")
	})

	t.Run("keeps the search of an identity when coming back from a bug", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		selectBug(t, a, f.bugOnBoard)
		press(a, "enter")
		selectSection(t, a, "PARTICIPANTS")
		press(a, "enter", "right", "/")
		// a word of the title of the other bug
		paste(a, " title:slow")
		press(a, "enter")
		require.NotContains(t, render(a), f.bugOnBoard.title)

		press(a, "enter")
		require.NotContains(t, render(a), "title:slow", "the bug is open")
		press(a, "q")
		screen := render(a)
		require.Contains(t, screen, "title:slow")
		require.Contains(t, screen, f.otherBug.title)
		require.NotContains(t, screen, f.bugOnBoard.title)
	})
}

func TestBoards(t *testing.T) {
	ctx := t.Context()

	t.Run("moves a card to the next column", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		press(a, "2", "enter")
		screen := render(a)
		require.Contains(t, screen, "Todo")
		require.Contains(t, screen, "Done")
		require.Contains(t, screen, f.bugOnBoard.title)

		press(a, "shift+right")
		require.Contains(t, render(a), "pending")
		require.Equal(t, []string{f.bugOnBoard.id.String()}, committedCards(t, f.repo, f.board, "Todo"))

		press(a, "q")
		require.Empty(t, committedCards(t, f.repo, f.board, "Todo"))
		require.Equal(t, []string{f.bugOnBoard.id.String()}, committedCards(t, f.repo, f.board, "Done"))
	})

	t.Run("moves a card down its column, never past an end", func(t *testing.T) {
		f := newFixture(t)
		addCard(t, f.repo, f.board, f.otherBug.id, "Todo")
		a := start(t, f.repo)

		press(a, "2", "enter")
		// the first card of the first column goes neither up nor left
		press(a, "shift+up", "shift+left")
		require.NotContains(t, render(a), "pending")

		press(a, "shift+down")
		require.Contains(t, render(a), "pending")
		// the cursor follows the card, now the last one, which goes no further
		press(a, "shift+down", "q")
		require.Equal(t, []string{f.otherBug.id.String(), f.bugOnBoard.id.String()}, committedCards(t, f.repo, f.board, "Todo"))
	})

	t.Run("moves a card up its column, and back to the previous column", func(t *testing.T) {
		f := newFixture(t)
		addCard(t, f.repo, f.board, f.otherBug.id, "Todo")
		addCard(t, f.repo, f.board, f.closedBug.id, "Done")
		a := start(t, f.repo)

		press(a, "2", "enter", "down", "shift+up")
		require.Contains(t, render(a), "pending")

		// the card of the last column goes no further right, and goes left at
		// its place in its column
		press(a, "right", "shift+right", "shift+left", "q")
		require.Equal(t, []string{f.closedBug.id.String(), f.otherBug.id.String(), f.bugOnBoard.id.String()}, committedCards(t, f.repo, f.board, "Todo"))
		require.Empty(t, committedCards(t, f.repo, f.board, "Done"))
	})

	t.Run("removes a card once confirmed", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		press(a, "2", "enter", "D")
		require.Contains(t, render(a), fmt.Sprintf("Remove %q from the board?", f.bugOnBoard.title))
		press(a, "n")
		require.Nil(t, a.overlay)
		require.Contains(t, render(a), f.bugOnBoard.title)
		require.NotContains(t, render(a), "pending")

		press(a, "D", "y")
		require.NotContains(t, render(a), f.bugOnBoard.title)
		press(a, "q")
		require.Empty(t, committedCards(t, f.repo, f.board, "Todo"))
	})

	t.Run("adds a bug to the column under the cursor", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		press(a, "2", "enter", "a")
		screen := render(a)
		require.Contains(t, screen, "Add a bug to Todo")
		require.Contains(t, screen, f.closedBug.title)
		typeText(a, f.otherBug.id.Human())
		press(a, "enter")
		require.Contains(t, render(a), f.otherBug.title)

		press(a, "q")
		require.Equal(t, []string{f.bugOnBoard.id.String(), f.otherBug.id.String()}, committedCards(t, f.repo, f.board, "Todo"))
	})

	t.Run("adds a draft to a board, and edits it", func(t *testing.T) {
		f := newFixture(t)
		a := start(t, f.repo)

		press(a, "2", "enter", "n")
		typeText(a, "write the docs")
		press(a, "enter")
		require.Contains(t, render(a), "write the docs")

		// the cursor is on the new draft
		press(a, "e", "ctrl+u")
		typeText(a, "write the guide")
		press(a, "enter")
		require.Contains(t, render(a), "write the guide")
		require.NotContains(t, render(a), "write the docs")

		press(a, "q")
		require.Equal(t, []string{f.bugOnBoard.id.String(), "write the guide"}, committedCards(t, f.repo, f.board, "Todo"))
	})

	t.Run("keeps the cursor of a board on its card when coming back to it", func(t *testing.T) {
		f := newFixture(t)
		addCard(t, f.repo, f.board, f.otherBug.id, "Done")
		addCard(t, f.repo, f.board, f.closedBug.id, "Done")
		a := start(t, f.repo)

		// the second card of the second column
		press(a, "2", "enter", "right", "down", "enter")
		require.Equal(t, f.closedBug.id.Human(), a.top().screen.Title())
		press(a, "q", "enter")
		require.Equal(t, f.closedBug.id.Human(), a.top().screen.Title(), "back from a bug")

		press(a, "q", "tab", "tab", "enter")
		require.Equal(t, f.closedBug.id.Human(), a.top().screen.Title(), "back from another section")
	})

	t.Run("shows a card whose bug is absent from the repository, to remove it", func(t *testing.T) {
		f := newFixture(t)
		absent := entity.DeriveId([]byte("absent"))
		addCard(t, f.repo, f.board, absent, "Done")
		a := start(t, f.repo)

		press(a, "2", "enter", "right")
		require.Contains(t, render(a), absent.Human())
		require.Contains(t, render(a), "not in this repository")

		press(a, "enter")
		require.Contains(t, render(a), "this item refers to an entity absent from the repository")
		require.Len(t, a.sections[1].stack, 2, "nothing opened")

		press(a, "D", "y", "q")
		require.Empty(t, committedCards(t, f.repo, f.board, "Done"))
	})

	t.Run("lists the boards, hiding columns from the right when narrow", func(t *testing.T) {
		f := newFixture(t)
		backlog, _, err := f.repo.Boards().New(ctx, "Backlog", "")
		require.NoError(t, err)
		require.NoError(t, backlog.Commit(ctx))
		a := start(t, f.repo)
		press(a, "2")

		// lines returns the lines of the screen in a terminal of that width
		lines := func(width int) []string {
			resize(a, width, 20)
			res := strings.Split(render(a), "\n")
			for i, line := range res {
				require.LessOrEqual(t, ansi.StringWidth(line), width)
				res[i] = strings.Join(strings.Fields(line), " ")
			}
			return res
		}

		wide := lines(120)
		require.Equal(t, "2 boards", wide[1])
		require.Equal(t, "TITLE COLUMNS ITEMS UPDATED", wide[2])
		rows := strings.Join(wide[3:5], "\n")
		require.Regexp(t, `(?m)^Sprint · the current sprint 2 1 (now|.* ago)$`, rows)
		require.Regexp(t, `(?m)^Backlog 0 0 (now|.* ago)$`, rows)

		require.Equal(t, "TITLE COLUMNS ITEMS", lines(50)[2])
		require.Equal(t, "TITLE COLUMNS", lines(40)[2])
		require.Equal(t, "TITLE", lines(30)[2])
	})

	t.Run("tells when there is no board", func(t *testing.T) {
		f := newFixture(t)
		require.NoError(t, f.repo.Boards().Remove(ctx, f.board.String()))
		a := start(t, f.repo)
		press(a, "2")
		require.Contains(t, render(a), "There is no board in this repository.")
		press(a, "enter")
		require.Len(t, a.sections[1].stack, 1)
	})
}
