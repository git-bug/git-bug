package cache

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository/repotest"
)

func TestUnitOfWork(t *testing.T) {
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
	requireTitle := func(t *testing.T, excerpt *BugExcerpt, err error, title string) {
		t.Helper()
		require.NoError(t, err)
		require.Equal(t, title, excerpt.Title)
	}

	t.Run("one view per entity", func(t *testing.T) {
		id := newBug(t).Id()
		ctx, _ := StartUnitOfWork(t.Context())

		first, err := c.Bugs().Resolve(ctx, id)
		require.NoError(t, err)
		second, err := c.Bugs().ResolvePrefix(ctx, id.Human())
		require.NoError(t, err)
		require.Same(t, first, second)

		outside, err := c.Bugs().Resolve(t.Context(), id)
		require.NoError(t, err)
		require.NotSame(t, first, outside)
	})

	t.Run("one view per entity, resolved concurrently", func(t *testing.T) {
		id := newBug(t).Id()
		ctx, _ := StartUnitOfWork(t.Context())

		views := make([]*BugCache, 16)
		var wg sync.WaitGroup
		for i := range views {
			wg.Go(func() {
				b, err := c.Bugs().Resolve(ctx, id)
				require.NoError(t, err)
				views[i] = b
			})
		}
		wg.Wait()
		for _, b := range views {
			require.Same(t, views[0], b)
		}
		require.Panics(t, func() { _ = views[0].Commit(ctx) })
	})

	t.Run("reads see what is staged", func(t *testing.T) {
		id := newBug(t).Id()
		ctx, _ := StartUnitOfWork(t.Context())
		b, err := c.Bugs().Resolve(ctx, id)
		require.NoError(t, err)
		_, err = b.SetTitle(ctx, "staged")
		require.NoError(t, err)

		excerpt, err := c.Bugs().ResolveExcerpt(ctx, id)
		requireTitle(t, excerpt, err, "staged")
		excerpt, err = c.Bugs().ResolveExcerpt(t.Context(), id)
		requireTitle(t, excerpt, err, "title")
	})

	t.Run("reads see the views, staged or not", func(t *testing.T) {
		id := newBug(t).Id()
		ctx, _ := StartUnitOfWork(t.Context())
		held, err := c.Bugs().Resolve(ctx, id)
		require.NoError(t, err)

		// with its loaded copy evicted, the view stops following the bug, which
		// changes outside of the unit of work
		c.bugs.SetCacheSize(0)
		t.Cleanup(func() { c.bugs.SetCacheSize(defaultMaxLoadedBugs) })
		outside, err := c.Bugs().Resolve(t.Context(), id)
		require.NoError(t, err)
		_, err = outside.SetTitle(t.Context(), "outside")
		require.NoError(t, err)
		require.NoError(t, outside.Commit(t.Context()))
		require.Equal(t, "title", held.Snapshot().Title)

		excerpt, err := c.Bugs().ResolveExcerpt(ctx, id)
		requireTitle(t, excerpt, err, "title")
		excerpt, err = c.Bugs().ResolveExcerptMatcher(ctx, func(excerpt *BugExcerpt) bool {
			return excerpt.Id() == id && excerpt.Title == "title"
		})
		requireTitle(t, excerpt, err, "title")
		excerpt, err = c.Bugs().ResolveExcerpt(t.Context(), id)
		requireTitle(t, excerpt, err, "outside")
	})

	t.Run("snapshots", func(t *testing.T) {
		id := newBug(t).Id()
		ctx, u := StartUnitOfWork(t.Context())

		// reading doesn't add the bug to the unit of work
		snap, err := c.Bugs().ResolveSnapshot(ctx, id)
		require.NoError(t, err)
		require.Equal(t, "title", snap.Title)
		require.Empty(t, u.viewsOf(c.bugs.SubCache))

		b, err := c.Bugs().Resolve(ctx, id)
		require.NoError(t, err)
		_, err = b.SetTitle(ctx, "staged")
		require.NoError(t, err)
		snap, err = c.Bugs().ResolveSnapshot(ctx, id)
		require.NoError(t, err)
		require.Equal(t, "staged", snap.Title)
		snap, err = c.Bugs().ResolveSnapshot(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, "title", snap.Title)
	})

	t.Run("new entities", func(t *testing.T) {
		ctx, _ := StartUnitOfWork(t.Context())
		created, _, err := c.Bugs().New(ctx, "created", "message")
		require.NoError(t, err)

		b, err := c.Bugs().Resolve(ctx, created.Id())
		require.NoError(t, err)
		require.Same(t, created, b)
		excerpt, err := c.Bugs().ResolveExcerptPrefix(ctx, created.Id().Human())
		requireTitle(t, excerpt, err, "created")
		snap, err := c.Bugs().ResolveSnapshot(ctx, created.Id())
		require.NoError(t, err)
		require.Equal(t, "created", snap.Title)

		_, err = c.Bugs().ResolveExcerpt(t.Context(), created.Id())
		require.True(t, entity.IsErrNotFound(err))
		// the repository only holds what is committed
		err = c.Bugs().Remove(ctx, created.Id().Human())
		require.True(t, entity.IsErrNotFound(err))
	})

	t.Run("boards", func(t *testing.T) {
		committed, _, err := c.Boards().New(t.Context(), "board", "")
		require.NoError(t, err)
		require.NoError(t, committed.Commit(t.Context()))
		ctx, _ := StartUnitOfWork(t.Context())
		b, err := c.Boards().Resolve(ctx, committed.Id())
		require.NoError(t, err)
		_, err = b.SetTitle(ctx, "staged")
		require.NoError(t, err)
		created, _, err := c.Boards().New(ctx, "created", "")
		require.NoError(t, err)

		excerpt, err := c.Boards().ResolveExcerpt(ctx, committed.Id())
		require.NoError(t, err)
		require.Equal(t, "staged", excerpt.Title)
		excerpt, err = c.Boards().ResolveExcerptPrefix(ctx, created.Id().Human())
		require.NoError(t, err)
		require.Equal(t, "created", excerpt.Title)

		snap, err := c.Boards().ResolveSnapshot(ctx, committed.Id())
		require.NoError(t, err)
		require.Equal(t, "staged", snap.Title)

		excerpt, err = c.Boards().ResolveExcerpt(t.Context(), committed.Id())
		require.NoError(t, err)
		require.Equal(t, "board", excerpt.Title)
		snap, err = c.Boards().ResolveSnapshot(t.Context(), committed.Id())
		require.NoError(t, err)
		require.Equal(t, "board", snap.Title)
		_, err = c.Boards().ResolveExcerptPrefix(t.Context(), created.Id().Human())
		require.True(t, entity.IsErrNotFound(err))
	})

	t.Run("comments", func(t *testing.T) {
		id := newBug(t).Id()
		ctx, _ := StartUnitOfWork(t.Context())
		b, err := c.Bugs().Resolve(ctx, id)
		require.NoError(t, err)
		commentId, _, err := b.AddComment(ctx, "staged")
		require.NoError(t, err)

		found, foundId, err := c.Bugs().ResolveComment(ctx, commentId.Human())
		require.NoError(t, err)
		require.Same(t, b, found)
		require.Equal(t, commentId, foundId)

		// a candidate not holding the comment is only read: no comment of other
		// has the id of another bug
		other := newBug(t).Id()
		_, _, err = c.Bugs().ResolveComment(ctx, string(entity.CombineIds(other, id)))
		require.ErrorContains(t, err, "comment doesn't exist")
		_, held := unitOfWorkOf(ctx).view(c.bugs.SubCache, other)
		require.False(t, held)

		_, _, err = c.Bugs().ResolveComment(t.Context(), commentId.Human())
		require.ErrorContains(t, err, "comment doesn't exist")
	})

	t.Run("ready and dependents", func(t *testing.T) {
		dependency := newBug(t)
		dependent := newBug(t, dependency.Id())
		ctx, _ := StartUnitOfWork(t.Context())

		b, err := c.Bugs().Resolve(ctx, dependency.Id())
		require.NoError(t, err)
		_, err = b.Close(ctx)
		require.NoError(t, err)
		created, _, err := c.Bugs().New(ctx, "created", "message")
		require.NoError(t, err)
		_, _, err = created.ChangeDependencies(ctx, []entity.Id{dependency.Id()}, nil)
		require.NoError(t, err)

		ready, err := c.Bugs().Ready(ctx, dependent.Id())
		require.NoError(t, err)
		require.True(t, ready)
		ready, err = c.Bugs().Ready(t.Context(), dependent.Id())
		require.NoError(t, err)
		require.False(t, ready)

		both := slices.Sorted(slices.Values([]entity.Id{dependent.Id(), created.Id()}))
		require.Equal(t, both, c.Bugs().Dependents(ctx, dependency.Id()))
		require.Equal(t, []entity.Id{dependent.Id()}, c.Bugs().Dependents(t.Context(), dependency.Id()))
	})

	t.Run("holding", func(t *testing.T) {
		ref := board.Reference{Namespace: bug.Namespace, Id: newBug(t).Id()}
		// newHolder returns a committed board holding ref, and the id of its item
		newHolder := func(t *testing.T) (*BoardCache, entity.Id) {
			t.Helper()
			b, _, err := c.Boards().New(t.Context(), "committed", "")
			require.NoError(t, err)
			_, item, err := b.AddItemEntity(t.Context(), ref, "", "", "")
			require.NoError(t, err)
			require.NoError(t, b.Commit(t.Context()))
			return b, item.Id()
		}
		kept, _ := newHolder(t)
		emptied, item := newHolder(t)
		ctx, _ := StartUnitOfWork(t.Context())

		created, _, err := c.Boards().New(ctx, "created", "")
		require.NoError(t, err)
		_, _, err = created.AddItemEntity(ctx, ref, "", "", "")
		require.NoError(t, err)
		// a committed holder that the unit of work changed is judged by its view
		view, err := c.Boards().Resolve(ctx, emptied.Id())
		require.NoError(t, err)
		_, err = view.RemoveItem(ctx, item)
		require.NoError(t, err)

		sorted := func(ids ...entity.Id) []entity.Id { return slices.Sorted(slices.Values(ids)) }
		require.Equal(t, sorted(kept.Id(), created.Id()), c.Boards().Holding(ctx, ref))
		require.Equal(t, sorted(kept.Id(), emptied.Id()), c.Boards().Holding(t.Context(), ref))
	})

	t.Run("committed together", func(t *testing.T) {
		id := newBug(t).Id()
		ctx, uow := StartUnitOfWork(t.Context())
		created, _, err := c.Bugs().New(ctx, "created", "message")
		require.NoError(t, err)
		b, err := c.Bugs().Resolve(ctx, id)
		require.NoError(t, err)
		_, err = b.SetTitle(ctx, "staged")
		require.NoError(t, err)

		require.Panics(t, func() { _ = b.Commit(ctx) })
		require.Panics(t, func() { _ = created.CommitAsNeeded(ctx) })

		require.NoError(t, uow.Commit(ctx))
		excerpt, err := c.Bugs().ResolveExcerpt(t.Context(), created.Id())
		requireTitle(t, excerpt, err, "created")
		excerpt, err = c.Bugs().ResolveExcerpt(t.Context(), id)
		requireTitle(t, excerpt, err, "staged")

		// the views stay, to stage more on
		again, err := c.Bugs().Resolve(ctx, id)
		require.NoError(t, err)
		require.Same(t, b, again)
		_, err = again.SetTitle(ctx, "again")
		require.NoError(t, err)
		require.NoError(t, uow.Commit(ctx))
		excerpt, err = c.Bugs().ResolveExcerpt(t.Context(), id)
		requireTitle(t, excerpt, err, "again")
	})

	t.Run("bugs before boards, up to the first failure", func(t *testing.T) {
		committed, _, err := c.Boards().New(t.Context(), "board", "")
		require.NoError(t, err)
		require.NoError(t, committed.Commit(t.Context()))
		ctx, uow := StartUnitOfWork(t.Context())

		// the board joins first
		board, err := c.Boards().Resolve(ctx, committed.Id())
		require.NoError(t, err)
		_, err = board.SetTitle(ctx, "staged")
		require.NoError(t, err)
		b, err := c.Bugs().Resolve(ctx, newBug(t).Id())
		require.NoError(t, err)
		// an empty title is invalid: the commit of the bug fails
		b.Append(bug.NewSetTitleOp(rene, time.Now().Unix(), ""))

		require.ErrorContains(t, uow.Commit(ctx), "can't commit bug")
		require.True(t, board.NeedCommit())
		excerpt, err := c.Boards().ResolveExcerpt(t.Context(), committed.Id())
		require.NoError(t, err)
		require.Equal(t, "board", excerpt.Title)
	})

	t.Run("identities stay out", func(t *testing.T) {
		ctx, _ := StartUnitOfWork(t.Context())
		first, err := c.Identities().Resolve(ctx, rene.Id())
		require.NoError(t, err)
		second, err := c.Identities().Resolve(ctx, rene.Id())
		require.NoError(t, err)
		require.NotSame(t, first, second)
	})

	t.Run("not within another one", func(t *testing.T) {
		ctx, _ := StartUnitOfWork(t.Context())
		require.Panics(t, func() { StartUnitOfWork(ctx) })
	})
}
