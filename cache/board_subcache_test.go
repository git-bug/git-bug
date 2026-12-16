package cache

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/repository/repotest"
)

// boardLayout is what a board holds, without who did it: its title, its
// description, its columns and its items.
type boardLayout struct {
	Title       string
	Description string
	Columns     []board.Column
	Items       []boardItem
}

type boardItem struct {
	Id       entity.Id
	Title    string
	Entity   board.Reference
	Column   entity.Id
	Position string
}

func layoutOf(snap *board.Snapshot) boardLayout {
	layout := boardLayout{Title: snap.Title, Description: snap.Description, Columns: snap.Columns}
	for _, item := range snap.Items {
		layout.Items = append(layout.Items, boardItem{
			Id:       item.Id,
			Title:    item.Title,
			Entity:   item.Entity,
			Column:   item.Column,
			Position: item.Position,
		})
	}
	return layout
}

// unplaced returns the layout without the positions, its items ordered by id: what
// it holds, wherever it is.
func unplaced(layout boardLayout) boardLayout {
	layout.Columns = slices.Clone(layout.Columns)
	for i := range layout.Columns {
		layout.Columns[i].Position = ""
	}
	layout.Items = slices.Clone(layout.Items)
	for i := range layout.Items {
		layout.Items[i].Position = ""
	}
	slices.SortFunc(layout.Items, func(a, b boardItem) int {
		return strings.Compare(a.Id.String(), b.Id.String())
	})
	return layout
}

// layoutInGit returns the layout of a board as stored in the repository, read
// outside the cache.
func layoutInGit(t *testing.T, repo repository.Repo, id entity.Id) boardLayout {
	t.Helper()
	b, err := board.Read(t.Context(), repo, id)
	require.NoError(t, err)
	return layoutOf(b.Compile())
}

func TestBoardCache(t *testing.T) {
	t.Run("a new board is committed with its columns", func(t *testing.T) {
		repo := repotest.NewGoGitRepo(t, false)
		c, rene := newTestCacheWithUser(t, repo)
		obs := &observer{}
		require.NoError(t, c.registerObserver("repotest", board.Typename, obs))

		created, _, err := c.Boards().New(t.Context(), "Roadmap", "what comes next")
		require.NoError(t, err)
		_, todo, err := created.AddColumn(t.Context(), "To do", true, "", "")
		require.NoError(t, err)
		_, _, err = created.AddColumn(t.Context(), "Done", false, todo.Id(), "")
		require.NoError(t, err)

		// staged: only the view knows of it
		require.Len(t, created.Snapshot().Columns, 2)
		require.Empty(t, c.Boards().AllIds())

		require.NoError(t, created.Commit(t.Context()))
		require.Equal(t, []entity.Id{created.Id()}, c.Boards().AllIds())
		require.Equal(t, []observerEvent{{board.Typename, created.Id()}}, obs.created)
		requireDerivedBuiltFromRefs(t, repo, c)

		// in a single commit, the first one
		head, err := repo.ResolveRef(t.Context(), board.Namespace, created.Id().String())
		require.NoError(t, err)
		commit, err := repo.ReadCommit(t.Context(), head)
		require.NoError(t, err)
		require.Empty(t, commit.Parents)
		require.Equal(t, layoutOf(created.Snapshot()), layoutInGit(t, repo, created.Id()))

		excerpt, err := c.Boards().ResolveExcerpt(t.Context(), created.Id())
		require.NoError(t, err)
		require.Equal(t, "Roadmap", excerpt.Title)
		require.Equal(t, "what comes next", excerpt.Description)
		require.Equal(t, []entity.Id{rene.Id()}, excerpt.Actors)
	})

	t.Run("operations are committed as staged", func(t *testing.T) {
		repo := repotest.NewGoGitRepo(t, false)
		c, _ := newTestCacheWithUser(t, repo)

		bug1, _, err := c.Bugs().New(t.Context(), "first", "message")
		require.NoError(t, err)
		require.NoError(t, bug1.Commit(t.Context()))
		bug2, _, err := c.Bugs().New(t.Context(), "second", "message")
		require.NoError(t, err)
		require.NoError(t, bug2.Commit(t.Context()))

		created, _, err := c.Boards().New(t.Context(), "Roadmap", "")
		require.NoError(t, err)
		_, todo, err := created.AddColumn(t.Context(), "To do", true, "", "")
		require.NoError(t, err)
		done, doneOp, err := created.AddColumn(t.Context(), "Done", false, todo.Id(), "")
		require.NoError(t, err)
		require.NoError(t, created.Commit(t.Context()))

		b, err := c.Boards().Resolve(t.Context(), created.Id())
		require.NoError(t, err)

		_, err = b.SetTitle(t.Context(), "Plan")
		require.NoError(t, err)
		_, err = b.SetDescription(t.Context(), "what comes next")
		require.NoError(t, err)
		_, draft, err := b.AddItemDraft(t.Context(), "an idea", todo.Id(), "", "")
		require.NoError(t, err)
		_, held, err := b.AddItemEntity(t.Context(), board.Reference{Namespace: bug.Namespace, Id: bug1.Id()}, todo.Id(), draft.Id(), "")
		require.NoError(t, err)
		_, other, err := b.AddItemDraft(t.Context(), "another idea", "", "", "")
		require.NoError(t, err)

		_, err = b.MoveColumn(t.Context(), doneOp.Id(), "", todo.Id())
		require.NoError(t, err)
		_, err = b.MoveItems(t.Context(), []entity.Id{held.Id()}, doneOp.Id(), "", "")
		require.NoError(t, err)
		_, err = b.EditDraft(t.Context(), draft.Id(), "a better idea")
		require.NoError(t, err)
		_, err = b.ConvertDraft(t.Context(), draft.Id(), board.Reference{Namespace: bug.Namespace, Id: bug2.Id()})
		require.NoError(t, err)
		_, err = b.RemoveItem(t.Context(), other.Id())
		require.NoError(t, err)
		_, err = b.EditColumn(t.Context(), doneOp.Id(), new("Shipped"), nil)
		require.NoError(t, err)
		_, err = b.RemoveColumn(t.Context(), todo.Id())
		require.NoError(t, err)
		_, err = b.SetMetadata(t.Context(), created.Snapshot().Operations[0].Id(), map[string]string{"key": "value"})
		require.NoError(t, err)

		staged := layoutOf(b.Snapshot())
		require.Equal(t, unplaced(boardLayout{
			Title:       "Plan",
			Description: "what comes next",
			Columns: []board.Column{
				{Id: doneOp.Id(), CombinedId: done, Name: "Shipped"},
			},
			Items: []boardItem{
				{Id: held.Id(), Entity: board.Reference{Namespace: bug.Namespace, Id: bug1.Id()}, Column: doneOp.Id()},
				{Id: draft.Id(), Entity: board.Reference{Namespace: bug.Namespace, Id: bug2.Id()}},
			},
		}), unplaced(staged))
		// the other views see the committed state only
		require.Equal(t, "Roadmap", created.Snapshot().Title)

		require.NoError(t, b.Commit(t.Context()))
		require.Equal(t, staged, layoutOf(created.Snapshot()))
		require.Equal(t, staged, layoutInGit(t, repo, created.Id()))
		_, err = b.ResolveOperationWithMetadata("key", "value")
		require.NoError(t, err)
		excerpt, err := c.Boards().ResolveExcerpt(t.Context(), created.Id())
		require.NoError(t, err)
		require.Equal(t, "Plan", excerpt.Title)
		require.Equal(t, "what comes next", excerpt.Description)
		requireDerivedBuiltFromRefs(t, repo, c)

		// and read back from the disk
		require.NoError(t, c.Close())
		c = createTestRepoCacheNoEvents(t, repo)
		excerpt, err = c.Boards().ResolveExcerpt(t.Context(), created.Id())
		require.NoError(t, err)
		require.Equal(t, "Plan", excerpt.Title)
		b, err = c.Boards().ResolvePrefix(t.Context(), created.Id().String()[:10])
		require.NoError(t, err)
		require.Equal(t, staged, layoutOf(b.Snapshot()))
	})

	t.Run("the boards holding an entity", func(t *testing.T) {
		repo := repotest.NewGoGitRepo(t, false)
		c, _ := newTestCacheWithUser(t, repo)

		newRef := func(t *testing.T) board.Reference {
			t.Helper()
			b, _, err := c.Bugs().New(t.Context(), "title", "message")
			require.NoError(t, err)
			require.NoError(t, b.Commit(t.Context()))
			return board.Reference{Namespace: bug.Namespace, Id: b.Id()}
		}
		newBoard := func(t *testing.T) *BoardCache {
			t.Helper()
			b, _, err := c.Boards().New(t.Context(), "Roadmap", "")
			require.NoError(t, err)
			require.NoError(t, b.Commit(t.Context()))
			return b
		}

		shared, single, converted := newRef(t), newRef(t), newRef(t)
		// an entity that isn't in the repository, of a type this client doesn't know
		unknown := board.Reference{Namespace: "unknown", Id: entity.DeriveId([]byte(t.Name()))}
		first, second := newBoard(t), newBoard(t)

		_, _, err := first.AddItemEntity(t.Context(), shared, "", "", "")
		require.NoError(t, err)
		_, singleItem, err := first.AddItemEntity(t.Context(), single, "", "", "")
		require.NoError(t, err)
		_, draft, err := first.AddItemDraft(t.Context(), "an idea", "", "", "")
		require.NoError(t, err)
		require.NoError(t, first.Commit(t.Context()))
		_, _, err = second.AddItemEntity(t.Context(), shared, "", "", "")
		require.NoError(t, err)
		_, _, err = second.AddItemEntity(t.Context(), unknown, "", "", "")
		require.NoError(t, err)
		require.NoError(t, second.Commit(t.Context()))

		both := slices.Sorted(slices.Values([]entity.Id{first.Id(), second.Id()}))
		require.Equal(t, both, c.Boards().Holding(t.Context(), shared))
		require.Equal(t, []entity.Id{first.Id()}, c.Boards().Holding(t.Context(), single))
		require.Equal(t, []entity.Id{second.Id()}, c.Boards().Holding(t.Context(), unknown))
		require.Empty(t, c.Boards().Holding(t.Context(), converted))
		// the same id in another namespace is another entity
		require.Empty(t, c.Boards().Holding(t.Context(), board.Reference{Namespace: "other", Id: shared.Id}))

		_, err = first.RemoveItem(t.Context(), singleItem.Id())
		require.NoError(t, err)
		_, err = first.ConvertDraft(t.Context(), draft.Id(), converted)
		require.NoError(t, err)
		require.NoError(t, first.Commit(t.Context()))

		requireHolding := func(c *RepoCache) {
			t.Helper()
			require.Equal(t, both, c.Boards().Holding(t.Context(), shared))
			require.Empty(t, c.Boards().Holding(t.Context(), single))
			require.Equal(t, []entity.Id{first.Id()}, c.Boards().Holding(t.Context(), converted))
		}
		requireHolding(c)

		// the same for another process, from the index
		requireHolding(createTestRepoCacheNoEvents(t, repo))

		// a board removed no longer holds anything
		require.NoError(t, c.Boards().Remove(t.Context(), first.Id().String()))
		require.Equal(t, []entity.Id{second.Id()}, c.Boards().Holding(t.Context(), shared))
		require.Empty(t, c.Boards().Holding(t.Context(), converted))
		requireBacklinksOfExcerpts(t, c.boards.SubCache)
	})

	t.Run("boards are pushed, pulled and merged", func(t *testing.T) {
		repoA, repoB, _ := repotest.SetupGoGitReposAndRemote(t)
		cacheA, reneA := newTestCacheWithUser(t, repoA)
		cacheB := createTestRepoCacheNoEvents(t, repoB)

		boardA, _, err := cacheA.Boards().New(t.Context(), "Roadmap", "")
		require.NoError(t, err)
		_, _, err = boardA.AddColumn(t.Context(), "To do", true, "", "")
		require.NoError(t, err)
		require.NoError(t, boardA.Commit(t.Context()))

		_, err = cacheA.Push(t.Context(), "origin")
		require.NoError(t, err)
		require.NoError(t, cacheB.Pull(t.Context(), "origin"))
		require.Equal(t, []entity.Id{boardA.Id()}, cacheB.Boards().AllIds())
		requireDerivedBuiltFromRefs(t, repoB, cacheB)

		// a merge commit requires a user identity in B
		reneB, err := cacheB.Identities().Resolve(t.Context(), reneA.Id())
		require.NoError(t, err)
		require.NoError(t, cacheB.SetUserIdentity(t.Context(), reneB))

		// both add a draft, so B needs a merge commit
		_, _, err = boardA.AddItemDraft(t.Context(), "from A", "", "", "")
		require.NoError(t, err)
		require.NoError(t, boardA.Commit(t.Context()))
		_, err = cacheA.Push(t.Context(), "origin")
		require.NoError(t, err)

		boardB, err := cacheB.Boards().Resolve(t.Context(), boardA.Id())
		require.NoError(t, err)
		_, _, err = boardB.AddItemDraft(t.Context(), "from B", "", "", "")
		require.NoError(t, err)
		require.NoError(t, boardB.Commit(t.Context()))

		require.NoError(t, cacheB.Pull(t.Context(), "origin"))
		var titles []string
		for _, item := range boardB.Snapshot().Items {
			titles = append(titles, item.Title)
		}
		require.ElementsMatch(t, []string{"from A", "from B"}, titles)
		require.Equal(t, layoutOf(boardB.Snapshot()), layoutInGit(t, repoB, boardA.Id()))
		requireDerivedBuiltFromRefs(t, repoB, cacheB)
	})

	t.Run("boards are removed", func(t *testing.T) {
		repo := repotest.NewGoGitRepo(t, false)
		c, _ := newTestCacheWithUser(t, repo)
		obs := &observer{}
		require.NoError(t, c.registerObserver("repotest", board.Typename, obs))

		var ids []entity.Id
		for range 3 {
			created, _, err := c.Boards().New(t.Context(), "Roadmap", "")
			require.NoError(t, err)
			require.NoError(t, created.Commit(t.Context()))
			ids = append(ids, created.Id())
		}

		require.NoError(t, c.Boards().Remove(t.Context(), ids[0].String()))
		_, err := c.Boards().Resolve(t.Context(), ids[0])
		require.True(t, entity.IsErrNotFound(err))
		require.Len(t, c.Boards().AllIds(), 2)
		requireDerivedBuiltFromRefs(t, repo, c)

		require.NoError(t, c.RemoveAll(t.Context()))
		require.Empty(t, c.Boards().AllIds())
		require.Len(t, obs.removed, 3)
		requireDerivedBuiltFromRefs(t, repo, c)
	})
}
