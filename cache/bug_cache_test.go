package cache

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository/repotest"
)

func TestBugAssigneesAndDependencies(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)
	c, rene := newTestCacheWithUser(t, repo)

	// newBug returns a committed bug, with the given dependencies
	newBug := func(t *testing.T, dependencies ...entity.Id) *BugCache {
		t.Helper()
		b, _, err := c.Bugs().New(t.Context(), "title", "message")
		require.NoError(t, err)
		_, _, err = b.ChangeDependencies(t.Context(), dependencies, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		return b
	}
	assign := func(t *testing.T, b *BugCache) {
		t.Helper()
		_, _, err := b.ChangeAssignees(t.Context(), []entity.Id{rene.Id()}, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
	}
	// absent returns the id of a bug that isn't in the repository, only used by t
	absent := func(t *testing.T) entity.Id {
		return entity.DeriveId([]byte(t.Name()))
	}

	t.Run("added", func(t *testing.T) {
		dependency := newBug(t)
		b := newBug(t, dependency.Id())
		assign(t, b)

		requireExcerpt := func(c *RepoCache) {
			t.Helper()
			excerpt, err := c.Bugs().ResolveExcerpt(t.Context(), b.Id())
			require.NoError(t, err)
			require.Equal(t, []entity.Id{rene.Id()}, excerpt.Assignees)
			require.Equal(t, []entity.Id{dependency.Id()}, excerpt.Dependencies)
		}
		requireExcerpt(c)

		// the same for another process, from the index
		requireExcerpt(createTestRepoCacheNoEvents(t, repo))
	})

	t.Run("removed", func(t *testing.T) {
		dependency := newBug(t)
		b := newBug(t, dependency.Id())
		assign(t, b)

		_, _, err := b.ChangeAssignees(t.Context(), nil, []entity.Id{rene.Id()})
		require.NoError(t, err)
		_, _, err = b.ChangeDependencies(t.Context(), nil, []entity.Id{dependency.Id()})
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))

		excerpt, err := c.Bugs().ResolveExcerpt(t.Context(), b.Id())
		require.NoError(t, err)
		require.Empty(t, excerpt.Assignees)
		require.Empty(t, excerpt.Dependencies)
		require.Empty(t, c.Bugs().Dependents(t.Context(), dependency.Id()))
	})

	t.Run("dependents", func(t *testing.T) {
		absent := absent(t)
		dependency := newBug(t)
		first, second := newBug(t, dependency.Id()), newBug(t, dependency.Id(), absent)

		require.Equal(t, slices.Sorted(slices.Values([]entity.Id{first.Id(), second.Id()})), c.Bugs().Dependents(t.Context(), dependency.Id()))
		require.Equal(t, []entity.Id{second.Id()}, c.Bugs().Dependents(t.Context(), absent))
		require.Empty(t, c.Bugs().Dependents(t.Context(), first.Id()))
	})

	t.Run("ready", func(t *testing.T) {
		requireReady := func(want bool, id entity.Id) {
			t.Helper()
			ready, err := c.Bugs().Ready(t.Context(), id)
			require.NoError(t, err)
			require.Equal(t, want, ready)
		}

		dependency := newBug(t)
		b := newBug(t, dependency.Id())
		// without dependencies
		requireReady(true, dependency.Id())
		// waiting for an open dependency
		requireReady(false, b.Id())

		_, err := dependency.Close(t.Context())
		require.NoError(t, err)
		require.NoError(t, dependency.Commit(t.Context()))
		requireReady(true, b.Id())
		// closed itself
		requireReady(false, dependency.Id())

		// waiting for a bug that isn't in the repository
		requireReady(false, newBug(t, absent(t)).Id())

		_, err = c.Bugs().Ready(t.Context(), absent(t))
		require.True(t, entity.IsErrNotFound(err))
	})
}
