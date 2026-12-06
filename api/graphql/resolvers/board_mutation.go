package resolvers

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/git-bug/git-bug/api/auth"
	"github.com/git-bug/git-bug/api/graphql/models"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/util/text"
)

func (r mutationResolver) getBoard(ctx context.Context, repoRef *string, boardPrefix string) (*cache.RepoCache, *cache.BoardCache, error) {
	repo, err := r.getRepo(repoRef)
	if err != nil {
		return nil, nil, err
	}

	b, err := unitOfWorkFromCtx(ctx).resolveBoard(ctx, repo, boardPrefix)
	if err != nil {
		return nil, nil, err
	}
	return repo, b, nil
}

// searchColumn returns the column of the board with this id.
func searchColumn(snap *board.Snapshot, id entity.CombinedId) (*board.Column, error) {
	column, err := snap.SearchColumn(id)
	if err != nil {
		return nil, fmt.Errorf("column %s: %w", id.Human(), err)
	}
	return column, nil
}

// searchItem returns the item of the board with this id.
func searchItem(snap *board.Snapshot, id entity.CombinedId) (*board.Item, error) {
	item, err := snap.SearchItem(id)
	if err != nil {
		return nil, fmt.Errorf("item %s: %w", id.Human(), err)
	}
	return item, nil
}

// columnId returns the id within the board of the column with this id, empty for
// none.
func columnId(snap *board.Snapshot, id *entity.CombinedId) (entity.Id, error) {
	if id == nil {
		return "", nil
	}
	column, err := searchColumn(snap, *id)
	if err != nil {
		return "", err
	}
	return column.Id, nil
}

// itemId returns the id within the board of the item with this id, empty for
// none.
func itemId(snap *board.Snapshot, id *entity.CombinedId) (entity.Id, error) {
	if id == nil {
		return "", nil
	}
	item, err := searchItem(snap, *id)
	if err != nil {
		return "", err
	}
	return item.Id, nil
}

// neighbours returns the ids within the board of the columns or of the items after
// and before, empty for none, with find being columnId or itemId. One that is no
// longer on the board is left out, to go next to the other one. It is an error when
// none of those given is left.
func neighbours(snap *board.Snapshot, after, before *entity.CombinedId, find func(*board.Snapshot, *entity.CombinedId) (entity.Id, error)) (entity.Id, entity.Id, error) {
	afterId, afterErr := find(snap, after)
	beforeId, beforeErr := find(snap, before)
	if afterId == "" && beforeId == "" {
		return "", "", cmp.Or(afterErr, beforeErr)
	}
	return afterId, beforeId, nil
}

func (r mutationResolver) BoardCreate(ctx context.Context, input models.BoardCreateInput) (*models.BoardCreatePayload, error) {
	repo, err := r.getRepo(input.RepoRef)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	var description string
	if input.Description != nil {
		description = text.Cleanup(*input.Description)
	}

	unixTime := time.Now().Unix()
	b, op, err := repo.Boards().NewRaw(author,
		unixTime,
		text.CleanupOneLine(input.Title),
		description,
		nil)
	if err != nil {
		return nil, err
	}
	for i, column := range input.Columns {
		_, _, err := b.AddColumnRaw(author, unixTime, text.CleanupOneLine(column.Name), column.PriorityOrdered, "", "", nil)
		if err != nil {
			return nil, fmt.Errorf("column %d: %w", i+1, err)
		}
	}
	unitOfWorkFromCtx(ctx).trackBoard(repo, b)

	return &models.BoardCreatePayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardSetTitle(ctx context.Context, input models.BoardSetTitleInput) (*models.BoardSetTitlePayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	op, err := b.SetTitleRaw(author, time.Now().Unix(), text.CleanupOneLine(input.Title), nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardSetTitlePayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardSetDescription(ctx context.Context, input models.BoardSetDescriptionInput) (*models.BoardSetDescriptionPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	op, err := b.SetDescriptionRaw(author, time.Now().Unix(), text.Cleanup(input.Description), nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardSetDescriptionPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardAddColumn(ctx context.Context, input models.BoardAddColumnInput) (*models.BoardAddColumnPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	after, before, err := neighbours(b.Snapshot(), input.After, input.Before, columnId)
	if err != nil {
		return nil, err
	}

	id, op, err := b.AddColumnRaw(author, time.Now().Unix(), text.CleanupOneLine(input.Name), input.PriorityOrdered, after, before, nil)
	if err != nil {
		return nil, err
	}

	snap := b.Snapshot()
	column, err := searchColumn(snap, id)
	if err != nil {
		return nil, err
	}

	return &models.BoardAddColumnPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, snap),
		Column:           &models.BoardColumn{Column: *column, Repo: repo, Board: snap},
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardEditColumn(ctx context.Context, input models.BoardEditColumnInput) (*models.BoardEditColumnPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	column, err := searchColumn(b.Snapshot(), input.Column)
	if err != nil {
		return nil, err
	}

	var name *string
	if input.Name != nil {
		cleaned := text.CleanupOneLine(*input.Name)
		name = &cleaned
	}

	op, err := b.EditColumnRaw(author, time.Now().Unix(), column.Id, name, input.PriorityOrdered, nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardEditColumnPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardMoveColumn(ctx context.Context, input models.BoardMoveColumnInput) (*models.BoardMoveColumnPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	snap := b.Snapshot()
	column, err := searchColumn(snap, input.Column)
	if err != nil {
		return nil, err
	}
	after, before, err := neighbours(snap, input.After, input.Before, columnId)
	if err != nil {
		return nil, err
	}

	op, err := b.MoveColumnRaw(author, time.Now().Unix(), column.Id, after, before, nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardMoveColumnPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardRemoveColumn(ctx context.Context, input models.BoardRemoveColumnInput) (*models.BoardRemoveColumnPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	column, err := searchColumn(b.Snapshot(), input.Column)
	if err != nil {
		return nil, err
	}

	op, err := b.RemoveColumnRaw(author, time.Now().Unix(), column.Id, nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardRemoveColumnPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardAddDraft(ctx context.Context, input models.BoardAddDraftInput) (*models.BoardAddDraftPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	snap := b.Snapshot()
	column, err := columnId(snap, input.Column)
	if err != nil {
		return nil, err
	}
	after, before, err := neighbours(snap, input.After, input.Before, itemId)
	if err != nil {
		return nil, err
	}

	id, op, err := b.AddItemDraftRaw(author, time.Now().Unix(), text.CleanupOneLine(input.Title), column, after, before, nil)
	if err != nil {
		return nil, err
	}

	snap = b.Snapshot()
	item, err := searchItem(snap, id)
	if err != nil {
		return nil, err
	}

	return &models.BoardAddDraftPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, snap),
		Item:             models.NewBoardItem(repo, snap, *item),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardAddBug(ctx context.Context, input models.BoardAddBugInput) (*models.BoardAddBugPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	excerpt, err := repo.Bugs().ResolveExcerptPrefix(input.BugPrefix)
	if err != nil {
		return nil, err
	}
	ref := board.Reference{Namespace: bug.Namespace, Id: excerpt.Id()}

	snap := b.Snapshot()
	if i := slices.IndexFunc(snap.Items, func(item board.Item) bool { return item.Entity == ref }); i >= 0 {
		return &models.BoardAddBugPayload{
			ClientMutationID: input.ClientMutationID,
			Board:            models.NewLoadedBoard(repo, snap),
			Item:             models.NewBoardItem(repo, snap, snap.Items[i]),
		}, nil
	}
	column, err := columnId(snap, input.Column)
	if err != nil {
		return nil, err
	}
	after, before, err := neighbours(snap, input.After, input.Before, itemId)
	if err != nil {
		return nil, err
	}

	id, op, err := b.AddItemEntityRaw(author, time.Now().Unix(), ref, column, after, before, nil)
	if err != nil {
		return nil, err
	}

	snap = b.Snapshot()
	item, err := searchItem(snap, id)
	if err != nil {
		return nil, err
	}

	return &models.BoardAddBugPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, snap),
		Item:             models.NewBoardItem(repo, snap, *item),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardMoveItems(ctx context.Context, input models.BoardMoveItemsInput) (*models.BoardMoveItemsPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	if len(input.Items) == 0 {
		return nil, fmt.Errorf("no item to move")
	}

	snap := b.Snapshot()
	ids := make([]entity.Id, len(input.Items))
	for i, id := range input.Items {
		item, err := searchItem(snap, id)
		if err != nil {
			return nil, err
		}
		ids[i] = item.Id
	}
	column, err := columnId(snap, input.Column)
	if err != nil {
		return nil, err
	}
	after, before, err := neighbours(snap, input.After, input.Before, itemId)
	if err != nil {
		return nil, err
	}

	ops, err := b.MoveItemsRaw(author, time.Now().Unix(), ids, column, after, before, nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardMoveItemsPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operations:       ops,
	}, nil
}

func (r mutationResolver) BoardRemoveItem(ctx context.Context, input models.BoardRemoveItemInput) (*models.BoardRemoveItemPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	item, err := searchItem(b.Snapshot(), input.Item)
	if err != nil {
		return nil, err
	}

	op, err := b.RemoveItemRaw(author, time.Now().Unix(), item.Id, nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardRemoveItemPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

// searchDraft returns the item of the board with this id, which must be a draft.
func searchDraft(snap *board.Snapshot, id entity.CombinedId) (*board.Item, error) {
	item, err := searchItem(snap, id)
	if err != nil {
		return nil, err
	}
	if !item.IsDraft() {
		return nil, fmt.Errorf("item %s is not a draft", id.Human())
	}
	return item, nil
}

func (r mutationResolver) BoardEditDraft(ctx context.Context, input models.BoardEditDraftInput) (*models.BoardEditDraftPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	item, err := searchDraft(b.Snapshot(), input.Item)
	if err != nil {
		return nil, err
	}

	op, err := b.EditDraftRaw(author, time.Now().Unix(), item.Id, text.CleanupOneLine(input.Title), nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardEditDraftPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BoardConvertDraft(ctx context.Context, input models.BoardConvertDraftInput) (*models.BoardConvertDraftPayload, error) {
	repo, b, err := r.getBoard(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	item, err := searchDraft(b.Snapshot(), input.Item)
	if err != nil {
		return nil, err
	}

	var message string
	if input.Message != nil {
		message = text.Cleanup(*input.Message)
	}

	unixTime := time.Now().Unix()
	created, bugOp, err := repo.Bugs().NewRaw(author, unixTime, item.Title, message, nil, nil)
	if err != nil {
		return nil, err
	}
	unitOfWorkFromCtx(ctx).trackBug(repo, created)

	ref := board.Reference{Namespace: bug.Namespace, Id: created.Id()}
	op, err := b.ConvertDraftRaw(author, unixTime, item.Id, ref, nil)
	if err != nil {
		return nil, err
	}

	return &models.BoardConvertDraftPayload{
		ClientMutationID: input.ClientMutationID,
		Board:            models.NewLoadedBoard(repo, b.Snapshot()),
		Bug:              models.NewLoadedBug(created.Snapshot()),
		BugOperation:     bugOp,
		Operation:        op,
	}, nil
}
