package resolvers

import (
	"context"

	"github.com/git-bug/git-bug/api/graphql/graph"
	"github.com/git-bug/git-bug/api/graphql/models"
	"github.com/git-bug/git-bug/entities/board"
)

var _ graph.BoardCreateOperationResolver = boardCreateOperationResolver{}

type boardCreateOperationResolver struct{}

func (boardCreateOperationResolver) Author(_ context.Context, obj *board.CreateOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardSetTitleOperationResolver = boardSetTitleOperationResolver{}

type boardSetTitleOperationResolver struct{}

func (boardSetTitleOperationResolver) Author(_ context.Context, obj *board.SetTitleOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardSetDescriptionOperationResolver = boardSetDescriptionOperationResolver{}

type boardSetDescriptionOperationResolver struct{}

func (boardSetDescriptionOperationResolver) Author(_ context.Context, obj *board.SetDescriptionOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardAddColumnOperationResolver = boardAddColumnOperationResolver{}

type boardAddColumnOperationResolver struct{}

func (boardAddColumnOperationResolver) Author(_ context.Context, obj *board.AddColumnOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardEditColumnOperationResolver = boardEditColumnOperationResolver{}

type boardEditColumnOperationResolver struct{}

func (boardEditColumnOperationResolver) Author(_ context.Context, obj *board.EditColumnOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardRemoveColumnOperationResolver = boardRemoveColumnOperationResolver{}

type boardRemoveColumnOperationResolver struct{}

func (boardRemoveColumnOperationResolver) Author(_ context.Context, obj *board.RemoveColumnOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardAddItemDraftOperationResolver = boardAddItemDraftOperationResolver{}

type boardAddItemDraftOperationResolver struct{}

func (boardAddItemDraftOperationResolver) Author(_ context.Context, obj *board.AddItemDraftOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardAddItemEntityOperationResolver = boardAddItemEntityOperationResolver{}

type boardAddItemEntityOperationResolver struct{}

func (boardAddItemEntityOperationResolver) Author(_ context.Context, obj *board.AddItemEntityOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardMoveItemOperationResolver = boardMoveItemOperationResolver{}

type boardMoveItemOperationResolver struct{}

func (boardMoveItemOperationResolver) Author(_ context.Context, obj *board.MoveItemOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardRemoveItemOperationResolver = boardRemoveItemOperationResolver{}

type boardRemoveItemOperationResolver struct{}

func (boardRemoveItemOperationResolver) Author(_ context.Context, obj *board.RemoveItemOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardEditDraftOperationResolver = boardEditDraftOperationResolver{}

type boardEditDraftOperationResolver struct{}

func (boardEditDraftOperationResolver) Author(_ context.Context, obj *board.EditDraftOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardConvertDraftOperationResolver = boardConvertDraftOperationResolver{}

type boardConvertDraftOperationResolver struct{}

func (boardConvertDraftOperationResolver) Author(_ context.Context, obj *board.ConvertDraftOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardSetMetadataOperationResolver = boardSetMetadataOperationResolver{}

type boardSetMetadataOperationResolver struct{}

func (boardSetMetadataOperationResolver) Author(_ context.Context, obj *board.SetMetadataOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}

var _ graph.BoardUnknownOperationResolver = boardUnknownOperationResolver{}

type boardUnknownOperationResolver struct{}

func (boardUnknownOperationResolver) Author(_ context.Context, obj *board.UnknownOperation) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author()), nil
}
