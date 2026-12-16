package resolvers

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/git-bug/git-bug/api/graphql/connections"
	"github.com/git-bug/git-bug/api/graphql/graph"
	"github.com/git-bug/git-bug/api/graphql/models"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ graph.BugResolver = &bugResolver{}

type bugResolver struct{}

func (bugResolver) HumanID(_ context.Context, obj models.BugWrapper) (string, error) {
	return obj.Id().Human(), nil
}

func (bugResolver) Boards(ctx context.Context, obj models.BugWrapper, after *string, before *string, first *int, last *int) (*models.BoardConnection, error) {
	ids := obj.Repo().Boards().Holding(ctx, board.Reference{Namespace: bug.Namespace, Id: obj.Id()})
	return boardConnection(ctx, obj.Repo(), ids, after, before, first, last)
}

func (bugResolver) Assignees(_ context.Context, obj models.BugWrapper) ([]*models.BugAssignee, error) {
	ids := obj.Assignees()
	res := make([]*models.BugAssignee, len(ids))
	for i, id := range ids {
		res[i] = &models.BugAssignee{Repo: obj.Repo(), Id: id}
	}
	return res, nil
}

func (bugResolver) Dependencies(_ context.Context, obj models.BugWrapper) ([]*models.BugDependency, error) {
	ids := obj.Dependencies()
	res := make([]*models.BugDependency, len(ids))
	for i, id := range ids {
		res[i] = &models.BugDependency{Repo: obj.Repo(), Id: id}
	}
	return res, nil
}

func (bugResolver) Dependents(ctx context.Context, obj models.BugWrapper, after *string, before *string, first *int, last *int) (*models.BugConnection, error) {
	ids := obj.Repo().Bugs().Dependents(ctx, obj.Id())
	return bugConnection(ctx, obj.Repo(), ids, after, before, first, last)
}

func (bugResolver) Ready(ctx context.Context, obj models.BugWrapper) (bool, error) {
	return obj.Repo().Bugs().Ready(ctx, obj.Id())
}

func (bugResolver) Comments(ctx context.Context, obj models.BugWrapper, after *string, before *string, first *int, last *int) (*models.BugCommentConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	edger := func(comment bug.Comment, offset int) connections.Edge {
		return models.BugCommentEdge{
			Node:   &comment,
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.BugCommentEdge, nodes []bug.Comment, info *models.PageInfo, totalCount int) (*models.BugCommentConnection, error) {
		var commentNodes []*bug.Comment
		for _, c := range nodes {
			commentNodes = append(commentNodes, &c)
		}
		return &models.BugCommentConnection{
			Edges:      edges,
			Nodes:      commentNodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	comments, err := obj.Comments(ctx)
	if err != nil {
		return nil, err
	}

	return connections.Connection(comments, edger, conMaker, input)
}

func (bugResolver) Operations(ctx context.Context, obj models.BugWrapper, after *string, before *string, first *int, last *int) (*models.OperationConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	edger := func(op dag.Operation, offset int) connections.Edge {
		return models.OperationEdge{
			Node:   op,
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.OperationEdge, nodes []dag.Operation, info *models.PageInfo, totalCount int) (*models.OperationConnection, error) {
		return &models.OperationConnection{
			Edges:      edges,
			Nodes:      nodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	ops, err := obj.Operations(ctx)
	if err != nil {
		return nil, err
	}

	return connections.Connection(ops, edger, conMaker, input)
}

func (bugResolver) Timeline(ctx context.Context, obj models.BugWrapper, after *string, before *string, first *int, last *int) (*models.BugTimelineItemConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	edger := func(op bug.TimelineItem, offset int) connections.Edge {
		return models.BugTimelineItemEdge{
			Node:   op,
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.BugTimelineItemEdge, nodes []bug.TimelineItem, info *models.PageInfo, totalCount int) (*models.BugTimelineItemConnection, error) {
		return &models.BugTimelineItemConnection{
			Edges:      edges,
			Nodes:      nodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	timeline, err := obj.Timeline(ctx)
	if err != nil {
		return nil, err
	}

	return connections.Connection(timeline, edger, conMaker, input)
}

func (bugResolver) Actors(ctx context.Context, obj models.BugWrapper, after *string, before *string, first *int, last *int) (*models.IdentityConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	edger := func(actor models.IdentityWrapper, offset int) connections.Edge {
		return models.IdentityEdge{
			Node:   actor,
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.IdentityEdge, nodes []models.IdentityWrapper, info *models.PageInfo, totalCount int) (*models.IdentityConnection, error) {
		return &models.IdentityConnection{
			Edges:      edges,
			Nodes:      nodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	actors, err := obj.Actors(ctx)
	if err != nil {
		return nil, err
	}

	return connections.Connection(actors, edger, conMaker, input)
}

func (bugResolver) Participants(ctx context.Context, obj models.BugWrapper, after *string, before *string, first *int, last *int) (*models.IdentityConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	edger := func(participant models.IdentityWrapper, offset int) connections.Edge {
		return models.IdentityEdge{
			Node:   participant,
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.IdentityEdge, nodes []models.IdentityWrapper, info *models.PageInfo, totalCount int) (*models.IdentityConnection, error) {
		return &models.IdentityConnection{
			Edges:      edges,
			Nodes:      nodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	participants, err := obj.Participants(ctx)
	if err != nil {
		return nil, err
	}

	return connections.Connection(participants, edger, conMaker, input)
}

var _ graph.BugCommentResolver = &commentResolver{}

type commentResolver struct{}

func (c commentResolver) Author(_ context.Context, obj *bug.Comment) (models.IdentityWrapper, error) {
	return models.NewLoadedIdentity(obj.Author), nil
}

var _ graph.BugAssigneeResolver = &bugAssigneeResolver{}

type bugAssigneeResolver struct{}

// Identity returns the identity assigned, nil if it is not in the repository.
func (bugAssigneeResolver) Identity(ctx context.Context, obj *models.BugAssignee) (models.IdentityWrapper, error) {
	excerpt, err := obj.Repo.Identities().ResolveExcerpt(ctx, obj.Id)
	if entity.IsErrNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return models.NewLazyIdentity(obj.Repo, excerpt), nil
}

var _ graph.BugDependencyResolver = &bugDependencyResolver{}

type bugDependencyResolver struct{}

// Bug returns the bug depended on, nil if it is not in the repository. In the
// payload of a mutation, it is the bug as the request left it, see
// CommitMutations.
func (bugDependencyResolver) Bug(ctx context.Context, obj *models.BugDependency) (models.BugWrapper, error) {
	excerpt, err := obj.Repo.Bugs().ResolveExcerpt(ctx, obj.Id)
	if entity.IsErrNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return models.NewLazyBug(obj.Repo, excerpt), nil
}

// bugConnection paginates the bugs of repo with the given ids, the most recently
// created first. A bug removed since the ids were listed, as by a pull, is left
// out.
func bugConnection(ctx context.Context, repo *cache.RepoCache, ids []entity.Id, after *string, before *string, first *int, last *int) (*models.BugConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	excerpts := make([]*cache.BugExcerpt, 0, len(ids))
	for _, id := range ids {
		excerpt, err := repo.Bugs().ResolveExcerpt(ctx, id)
		if entity.IsErrNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		excerpts = append(excerpts, excerpt)
	}
	slices.SortFunc(excerpts, func(a, b *cache.BugExcerpt) int {
		return cmp.Or(
			cmp.Compare(b.CreateLamportTime, a.CreateLamportTime),
			strings.Compare(a.Id().String(), b.Id().String()),
		)
	})

	edger := func(excerpt *cache.BugExcerpt, offset int) connections.Edge {
		return models.BugEdge{
			Node:   models.NewLazyBug(repo, excerpt),
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.BugEdge, _ []*cache.BugExcerpt, info *models.PageInfo, totalCount int) (*models.BugConnection, error) {
		nodes := make([]models.BugWrapper, len(edges))
		for i, edge := range edges {
			nodes[i] = edge.Node
		}
		return &models.BugConnection{
			Edges:      edges,
			Nodes:      nodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	return connections.Connection(excerpts, edger, conMaker, input)
}
