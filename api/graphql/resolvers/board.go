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
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ graph.BoardResolver = &boardResolver{}

type boardResolver struct{}

func (boardResolver) HumanID(_ context.Context, obj models.BoardWrapper) (string, error) {
	return obj.Id().Human(), nil
}

func (boardResolver) Actors(ctx context.Context, obj models.BoardWrapper, after *string, before *string, first *int, last *int) (*models.IdentityConnection, error) {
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

func (boardResolver) Columns(ctx context.Context, obj models.BoardWrapper) ([]*models.BoardColumn, error) {
	snap, err := obj.Snapshot(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]*models.BoardColumn, len(snap.Columns))
	for i, column := range snap.Columns {
		result[i] = &models.BoardColumn{Column: column, Repo: obj.Repo(), Board: snap}
	}
	return result, nil
}

func (boardResolver) Items(ctx context.Context, obj models.BoardWrapper, after *string, before *string, first *int, last *int) (*models.BoardItemConnection, error) {
	snap, err := obj.Snapshot(ctx)
	if err != nil {
		return nil, err
	}

	return boardItemConnection(obj.Repo(), snap, snap.Items, after, before, first, last)
}

func (boardResolver) ItemsWithoutColumn(ctx context.Context, obj models.BoardWrapper, after *string, before *string, first *int, last *int) (*models.BoardItemConnection, error) {
	snap, err := obj.Snapshot(ctx)
	if err != nil {
		return nil, err
	}

	return boardItemConnection(obj.Repo(), snap, snap.ItemsOf(""), after, before, first, last)
}

func (boardResolver) Operations(ctx context.Context, obj models.BoardWrapper, after *string, before *string, first *int, last *int) (*models.OperationConnection, error) {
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

	snap, err := obj.Snapshot(ctx)
	if err != nil {
		return nil, err
	}

	return connections.Connection(snap.Operations, edger, conMaker, input)
}

var _ graph.BoardColumnResolver = &boardColumnResolver{}

type boardColumnResolver struct{}

func (boardColumnResolver) Items(_ context.Context, obj *models.BoardColumn, after *string, before *string, first *int, last *int) (*models.BoardItemConnection, error) {
	return boardItemConnection(obj.Repo, obj.Board, obj.Board.ItemsOf(obj.Id), after, before, first, last)
}

var _ graph.BoardBugItemResolver = &boardBugItemResolver{}

type boardBugItemResolver struct{}

// Bug returns the bug, nil if it is not in the repository. In the payload of a
// mutation, it is the bug as the request left it, see CommitMutations.
func (boardBugItemResolver) Bug(ctx context.Context, obj *models.BoardBugItem) (models.BugWrapper, error) {
	excerpt, err := obj.Repo().Bugs().ResolveExcerpt(ctx, obj.BugId())
	if entity.IsErrNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return models.NewLazyBug(obj.Repo(), excerpt), nil
}

// Title returns the title of the bug, nil if it is not in the repository.
func (r boardBugItemResolver) Title(ctx context.Context, obj *models.BoardBugItem) (*string, error) {
	b, err := r.Bug(ctx, obj)
	if err != nil || b == nil {
		return nil, err
	}
	title := b.Title()
	return &title, nil
}

// boardItemConnection paginates items of the board snap of repo.
func boardItemConnection(repo *cache.RepoCache, snap *board.Snapshot, items []board.Item, after *string, before *string, first *int, last *int) (*models.BoardItemConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	edger := func(item models.BoardItem, offset int) connections.Edge {
		return models.BoardItemEdge{
			Node:   item,
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.BoardItemEdge, nodes []models.BoardItem, info *models.PageInfo, totalCount int) (*models.BoardItemConnection, error) {
		return &models.BoardItemConnection{
			Edges:      edges,
			Nodes:      nodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	source := make([]models.BoardItem, len(items))
	for i, item := range items {
		source[i] = models.NewBoardItem(repo, snap, item)
	}

	return connections.Connection(source, edger, conMaker, input)
}

// boardConnection paginates the boards of repo with the given ids, the most
// recently created first. A board removed since the ids were listed, as by a
// pull, is left out.
func boardConnection(ctx context.Context, repo *cache.RepoCache, ids []entity.Id, after *string, before *string, first *int, last *int) (*models.BoardConnection, error) {
	input := models.ConnectionInput{
		Before: before,
		After:  after,
		First:  first,
		Last:   last,
	}

	excerpts := make([]*cache.BoardExcerpt, 0, len(ids))
	for _, id := range ids {
		excerpt, err := repo.Boards().ResolveExcerpt(ctx, id)
		if entity.IsErrNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		excerpts = append(excerpts, excerpt)
	}
	slices.SortFunc(excerpts, func(a, b *cache.BoardExcerpt) int {
		return cmp.Or(
			cmp.Compare(b.CreateLamportTime, a.CreateLamportTime),
			strings.Compare(a.Id().String(), b.Id().String()),
		)
	})

	edger := func(excerpt *cache.BoardExcerpt, offset int) connections.Edge {
		return models.BoardEdge{
			Node:   models.NewLazyBoard(repo, excerpt),
			Cursor: connections.OffsetToCursor(offset),
		}
	}

	conMaker := func(edges []*models.BoardEdge, _ []*cache.BoardExcerpt, info *models.PageInfo, totalCount int) (*models.BoardConnection, error) {
		nodes := make([]models.BoardWrapper, len(edges))
		for i, edge := range edges {
			nodes[i] = edge.Node
		}
		return &models.BoardConnection{
			Edges:      edges,
			Nodes:      nodes,
			PageInfo:   info,
			TotalCount: totalCount,
		}, nil
	}

	return connections.Connection(excerpts, edger, conMaker, input)
}
