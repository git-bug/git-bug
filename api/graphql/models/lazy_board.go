package models

import (
	"context"
	"sync"
	"time"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
)

// BoardWrapper is an interface used by the GraphQL resolvers to handle a board.
// Depending on the situation, a Board can already be fully loaded in memory or not.
// This interface is used to wrap either a lazyBoard or a loadedBoard depending on the situation.
type BoardWrapper interface {
	Id() entity.Id
	LastEdit() time.Time
	Title() string
	Description() string
	Actors(ctx context.Context) ([]IdentityWrapper, error)
	CreatedAt() time.Time

	// Repo is the repository the board comes from, see the package documentation.
	Repo() *cache.RepoCache
	// Snapshot returns the board, with its columns and its items.
	Snapshot(ctx context.Context) (*board.Snapshot, error)

	// IsEntity is a sign post-method for gqlgen, to mark compliance to an interface.
	IsEntity()
}

var _ BoardWrapper = &lazyBoard{}

// lazyBoard is a lazy-loading wrapper that fetches data from the cache (BoardExcerpt) in priority,
// and load the complete board and snapshot only when necessary.
type lazyBoard struct {
	cache   *cache.RepoCache
	excerpt *cache.BoardExcerpt

	mu   sync.Mutex
	snap *board.Snapshot
}

func NewLazyBoard(cache *cache.RepoCache, excerpt *cache.BoardExcerpt) *lazyBoard {
	return &lazyBoard{
		cache:   cache,
		excerpt: excerpt,
	}
}

func (lb *lazyBoard) identity(ctx context.Context, id entity.Id) (IdentityWrapper, error) {
	i, err := lb.cache.Identities().ResolveExcerpt(ctx, id)
	if err != nil {
		return nil, err
	}
	return &lazyIdentity{cache: lb.cache, excerpt: i}, nil
}

func (lb *lazyBoard) Id() entity.Id {
	return lb.excerpt.Id()
}

func (lb *lazyBoard) LastEdit() time.Time {
	return lb.excerpt.EditTime()
}

func (lb *lazyBoard) Title() string {
	return lb.excerpt.Title
}

func (lb *lazyBoard) Description() string {
	return lb.excerpt.Description
}

func (lb *lazyBoard) Actors(ctx context.Context) ([]IdentityWrapper, error) {
	result := make([]IdentityWrapper, len(lb.excerpt.Actors))
	for i, actorId := range lb.excerpt.Actors {
		actor, err := lb.identity(ctx, actorId)
		if err != nil {
			return nil, err
		}
		result[i] = actor
	}
	return result, nil
}

func (lb *lazyBoard) CreatedAt() time.Time {
	return lb.excerpt.CreateTime()
}

func (lb *lazyBoard) Repo() *cache.RepoCache {
	return lb.cache
}

func (lb *lazyBoard) Snapshot(ctx context.Context) (*board.Snapshot, error) {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	if lb.snap != nil {
		return lb.snap, nil
	}

	snap, err := lb.cache.Boards().ResolveSnapshot(ctx, lb.excerpt.Id())
	if err != nil {
		return nil, err
	}

	lb.snap = snap
	return lb.snap, nil
}

// IsEntity is a sign post-method for gqlgen, to mark compliance to an interface.
func (lb *lazyBoard) IsEntity() {}

var _ BoardWrapper = &loadedBoard{}

type loadedBoard struct {
	repo *cache.RepoCache
	snap *board.Snapshot
}

// NewLoadedBoard wraps the snapshot of a board of repo.
func NewLoadedBoard(repo *cache.RepoCache, snap *board.Snapshot) *loadedBoard {
	return &loadedBoard{repo: repo, snap: snap}
}

func (l *loadedBoard) Id() entity.Id {
	return l.snap.Id()
}

func (l *loadedBoard) LastEdit() time.Time {
	return l.snap.EditTime()
}

func (l *loadedBoard) Title() string {
	return l.snap.Title
}

func (l *loadedBoard) Description() string {
	return l.snap.Description
}

func (l *loadedBoard) Actors(context.Context) ([]IdentityWrapper, error) {
	res := make([]IdentityWrapper, len(l.snap.Actors))
	for i, actor := range l.snap.Actors {
		res[i] = NewLoadedIdentity(actor)
	}
	return res, nil
}

func (l *loadedBoard) CreatedAt() time.Time {
	return l.snap.CreateTime
}

func (l *loadedBoard) Repo() *cache.RepoCache {
	return l.repo
}

func (l *loadedBoard) Snapshot(context.Context) (*board.Snapshot, error) {
	return l.snap, nil
}

// IsEntity is a sign post-method for gqlgen, to mark compliance to an interface.
func (l *loadedBoard) IsEntity() {}

// BoardColumn is a column of a board, with the board for its items.
type BoardColumn struct {
	board.Column
	Repo  *cache.RepoCache
	Board *board.Snapshot
}

// NewBoardColumn returns the column of the board with this id, nil if there is
// none, as for an item without a column.
func NewBoardColumn(repo *cache.RepoCache, snap *board.Snapshot, id entity.Id) *BoardColumn {
	for _, column := range snap.Columns {
		if column.Id == id {
			return &BoardColumn{Column: column, Repo: repo, Board: snap}
		}
	}
	return nil
}

// BoardItem is an item of a board: a BoardDraftItem, a BoardBugItem or a
// BoardUnknownItem.
type BoardItem interface {
	IsBoardItem()
}

// NewBoardItem returns the item, as the GraphQL type of its content: a
// BoardDraftItem, a BoardBugItem, or a BoardUnknownItem for an entity of another
// namespace.
func NewBoardItem(repo *cache.RepoCache, snap *board.Snapshot, item board.Item) BoardItem {
	base := boardItem{repo: repo, board: snap, item: item}
	switch {
	case item.IsDraft():
		return BoardDraftItem{base}
	case item.Entity.Namespace == bug.Namespace:
		return BoardBugItem{base}
	default:
		return BoardUnknownItem{base}
	}
}

// boardItem holds an item of a board, with what its fields are resolved from.
type boardItem struct {
	repo  *cache.RepoCache
	board *board.Snapshot
	item  board.Item
}

func (i boardItem) Id() entity.CombinedId {
	return i.item.CombinedId
}

func (i boardItem) Column() *BoardColumn {
	return NewBoardColumn(i.repo, i.board, i.item.Column)
}

func (i boardItem) Author() IdentityWrapper {
	return NewLoadedIdentity(i.item.Author)
}

func (i boardItem) AddedAt() time.Time {
	return i.item.UnixTime.Time()
}

// IsBoardItem is a sign-post method for gqlgen, to mark compliance to an interface.
func (boardItem) IsBoardItem() {}

// IsAuthored is a sign-post method for gqlgen, to mark compliance to an interface.
func (boardItem) IsAuthored() {}

// BoardDraftItem is an item holding a draft.
type BoardDraftItem struct {
	boardItem
}

func (i BoardDraftItem) Title() string {
	return i.item.Title
}

// BoardBugItem is an item referring to a bug.
type BoardBugItem struct {
	boardItem
}

func (i BoardBugItem) BugId() entity.Id {
	return i.item.Entity.Id
}

// Repo is the repository of the board, the one the bug is resolved in.
func (i BoardBugItem) Repo() *cache.RepoCache {
	return i.repo
}

// BoardUnknownItem is an item referring to an entity of a namespace this server
// doesn't know.
type BoardUnknownItem struct {
	boardItem
}

func (i BoardUnknownItem) Namespace() string {
	return i.item.Entity.Namespace
}

func (i BoardUnknownItem) EntityId() entity.Id {
	return i.item.Entity.Id
}

// Title is always nil: the entity is of a type this server doesn't know.
func (BoardUnknownItem) Title() *string {
	return nil
}
