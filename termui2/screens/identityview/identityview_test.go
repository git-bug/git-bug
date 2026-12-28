package identityview

import (
	"context"
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository/repotest"
	"github.com/git-bug/git-bug/termui2/style"
	"github.com/git-bug/git-bug/termui2/ui"
)

func TestIdentity(t *testing.T) {
	ctx := t.Context()

	// newRepo returns a repository where Ann opened a bug assigned to Bob and a
	// closed one, and commented on the bug Bob opened.
	newRepo := func(t *testing.T) (repo *cache.RepoCache, ann, bob entity.Id) {
		repo, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = repo.Close() })
		as := func(name string) entity.Id {
			user, err := repo.Identities().New(ctx, name, "")
			require.NoError(t, err)
			require.NoError(t, repo.SetUserIdentity(ctx, user))
			return user.Id()
		}
		newBug := func(title string, labels ...string) *cache.BugCache {
			b, _, err := repo.Bugs().New(ctx, title, "")
			require.NoError(t, err)
			_, _, err = b.ChangeLabels(ctx, labels, nil)
			require.NoError(t, err)
			return b
		}

		bob = as("Bob")
		slow := newBug("slow search", "docs")
		require.NoError(t, slow.Commit(ctx))

		ann = as("Ann")
		crash := newBug("crash on start", "core", "ui")
		_, _, err = crash.ChangeAssignees(ctx, []entity.Id{bob}, nil)
		require.NoError(t, err)
		require.NoError(t, crash.Commit(ctx))
		typo := newBug("typo in the readme", "core")
		_, err = typo.Close(ctx)
		require.NoError(t, err)
		require.NoError(t, typo.Commit(ctx))
		_, _, err = slow.AddComment(ctx, "it takes ages")
		require.NoError(t, err)
		require.NoError(t, slow.Commit(ctx))

		return repo, ann, bob
	}

	// open returns the screen of the identity, loaded, 120x30.
	open := func(repo *cache.RepoCache, id entity.Id) (*Model, context.Context) {
		m := New(&ui.Env{Repo: repo, Theme: style.New(true)}, id)
		uowCtx, _ := cache.StartUnitOfWork(ctx)
		var run func(cmd tea.Cmd)
		run = func(cmd tea.Cmd) {
			if cmd == nil {
				return
			}
			switch msg := cmd().(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					run(c)
				}
			case nil:
			default:
				run(m.Update(uowCtx, msg))
			}
		}
		run(m.Init(uowCtx))
		run(ui.Cmd(tea.WindowSizeMsg{Width: 120, Height: 30}))
		return m, uowCtx
	}
	// press presses a key, and loads what it changes.
	press := func(m *Model, ctx context.Context, k rune) {
		cmd := m.Update(ctx, tea.KeyPressMsg{Code: k})
		if cmd != nil {
			m.Update(ctx, cmd())
		}
	}
	render := func(m *Model) string {
		return ansi.Strip(m.View(120, 30))
	}

	t.Run("counts the open bugs of the identity, and shows the labels most common among its bugs", func(t *testing.T) {
		repo, ann, _ := newRepo(t)
		m, _ := open(repo, ann)

		screen := render(m)
		require.Contains(t, screen, "MOSTLY ON  ◼ core  ◼ docs  ◼ ui")
		require.Contains(t, screen, "←→  Assigned 0   Created 1   Participated 2 ")
	})

	t.Run("takes the labels of the bugs updated last only", func(t *testing.T) {
		repo, ann, _ := newRepo(t)
		for i := range recentBugs {
			b, _, err := repo.Bugs().New(ctx, fmt.Sprintf("bug %d", i), "")
			require.NoError(t, err)
			_, _, err = b.ChangeLabels(ctx, []string{"recent"}, nil)
			require.NoError(t, err)
			require.NoError(t, b.Commit(ctx))
		}
		m, _ := open(repo, ann)
		require.Equal(t, []common.Label{"recent"}, m.data.labels)
	})

	t.Run("turns the pages of the list with PgUp and PgDn", func(t *testing.T) {
		repo, ann, _ := newRepo(t)
		for i := range 40 {
			b, _, err := repo.Bugs().New(ctx, fmt.Sprintf("bug %02d", i), "")
			require.NoError(t, err)
			require.NoError(t, b.Commit(ctx))
		}
		m, ctx := open(repo, ann)
		press(m, ctx, tea.KeyRight)
		first := render(m)
		press(m, ctx, tea.KeyPgDown)
		require.NotEqual(t, first, render(m))
		require.Equal(t, createdTab, m.tab)
		press(m, ctx, tea.KeyPgUp)
		require.Equal(t, first, render(m))
	})

	t.Run("lists the open bugs of each tab", func(t *testing.T) {
		repo, ann, bob := newRepo(t)

		m, ctx := open(repo, bob)
		require.Contains(t, render(m), "crash on start", "the bug assigned to Bob")
		require.NotContains(t, render(m), "slow search")

		m, ctx = open(repo, ann)
		require.Contains(t, render(m), "No bug matches")
		press(m, ctx, tea.KeyRight)
		screen := render(m)
		require.Contains(t, screen, "crash on start")
		require.NotContains(t, screen, "typo in the readme", "the bug is closed")
		require.NotContains(t, screen, "slow search", "Bob created it")

		press(m, ctx, tea.KeyRight)
		screen = render(m)
		require.Contains(t, screen, "crash on start")
		require.Contains(t, screen, "slow search", "Ann commented it")

		press(m, ctx, tea.KeyRight)
		require.Contains(t, render(m), "No bug matches", "back to the first tab")
		press(m, ctx, tea.KeyLeft)
		require.Contains(t, render(m), "slow search", "the last tab is before the first one")
	})

	t.Run("tells when the identity can't be read", func(t *testing.T) {
		repo, _, _ := newRepo(t)
		m, _ := open(repo, entity.DeriveId([]byte("nobody")))
		require.Contains(t, render(m), "identity doesn't exist")
	})
}
