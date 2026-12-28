package termui2

import (
	"fmt"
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

	// run runs cmd, and the commands that the messages it brings lead to, until
	// there is none left.
	var run func(a *app, cmd tea.Cmd)
	run = func(a *app, cmd tea.Cmd) {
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

	// keyPress returns the press of a key named as tea names it, such as "a",
	// "enter", "ctrl+u" or "shift+right".
	keyPress := func(k string) tea.KeyPressMsg {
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
	press := func(a *app, keys ...string) {
		for _, k := range keys {
			run(a, ui.Cmd(keyPress(k)))
		}
	}

	// typeText types text, one key at a time.
	typeText := func(a *app, text string) {
		for _, r := range text {
			run(a, ui.Cmd(tea.KeyPressMsg{Code: r, Text: string(r)}))
		}
	}

	// paste pastes text: the input it goes into changes once.
	paste := func(a *app, text string) {
		run(a, ui.Cmd(tea.PasteMsg{Content: text}))
	}

	// render returns the screen, without its styles.
	render := func(a *app) string {
		return ansi.Strip(a.render())
	}

	// listEnds returns the first and the last lines of the list of the bugs: its
	// query, and how many bugs it lists.
	listEnds := func(a *app) [2]string {
		lines := strings.Split(render(a), "\n")
		// the sections above the screen and the keys below
		return [2]string{strings.TrimSpace(lines[1]), strings.TrimSpace(lines[len(lines)-2])}
	}

	// selectRow moves the cursor of the list of the bugs to the bug titled title.
	selectRow := func(t *testing.T, a *app, title string) {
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

	// newRepo returns a repository with two open bugs and a closed one, and a
	// board holding the first bug in its column Todo, before its column Done.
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
	start := func(repo *cache.RepoCache) *app {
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

	// columnOf returns the id of the column of the board named name.
	columnOf := func(t *testing.T, snap *board.Snapshot, name string) entity.Id {
		for _, c := range snap.Columns {
			if c.Name == name {
				return c.Id
			}
		}
		t.Fatalf("no column %q", name)
		return ""
	}

	// committedCards returns the cards of a column of the board, in order, as
	// the repository holds them: the id of a bug, the title of a draft.
	committedCards := func(t *testing.T, repo *cache.RepoCache, boardId entity.Id, column string) []string {
		snap, err := repo.Boards().ResolveSnapshot(ctx, boardId)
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

	// addCard adds a bug at the end of a column of the board, committed.
	addCard := func(t *testing.T, repo *cache.RepoCache, boardId, bugId entity.Id, column string) {
		b, err := repo.Boards().Resolve(ctx, boardId)
		require.NoError(t, err)
		_, _, err = b.AddItemEntity(ctx, board.Reference{Namespace: bug.Namespace, Id: bugId}, columnOf(t, b.Snapshot(), column), "", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
	}

	t.Run("lists the open bugs", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		screen := render(a)
		require.Contains(t, screen, "crash on start")
		require.Contains(t, screen, "slow search")
		require.NotContains(t, screen, "typo in the readme")
		require.Equal(t, [2]string{"status:open", "2 bugs"}, listEnds(a))
	})

	t.Run("shows the status of the bugs after their id, blocked for those waiting", func(t *testing.T) {
		repo, first, second, _, _ := newRepo(t)
		a := start(repo)
		screen := render(a)
		require.Regexp(t, `ID +STATUS +TITLE`, screen)
		require.Contains(t, screen, first.Human()+" ● open crash on start")

		press(a, "/", "ctrl+u", "enter")
		require.Contains(t, render(a), "closed typo in the readme")

		b, err := repo.Bugs().Resolve(ctx, first)
		require.NoError(t, err)
		_, _, err = b.ChangeDependencies(ctx, []entity.Id{second}, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
		run(a, ui.Cmd(changedMsg{}))
		screen = render(a)
		require.Contains(t, screen, first.Human()+" ● blocked crash on start")
		require.Equal(t, 1, strings.Count(screen, "blocked"), "the title has nothing after it")
	})

	t.Run("shows the labels lined up on the right, as boxes when the names don't fit", func(t *testing.T) {
		repo, first, second, _, _ := newRepo(t)
		label := func(id entity.Id, labels ...string) {
			b, err := repo.Bugs().Resolve(ctx, id)
			require.NoError(t, err)
			_, _, err = b.ChangeLabels(ctx, labels, nil)
			require.NoError(t, err)
			require.NoError(t, b.Commit(ctx))
		}
		label(first, "bug")
		label(second, "performance", "regression", "search")

		a := start(repo)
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
		require.Equal(t, labelsEnd("crash on start", "◼ bug"), labelsEnd("slow search", "◼ performance ◼ regression ◼ search"))

		run(a, ui.Cmd(tea.WindowSizeMsg{Width: 60, Height: 20}))
		screen := render(a)
		require.Contains(t, screen, "◼ ◼ ◼")
		require.NotContains(t, screen, "performance")
	})

	t.Run("shows at the bottom which bugs show, when they don't all fit", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)
		press(a, "/", "ctrl+u", "enter")
		require.Equal(t, [2]string{"", "3 bugs"}, listEnds(a))

		// the screen keeps two rows for the bugs
		run(a, ui.Cmd(tea.WindowSizeMsg{Width: 120, Height: 7}))
		require.Equal(t, "1–2 of 3 bugs", listEnds(a)[1])
		press(a, "pgdown")
		require.Equal(t, "2–3 of 3 bugs", listEnds(a)[1])
	})

	t.Run("searches as one types", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		press(a, "/")
		require.Contains(t, render(a), "Search")
		press(a, "ctrl+u")
		paste(a, "status:closed")
		// the list follows the query being typed, the prompt still open
		require.Contains(t, render(a), "typo in the readme")
		require.NotContains(t, render(a), "crash on start")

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
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		press(a, "/")
		paste(a, "crash")
		press(a, "enter")
		require.Equal(t, [2]string{"status:open crash", "1 bug"}, listEnds(a))
	})

	t.Run("closes a bug from its status, saved on leaving", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(repo)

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

	t.Run("saves the changes on quitting", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "x")
		require.Equal(t, common.OpenStatus, committedBug(t, repo, first).Status)

		_, cmd := a.Update(keyPress("ctrl+c"))
		require.Equal(t, tea.QuitMsg{}, cmd())
		require.Equal(t, common.ClosedStatus, committedBug(t, repo, first).Status)
	})

	t.Run("saves the changes of the section left", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "x", "tab")
		require.Equal(t, common.ClosedStatus, committedBug(t, repo, first).Status)

		press(a, "1")
		screen := render(a)
		require.Contains(t, screen, "It crashes when starting.", "the section comes back on the bug")
		require.NotContains(t, screen, "pending")
	})

	t.Run("opens the assignee of a bug, on the bugs assigned to them", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		b, err := repo.Bugs().Resolve(ctx, first)
		require.NoError(t, err)
		_, _, err = b.ChangeAssignees(ctx, []entity.Id{b.Snapshot().Author.Id()}, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
		a := start(repo)

		selectRow(t, a, "crash on start")
		// the sidebar starts on the status, above the labels and the assignees
		press(a, "enter", "right", "down", "down", "enter")
		screen := render(a)
		require.Contains(t, screen, " Assigned 1   Created 2   Participated 2 ")
		require.Contains(t, screen, "status:open assignee:")
		require.Contains(t, screen, "crash on start")
		require.NotContains(t, screen, "slow search")
	})

	t.Run("opens a participant of a bug, and goes back", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		selectRow(t, a, "crash on start")
		// the participants end the sidebar
		press(a, "enter", "right", "end", "enter")
		require.Contains(t, render(a), " Assigned 0   Created 2   Participated 2 ")

		press(a, "right")
		screen := render(a)
		require.Contains(t, screen, "crash on start")
		require.Contains(t, screen, "slow search")

		press(a, "q")
		require.Contains(t, render(a), "It crashes when starting.", "back on the bug")
		press(a, "enter")
		require.Contains(t, render(a), " Assigned 0   Created 2 ", "the cursor is still on the participants")
	})

	t.Run("keeps the search of an identity when coming back from a bug", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "right", "end", "enter", "right", "/")
		typeText(a, " title:slow")
		press(a, "enter")
		require.NotContains(t, render(a), "crash on start")

		press(a, "enter")
		require.NotContains(t, render(a), "title:slow", "the bug is open")
		press(a, "q")
		screen := render(a)
		require.Contains(t, screen, "title:slow")
		require.Contains(t, screen, "slow search")
		require.NotContains(t, screen, "crash on start")
	})

	t.Run("opens a bug and goes back", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		selectRow(t, a, "crash on start")
		press(a, "enter")
		screen := render(a)
		require.Contains(t, screen, "It crashes when starting.")
		require.Contains(t, screen, "LABELS")
		require.Contains(t, screen, "Sprint · Todo", "the sidebar shows the board")

		press(a, "q")
		require.Equal(t, [2]string{"status:open", "2 bugs"}, listEnds(a))
	})

	t.Run("scrolls a long bug by pages, and to its ends", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		b, err := repo.Bugs().Resolve(ctx, first)
		require.NoError(t, err)
		for i := range 20 {
			_, _, err = b.AddComment(ctx, fmt.Sprintf("comment %02d", i+1))
			require.NoError(t, err)
		}
		require.NoError(t, b.Commit(ctx))

		a := start(repo)
		selectRow(t, a, "crash on start")
		press(a, "enter")
		require.Contains(t, render(a), "It crashes when starting.")
		require.NotContains(t, render(a), "comment 20")

		press(a, "end")
		require.Contains(t, render(a), "comment 20")
		require.NotContains(t, render(a), "It crashes when starting.")

		press(a, "home")
		require.Contains(t, render(a), "It crashes when starting.")

		press(a, "pgdown")
		screen := render(a)
		require.NotContains(t, screen, "It crashes when starting.")
		require.NotContains(t, screen, "comment 20")
		press(a, "pgup")
		require.Contains(t, render(a), "It crashes when starting.")
	})

	t.Run("changes the title of a bug", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "t", "ctrl+u")
		typeText(a, "crash at startup")
		press(a, "enter")
		require.Contains(t, render(a), "crash at startup")
		require.Equal(t, "crash on start", committedBug(t, repo, first).Title)

		press(a, "q")
		require.Equal(t, "crash at startup", committedBug(t, repo, first).Title)
	})

	t.Run("changes the labels of a bug in its screen", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(repo)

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

	t.Run("shows a bug created outside once told of the change", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		b, _, err := repo.Bugs().New(ctx, "made elsewhere", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
		require.NotContains(t, render(a), "made elsewhere")

		run(a, ui.Cmd(changedMsg{}))
		require.Contains(t, render(a), "made elsewhere")
	})

	t.Run("refreshes a bug keeping what it staged", func(t *testing.T) {
		repo, first, _, _, _ := newRepo(t)
		a := start(repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "l")
		typeText(a, "urgent")
		press(a, "enter")

		b, err := repo.Bugs().Resolve(ctx, first)
		require.NoError(t, err)
		_, _, err = b.AddComment(ctx, "a comment made elsewhere")
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
		require.NotContains(t, render(a), "a comment made elsewhere")

		run(a, ui.Cmd(changedMsg{}))
		screen := render(a)
		require.Contains(t, screen, "a comment made elsewhere")
		require.Contains(t, screen, "urgent", "the staged label still shows")
		require.Contains(t, screen, "pending")

		press(a, "q")
		snap := committedBug(t, repo, first)
		require.Equal(t, []common.Label{"urgent"}, snap.Labels)
		require.Len(t, snap.Comments, 2)
	})

	t.Run("adds a dependency, which blocks the bug", func(t *testing.T) {
		repo, first, second, _, _ := newRepo(t)
		a := start(repo)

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
		a := start(repo)

		selectRow(t, a, "crash on start")
		press(a, "enter", "a")
		require.Regexp(t, `Ann \w+ \(me\)(.|\n)*Aaron`, render(a))
		press(a, "enter", "q")
		require.Equal(t, []entity.Id{user.Id()}, committedBug(t, repo, first).Assignees)
	})

	t.Run("puts a bug on a board, or moves it there when on it already", func(t *testing.T) {
		repo, first, second, _, sprint := newRepo(t)
		a := start(repo)

		selectRow(t, a, "slow search")
		press(a, "enter", "b")
		require.Contains(t, render(a), "Add to the board")
		press(a, "enter")
		require.Contains(t, render(a), "Column of Sprint")
		typeText(a, "done")
		press(a, "enter")
		require.Contains(t, render(a), "Sprint · Done")
		require.Empty(t, committedCards(t, repo, sprint, "Done"))

		press(a, "q")
		require.Equal(t, []string{second.String()}, committedCards(t, repo, sprint, "Done"))

		selectRow(t, a, "crash on start")
		press(a, "enter", "b")
		require.Contains(t, render(a), "Sprint · in Todo")
		press(a, "enter")
		typeText(a, "done")
		press(a, "enter", "q")
		require.Empty(t, committedCards(t, repo, sprint, "Todo"))
		require.Equal(t, []string{second.String(), first.String()}, committedCards(t, repo, sprint, "Done"))
	})

	t.Run("creates a bug", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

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
		a := start(repo)

		press(a, "2", "enter")
		screen := render(a)
		require.Contains(t, screen, "Todo")
		require.Contains(t, screen, "Done")
		require.Contains(t, screen, "crash on start")

		press(a, "shift+right")
		require.Contains(t, render(a), "pending")
		require.Equal(t, []string{first.String()}, committedCards(t, repo, sprint, "Todo"))

		press(a, "q")
		require.Empty(t, committedCards(t, repo, sprint, "Todo"))
		require.Equal(t, []string{first.String()}, committedCards(t, repo, sprint, "Done"))
	})

	t.Run("moves a card down its column, never past an end", func(t *testing.T) {
		repo, first, second, _, sprint := newRepo(t)
		addCard(t, repo, sprint, second, "Todo")
		a := start(repo)

		press(a, "2", "enter")
		// the first card of the first column goes neither up nor left
		press(a, "shift+up", "shift+left")
		require.NotContains(t, render(a), "pending")

		press(a, "shift+down")
		require.Contains(t, render(a), "pending")
		// the cursor follows the card, now the last one, which goes no further
		press(a, "shift+down", "q")
		require.Equal(t, []string{second.String(), first.String()}, committedCards(t, repo, sprint, "Todo"))
	})

	t.Run("moves a card up its column, and back to the previous column", func(t *testing.T) {
		repo, first, second, closed, sprint := newRepo(t)
		addCard(t, repo, sprint, second, "Todo")
		addCard(t, repo, sprint, closed, "Done")
		a := start(repo)

		press(a, "2", "enter", "down", "shift+up")
		require.Contains(t, render(a), "pending")

		// the card of the last column goes no further right, and goes left at
		// its place in its column
		press(a, "right", "shift+right", "shift+left", "q")
		require.Equal(t, []string{closed.String(), second.String(), first.String()}, committedCards(t, repo, sprint, "Todo"))
		require.Empty(t, committedCards(t, repo, sprint, "Done"))
	})

	t.Run("removes a card once confirmed", func(t *testing.T) {
		repo, _, _, _, sprint := newRepo(t)
		a := start(repo)

		press(a, "2", "enter", "D")
		require.Contains(t, render(a), `Remove "crash on start" from the board?`)
		press(a, "n")
		require.Nil(t, a.overlay)
		require.Contains(t, render(a), "crash on start")
		require.NotContains(t, render(a), "pending")

		press(a, "D", "y")
		require.NotContains(t, render(a), "crash on start")
		press(a, "q")
		require.Empty(t, committedCards(t, repo, sprint, "Todo"))
	})

	t.Run("adds a bug to the column under the cursor", func(t *testing.T) {
		repo, first, second, _, sprint := newRepo(t)
		a := start(repo)

		press(a, "2", "enter", "a")
		screen := render(a)
		require.Contains(t, screen, "Add a bug to Todo")
		require.Contains(t, screen, "typo in the readme")
		typeText(a, "slow")
		press(a, "enter")
		require.Contains(t, render(a), "slow search")

		press(a, "q")
		require.Equal(t, []string{first.String(), second.String()}, committedCards(t, repo, sprint, "Todo"))
	})

	t.Run("adds a draft to a board, and edits it", func(t *testing.T) {
		repo, first, _, _, sprint := newRepo(t)
		a := start(repo)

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
		require.Equal(t, []string{first.String(), "write the guide"}, committedCards(t, repo, sprint, "Todo"))
	})

	t.Run("opens a bug from the sidebar of another", func(t *testing.T) {
		repo, first, second, _, _ := newRepo(t)
		b, err := repo.Bugs().Resolve(ctx, first)
		require.NoError(t, err)
		_, _, err = b.ChangeDependencies(ctx, []entity.Id{second}, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))

		a := start(repo)
		selectRow(t, a, "crash on start")
		// status, labels, assignees, then dependencies
		press(a, "enter", "right", "down", "down", "down", "enter")
		require.Contains(t, render(a), "Searching takes ages.")
		require.Len(t, a.sections[0].stack, 3)
	})

	t.Run("shows how to leave and get help, however narrow", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)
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
		a := start(repo)

		press(a, "tab")
		require.Equal(t, 1, a.current)
		press(a, "tab")
		require.Equal(t, 0, a.current)
		press(a, "shift+tab")
		require.Equal(t, 1, a.current)
	})

	t.Run("shows the sections in the header, under their keys", func(t *testing.T) {
		repo, _, _, _, _ := newRepo(t)
		a := start(repo)

		header, _, _ := strings.Cut(render(a), "\n")
		require.True(t, strings.HasPrefix(header, " 1 Bugs   2 Boards "), header)
		press(a, "2")
		require.Equal(t, 1, a.current)
	})
}
