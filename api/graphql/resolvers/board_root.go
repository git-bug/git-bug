package resolvers

import (
	"github.com/git-bug/git-bug/api/graphql/graph"
)

type boardRootSubResolver struct{}

func (boardRootSubResolver) BoardColumn() graph.BoardColumnResolver {
	return &boardColumnResolver{}
}

func (boardRootSubResolver) BoardBugItem() graph.BoardBugItemResolver {
	return &boardBugItemResolver{}
}

func (boardRootSubResolver) BoardCreateOperation() graph.BoardCreateOperationResolver {
	return &boardCreateOperationResolver{}
}

func (boardRootSubResolver) BoardSetTitleOperation() graph.BoardSetTitleOperationResolver {
	return &boardSetTitleOperationResolver{}
}

func (boardRootSubResolver) BoardSetDescriptionOperation() graph.BoardSetDescriptionOperationResolver {
	return &boardSetDescriptionOperationResolver{}
}

func (boardRootSubResolver) BoardAddColumnOperation() graph.BoardAddColumnOperationResolver {
	return &boardAddColumnOperationResolver{}
}

func (boardRootSubResolver) BoardEditColumnOperation() graph.BoardEditColumnOperationResolver {
	return &boardEditColumnOperationResolver{}
}

func (boardRootSubResolver) BoardRemoveColumnOperation() graph.BoardRemoveColumnOperationResolver {
	return &boardRemoveColumnOperationResolver{}
}

func (boardRootSubResolver) BoardAddItemDraftOperation() graph.BoardAddItemDraftOperationResolver {
	return &boardAddItemDraftOperationResolver{}
}

func (boardRootSubResolver) BoardAddItemEntityOperation() graph.BoardAddItemEntityOperationResolver {
	return &boardAddItemEntityOperationResolver{}
}

func (boardRootSubResolver) BoardMoveItemOperation() graph.BoardMoveItemOperationResolver {
	return &boardMoveItemOperationResolver{}
}

func (boardRootSubResolver) BoardRemoveItemOperation() graph.BoardRemoveItemOperationResolver {
	return &boardRemoveItemOperationResolver{}
}

func (boardRootSubResolver) BoardEditDraftOperation() graph.BoardEditDraftOperationResolver {
	return &boardEditDraftOperationResolver{}
}

func (boardRootSubResolver) BoardConvertDraftOperation() graph.BoardConvertDraftOperationResolver {
	return &boardConvertDraftOperationResolver{}
}

func (boardRootSubResolver) BoardSetMetadataOperation() graph.BoardSetMetadataOperationResolver {
	return &boardSetMetadataOperationResolver{}
}

func (boardRootSubResolver) BoardUnknownOperation() graph.BoardUnknownOperationResolver {
	return &boardUnknownOperationResolver{}
}
