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
		makeView, newBoardExcerpt, makeIndexData, nil, actions,
		board.Typename, board.Namespace,
		formatVersion, defaultMaxLoadedBugs,
	)

	return &RepoCacheBoard{SubCache: sc}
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

	return c.NewRaw(author, time.Now().Unix(), title, description, nil)
}

// NewRaw creates a new board, with metadata for the Create operation, see New.
// Until committed, the board is only known to the returned view.
func (c *RepoCacheBoard) NewRaw(author identity.Interface, unixTime int64, title string, description string, metadata map[string]string) (*BoardCache, *board.CreateOperation, error) {
	op := board.NewCreateOp(author, unixTime, title, description)
	for key, val := range metadata {
		op.SetMetadata(key, val)
	}
	if err := op.Validate(); err != nil {
		return nil, nil, err
	}

	cached := c.newView(newSharedBoard(board.NewBoard()))
	cached.Append(op)
	return cached, op, nil
}
