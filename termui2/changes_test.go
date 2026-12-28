package termui2

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/repository/repotest"
)

func TestChanges(t *testing.T) {
	ctx := t.Context()

	newRepo := func(t *testing.T) *cache.RepoCache {
		repo, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = repo.Close() })
		user, err := repo.Identities().New(ctx, "Ann", "ann@example.com")
		require.NoError(t, err)
		require.NoError(t, repo.SetUserIdentity(ctx, user))
		return repo
	}
	newBug := func(t *testing.T, repo *cache.RepoCache, title string) {
		b, _, err := repo.Bugs().New(ctx, title, "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))
	}

	t.Run("tells of the changes, those waiting merged into one", func(t *testing.T) {
		repo := newRepo(t)
		c := followChanges(repo)
		t.Cleanup(c.close)

		newBug(t, repo, "first")
		newBug(t, repo, "second")
		require.Equal(t, changedMsg{}, c.wait()())
		require.Empty(t, c.signal, "one signal for both")
	})

	t.Run("ends the waiting once closed", func(t *testing.T) {
		repo := newRepo(t)
		c := followChanges(repo)
		c.close()

		newBug(t, repo, "after")
		require.Empty(t, c.signal, "no longer told")
		require.Nil(t, c.wait()())
	})
}
