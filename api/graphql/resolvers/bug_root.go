package resolvers

import (
	"github.com/git-bug/git-bug/api/graphql/graph"
)

type bugRootSubResolver struct{}

func (bugRootSubResolver) BugAssignee() graph.BugAssigneeResolver {
	return &bugAssigneeResolver{}
}

func (bugRootSubResolver) BugDependency() graph.BugDependencyResolver {
	return &bugDependencyResolver{}
}

func (bugRootSubResolver) BugDependencyChangeOperation() graph.BugDependencyChangeOperationResolver {
	return &bugDependencyChangeOperationResolver{}
}

func (bugRootSubResolver) BugDependencyChangeTimelineItem() graph.BugDependencyChangeTimelineItemResolver {
	return &bugDependencyChangeTimelineItem{}
}

func (bugRootSubResolver) BugAddCommentOperation() graph.BugAddCommentOperationResolver {
	return &bugAddCommentOperationResolver{}
}

func (bugRootSubResolver) BugAddCommentTimelineItem() graph.BugAddCommentTimelineItemResolver {
	return &bugAddCommentTimelineItemResolver{}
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
