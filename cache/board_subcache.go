package cache

import (
	"context"
	"time"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

// sharedBoard is the single loaded copy of a board, see sharedEntity.
type sharedBoard = sharedEntity[*board.Snapshot, board.Operation]

func newSharedBoard(b *board.Board) *sharedBoard {
	return &sharedBoard{Tracked: b}
}

type RepoCacheBoard struct {
	*SubCache[*sharedBoard, *BoardExcerpt, *BoardCache]
}

// NewRepoCacheBoard returns the subcache of the boards. A board is read from its
// own operations: the entities its items refer to are resolved by whoever
// displays them.
func NewRepoCacheBoard(repo repository.Repo,
	resolvers func() entity.Resolvers,
	getUserIdentity getUserIdentityFunc) *RepoCacheBoard {

	makeView := func(shared *sharedBoard, onCommit func()) *BoardCache {
		return newBoardCache(shared, repo, resolvers, getUserIdentity, onCommit)
	}

	makeExcerpt := func(b *sharedBoard) *BoardExcerpt {
		return newBoardExcerpt(b.Compile(), b.CreateLamportTime(), b.EditLamportTime())
	}
	// the view compiles what it staged on top of the committed state
	makeViewExcerpt := func(b *BoardCache) *BoardExcerpt {
		return newBoardExcerpt(b.Compile(), b.CreateLamportTime(), b.EditLamportTime())
	}

	// the text of the board: its title, its description and its drafts
	makeIndexData := func(b *sharedBoard) []string {
		snap := b.Compile()
		res := []string{snap.Title, snap.Description}
		for _, item := range snap.Items {
			if item.IsDraft() {
				res = append(res, item.Title)
			}
		}
		return res
	}

	actions := Actions[*sharedBoard]{
		ListHeads:   board.ListHeads,
		Head:        board.Head,
		IdsFromKeys: board.IdsFromKeys,
		ReadWithResolver: func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, id entity.Id) (*sharedBoard, error) {
			b, err := board.ReadWithResolver(ctx, repo, resolvers, id)
			if err != nil {
				return nil, err
			}
			return newSharedBoard(b), nil
		},
		Refresh: func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, shared *sharedBoard) (*sharedBoard, error) {
			return shared, shared.Repair(ctx, repo, resolvers)
		},
		Remove:       board.Remove,
		RemoveAll:    board.RemoveAll,
		MergeAll:     board.MergeAll,
		EnsureClocks: board.EnsureClocks,
	}

	sc := NewSubCache[*sharedBoard, *BoardExcerpt, *BoardCache](
		repo, resolvers, getUserIdentity,
		makeView, makeExcerpt, makeViewExcerpt, makeIndexData, nil, actions,
		board.Typename, board.Namespace,
		formatVersion, defaultMaxLoadedBugs,
	)

	return &RepoCacheBoard{SubCache: sc}
}

// ResolveSnapshot returns the state of the board matching the exact given id, to
// read it. Within a unit of work holding a view of the board, it is the state of
// that view, see UnitOfWork; reading doesn't add the board to the unit of work,
// only Resolve does, to change it. The snapshot is shared and must not be
// modified.
func (c *RepoCacheBoard) ResolveSnapshot(ctx context.Context, id entity.Id) (*board.Snapshot, error) {
	if view, ok := c.unitOfWork(ctx).view(c.SubCache, id); ok {
		return view.Snapshot(), nil
	}
	shared, err := c.loaded(ctx, id)
	if err != nil {
		return nil, err
	}
	return shared.Compile(), nil
}

// Holding returns the ids of the boards that hold the given entity, sorted. The
// entity doesn't have to be in the repository. Within a unit of work, it sees the
// views of the unit of work, see UnitOfWork.
func (c *RepoCacheBoard) Holding(ctx context.Context, ref board.Reference) []entity.Id {
	return c.linkSources(ctx, itemLink(ref))
}

// New creates a new board, with no column.
// The creation is staged, like any operation: the columns can be added on the
// returned view, for Commit to write them along with the new board in the
// repository.
func (c *RepoCacheBoard) New(ctx context.Context, title string, description string) (*BoardCache, *board.CreateOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, nil, err
	}

	return c.NewRaw(ctx, author, time.Now().Unix(), title, description, nil)
}

// NewRaw creates a new board, with metadata for the Create operation, see New.
// Until committed, the board is only known to the returned view, or within a unit
// of work, to the unit of work, which it joins, see UnitOfWork.
func (c *RepoCacheBoard) NewRaw(ctx context.Context, author identity.Interface, unixTime int64, title string, description string, metadata map[string]string) (*BoardCache, *board.CreateOperation, error) {
	op := board.NewCreateOp(author, unixTime, title, description)
	for key, val := range metadata {
		op.SetMetadata(key, val)
	}
	if err := op.Validate(); err != nil {
		return nil, nil, err
	}

	cached := c.newView(newSharedBoard(board.NewBoard()))
	cached.Append(op)
	return c.unitOfWork(ctx).join(c.SubCache, cached), op, nil
}
