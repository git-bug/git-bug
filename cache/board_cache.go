package cache

import (
	"context"
	"time"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository"
)

var _ board.Mutable = &BoardCache{}

// BoardCache is a wrapper around a Board. It provides multiple functions:
//
// 1. Provide a higher level API to use than the raw API from Board.
// 2. Maintain an up-to-date Snapshot available.
// 3. Deal with concurrency.
//
// It is a view of the board loaded in the cache, see CachedEntityBase: what it
// stages is its own until committed.
//
// Columns and items are designated by their id within the board, see
// board.Column and board.Item, and go between two neighbours, after and before, see
// the documentation of the board package.
type BoardCache struct {
	CachedEntityBase[*board.Snapshot, board.Operation]
}

func newBoardCache(shared *sharedBoard, repo repository.Repo, resolvers func() entity.Resolvers, getUserIdentity getUserIdentityFunc, onCommit func()) *BoardCache {
	return &BoardCache{
		CachedEntityBase: CachedEntityBase[*board.Snapshot, board.Operation]{
			repo:            repo,
			resolvers:       resolvers,
			onCommit:        onCommit,
			getUserIdentity: getUserIdentity,
			shared:          shared,
		},
	}
}

func (c *BoardCache) SetTitle(ctx context.Context, title string) (*board.SetTitleOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.SetTitleRaw(author, time.Now().Unix(), title, nil)
}

func (c *BoardCache) SetTitleRaw(author identity.Interface, unixTime int64, title string, metadata map[string]string) (*board.SetTitleOperation, error) {
	return board.SetTitle(c, author, unixTime, title, metadata)
}

func (c *BoardCache) SetDescription(ctx context.Context, description string) (*board.SetDescriptionOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.SetDescriptionRaw(author, time.Now().Unix(), description, nil)
}

func (c *BoardCache) SetDescriptionRaw(author identity.Interface, unixTime int64, description string, metadata map[string]string) (*board.SetDescriptionOperation, error) {
	return board.SetDescription(c, author, unixTime, description, metadata)
}

// AddColumn adds a column between the columns after and before.
func (c *BoardCache) AddColumn(ctx context.Context, name string, priorityOrdered bool, after, before entity.Id) (entity.CombinedId, *board.AddColumnOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return entity.UnsetCombinedId, nil, err
	}

	return c.AddColumnRaw(author, time.Now().Unix(), name, priorityOrdered, after, before, nil)
}

func (c *BoardCache) AddColumnRaw(author identity.Interface, unixTime int64, name string, priorityOrdered bool, after, before entity.Id, metadata map[string]string) (entity.CombinedId, *board.AddColumnOperation, error) {
	return board.AddColumn(c, author, unixTime, name, priorityOrdered, after, before, metadata)
}

// EditColumn changes the name of a column, or whether it is priority-ordered, nil
// to keep it. See MoveColumn to move it.
func (c *BoardCache) EditColumn(ctx context.Context, column entity.Id, name *string, priorityOrdered *bool) (*board.EditColumnOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.EditColumnRaw(author, time.Now().Unix(), column, name, priorityOrdered, nil)
}

func (c *BoardCache) EditColumnRaw(author identity.Interface, unixTime int64, column entity.Id, name *string, priorityOrdered *bool, metadata map[string]string) (*board.EditColumnOperation, error) {
	return board.EditColumn(c, author, unixTime, column, name, priorityOrdered, metadata)
}

// MoveColumn moves a column between the columns after and before.
func (c *BoardCache) MoveColumn(ctx context.Context, column, after, before entity.Id) (*board.EditColumnOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.MoveColumnRaw(author, time.Now().Unix(), column, after, before, nil)
}

func (c *BoardCache) MoveColumnRaw(author identity.Interface, unixTime int64, column, after, before entity.Id, metadata map[string]string) (*board.EditColumnOperation, error) {
	return board.MoveColumn(c, author, unixTime, column, after, before, metadata)
}

// RemoveColumn removes a column. Its items stay on the board, without a column.
func (c *BoardCache) RemoveColumn(ctx context.Context, column entity.Id) (*board.RemoveColumnOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.RemoveColumnRaw(author, time.Now().Unix(), column, nil)
}

func (c *BoardCache) RemoveColumnRaw(author identity.Interface, unixTime int64, column entity.Id, metadata map[string]string) (*board.RemoveColumnOperation, error) {
	return board.RemoveColumn(c, author, unixTime, column, metadata)
}

// AddItemDraft adds a draft in the column, empty for none, between its items
// after and before.
func (c *BoardCache) AddItemDraft(ctx context.Context, title string, column, after, before entity.Id) (entity.CombinedId, *board.AddItemDraftOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return entity.UnsetCombinedId, nil, err
	}

	return c.AddItemDraftRaw(author, time.Now().Unix(), title, column, after, before, nil)
}

func (c *BoardCache) AddItemDraftRaw(author identity.Interface, unixTime int64, title string, column, after, before entity.Id, metadata map[string]string) (entity.CombinedId, *board.AddItemDraftOperation, error) {
	return board.AddItemDraft(c, author, unixTime, title, column, after, before, metadata)
}

// AddItemEntity adds an item referring to an entity in the column, empty for none,
// between its items after and before.
func (c *BoardCache) AddItemEntity(ctx context.Context, ref board.Reference, column, after, before entity.Id) (entity.CombinedId, *board.AddItemEntityOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return entity.UnsetCombinedId, nil, err
	}

	return c.AddItemEntityRaw(author, time.Now().Unix(), ref, column, after, before, nil)
}

func (c *BoardCache) AddItemEntityRaw(author identity.Interface, unixTime int64, ref board.Reference, column, after, before entity.Id, metadata map[string]string) (entity.CombinedId, *board.AddItemEntityOperation, error) {
	return board.AddItemEntity(c, author, unixTime, ref, column, after, before, metadata)
}

// MoveItems moves items, in this order, to the column, empty for none, between its
// items after and before.
func (c *BoardCache) MoveItems(ctx context.Context, items []entity.Id, column, after, before entity.Id) ([]*board.MoveItemOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.MoveItemsRaw(author, time.Now().Unix(), items, column, after, before, nil)
}

func (c *BoardCache) MoveItemsRaw(author identity.Interface, unixTime int64, items []entity.Id, column, after, before entity.Id, metadata map[string]string) ([]*board.MoveItemOperation, error) {
	return board.MoveItems(c, author, unixTime, items, column, after, before, metadata)
}

// RemoveItem removes an item. The entity it refers to, if any, is left as it is.
func (c *BoardCache) RemoveItem(ctx context.Context, item entity.Id) (*board.RemoveItemOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.RemoveItemRaw(author, time.Now().Unix(), item, nil)
}

func (c *BoardCache) RemoveItemRaw(author identity.Interface, unixTime int64, item entity.Id, metadata map[string]string) (*board.RemoveItemOperation, error) {
	return board.RemoveItem(c, author, unixTime, item, metadata)
}

// EditDraft changes the title of a draft.
func (c *BoardCache) EditDraft(ctx context.Context, item entity.Id, title string) (*board.EditDraftOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.EditDraftRaw(author, time.Now().Unix(), item, title, nil)
}

func (c *BoardCache) EditDraftRaw(author identity.Interface, unixTime int64, item entity.Id, title string, metadata map[string]string) (*board.EditDraftOperation, error) {
	return board.EditDraft(c, author, unixTime, item, title, metadata)
}

// ConvertDraft turns a draft into a reference to an entity, see
// board.ConvertDraftOperation. The entity is created on its own, beforehand.
func (c *BoardCache) ConvertDraft(ctx context.Context, item entity.Id, ref board.Reference) (*board.ConvertDraftOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.ConvertDraftRaw(author, time.Now().Unix(), item, ref, nil)
}

func (c *BoardCache) ConvertDraftRaw(author identity.Interface, unixTime int64, item entity.Id, ref board.Reference, metadata map[string]string) (*board.ConvertDraftOperation, error) {
	return board.ConvertDraft(c, author, unixTime, item, ref, metadata)
}

func (c *BoardCache) SetMetadata(ctx context.Context, target entity.Id, newMetadata map[string]string) (*dag.SetMetadataOperation[*board.Snapshot], error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, err
	}

	return c.SetMetadataRaw(author, time.Now().Unix(), target, newMetadata)
}

func (c *BoardCache) SetMetadataRaw(author identity.Interface, unixTime int64, target entity.Id, newMetadata map[string]string) (*dag.SetMetadataOperation[*board.Snapshot], error) {
	return board.SetMetadata(c, author, unixTime, target, newMetadata)
}
