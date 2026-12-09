package resolvers

import (
	"github.com/git-bug/git-bug/api/graphql/graph"
)

type bugRootSubResolver struct{}

func (bugRootSubResolver) BugAddCommentOperation() graph.BugAddCommentOperationResolver {
	return &bugAddCommentOperationResolver{}
}

func (bugRootSubResolver) BugAddCommentTimelineItem() graph.BugAddCommentTimelineItemResolver {
	return &bugAddCommentTimelineItemResolver{}
}

func (bugRootSubResolver) BugAddDependencyOperation() graph.BugAddDependencyOperationResolver {
	return &bugAddDependencyOperationResolver{}
}

func (bugRootSubResolver) BugAddDependencyTimelineItem() graph.BugAddDependencyTimelineItemResolver {
	return &bugAddDependencyTimelineItem{}
}

func (bugRootSubResolver) BugAssigneeChangeOperation() graph.BugAssigneeChangeOperationResolver {
	return &bugAssigneeChangeOperationResolver{}
}

func (bugRootSubResolver) BugAssigneeChangeTimelineItem() graph.BugAssigneeChangeTimelineItemResolver {
	return &bugAssigneeChangeTimelineItem{}
}

func (r bugRootSubResolver) BugComment() graph.BugCommentResolver {
	return &commentResolver{}
}

func (bugRootSubResolver) BugCommentHistoryStep() graph.BugCommentHistoryStepResolver {
	return &bugCommentHistoryStepResolver{}
}

func (bugRootSubResolver) BugCreateOperation() graph.BugCreateOperationResolver {
	return &bugCreateOperationResolver{}
}

func (bugRootSubResolver) BugCreateTimelineItem() graph.BugCreateTimelineItemResolver {
	return &bugCreateTimelineItemResolver{}
}

func (r bugRootSubResolver) BugEditCommentOperation() graph.BugEditCommentOperationResolver {
	return &bugEditCommentOperationResolver{}
}

func (bugRootSubResolver) BugLabelChangeOperation() graph.BugLabelChangeOperationResolver {
	return &bugLabelChangeOperationResolver{}
}

func (r bugRootSubResolver) BugLabelChangeTimelineItem() graph.BugLabelChangeTimelineItemResolver {
	return &bugLabelChangeTimelineItem{}
}

func (bugRootSubResolver) BugRemoveDependencyOperation() graph.BugRemoveDependencyOperationResolver {
	return &bugRemoveDependencyOperationResolver{}
}

func (bugRootSubResolver) BugRemoveDependencyTimelineItem() graph.BugRemoveDependencyTimelineItemResolver {
	return &bugRemoveDependencyTimelineItem{}
}

func (bugRootSubResolver) BugSetStatusOperation() graph.BugSetStatusOperationResolver {
	return &bugSetStatusOperationResolver{}
}

func (r bugRootSubResolver) BugSetStatusTimelineItem() graph.BugSetStatusTimelineItemResolver {
	return &bugSetStatusTimelineItem{}
}

func (r bugRootSubResolver) BugSetTitleOperation() graph.BugSetTitleOperationResolver {
	return &bugSetTitleOperationResolver{}
}

func (r bugRootSubResolver) BugSetTitleTimelineItem() graph.BugSetTitleTimelineItemResolver {
	return &bugSetTitleTimelineItem{}
}

func (r bugRootSubResolver) BugSetMetadataOperation() graph.BugSetMetadataOperationResolver {
	return &bugSetMetadataOperationResolver{}
}

func (r bugRootSubResolver) BugUnknownOperation() graph.BugUnknownOperationResolver {
	return &bugUnknownOperationResolver{}
}
