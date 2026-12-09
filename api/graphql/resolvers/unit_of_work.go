package resolvers

import (
	"context"
	"fmt"
	"sync"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/git-bug/git-bug/api/graphql/models"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entity"
)

var _ graphql.HandlerExtension = CommitMutations{}
var _ graphql.ResponseInterceptor = CommitMutations{}

// CommitMutations is a gqlgen extension making the mutations of a request
// all-or-nothing: they only stage their operations, committed once they all
// succeeded. The operations staged on the same entity end up in a single operation
// pack per author.
//
// The atomicity is per entity: when a request changes several entities and one of
// them fails to commit, the ones committed before stay.
//
// The payloads are resolved before the commit, when only the unit of work has the
// changes of the request. A field going from an entity to another one has to look
// there first, see linkedBug.
type CommitMutations struct{}

func (CommitMutations) ExtensionName() string {
	return "commit mutations"
}

func (CommitMutations) Validate(graphql.ExecutableSchema) error {
	return nil
}

func (CommitMutations) InterceptResponse(ctx context.Context, next graphql.ResponseHandler) *graphql.Response {
	// requests failing before execution (malformed body, parse error, unknown
	// operation) reach here too, without an operation to look at
	if !graphql.HasOperationContext(ctx) {
		return next(ctx)
	}
	op := graphql.GetOperationContext(ctx).Operation
	if op == nil || op.Operation != ast.Mutation {
		return next(ctx)
	}

	uow := &unitOfWork{
		bugs:   make(map[*cache.RepoCache]map[entity.Id]*cache.BugCache),
		boards: make(map[*cache.RepoCache]map[entity.Id]*cache.BoardCache),
	}
	resp := next(context.WithValue(ctx, unitOfWorkCtxKey{}, uow))
	if resp == nil {
		return nil
	}

	if len(resp.Errors) == 0 {
		err := uow.commit(ctx)
		if err != nil {
			resp.Errors = append(resp.Errors, gqlerror.Errorf("%s", err))
		}
	}
	// the payloads show the staged operations: with nothing committed, they
	// would be lying
	if len(resp.Errors) > 0 {
		resp.Data = nil
	}
	return resp
}

// unitOfWorkCtxKey is the context key of the unit of work, a type of its own to
// not collide with any other key.
type unitOfWorkCtxKey struct{}

// unitOfWork holds the views the mutations of a request stage their operations
// on, one per entity, for CommitMutations to commit them together.
type unitOfWork struct {
	// mu guards the views below: mutations execute one after the other, but a deferred
	// field of a payload can be resolved while the next mutation executes
	mu sync.Mutex

	// the views, per repository then per entity: the same entity can be in several
	// repositories, each with its own view
	bugs   map[*cache.RepoCache]map[entity.Id]*cache.BugCache
	boards map[*cache.RepoCache]map[entity.Id]*cache.BoardCache
}

func unitOfWorkFromCtx(ctx context.Context) *unitOfWork {
	uow, ok := ctx.Value(unitOfWorkCtxKey{}).(*unitOfWork)
	if !ok {
		panic("mutation outside of a unit of work, see CommitMutations")
	}
	return uow
}

// commit commits the entities, stopping at the first failure. The bugs come
// first, so that a board doesn't refer to a bug that a failure left out.
func (uow *unitOfWork) commit(ctx context.Context) error {
	uow.mu.Lock()
	defer uow.mu.Unlock()
	for _, bugs := range uow.bugs {
		for id, b := range bugs {
			err := b.CommitAsNeeded(ctx)
			if err != nil {
				return fmt.Errorf("can't commit bug %s: %w", id.Human(), err)
			}
		}
	}
	for _, boards := range uow.boards {
		for id, b := range boards {
			err := b.CommitAsNeeded(ctx)
			if err != nil {
				return fmt.Errorf("can't commit board %s: %w", id.Human(), err)
			}
		}
	}
	return nil
}

// trackBug adds a bug to the unit of work, and returns the view to stage on: the one
// already there for this bug if any, b otherwise.
func (uow *unitOfWork) trackBug(repo *cache.RepoCache, b *cache.BugCache) *cache.BugCache {
	uow.mu.Lock()
	defer uow.mu.Unlock()
	if existing, ok := uow.bugs[repo][b.Id()]; ok {
		return existing
	}
	if uow.bugs[repo] == nil {
		uow.bugs[repo] = make(map[entity.Id]*cache.BugCache)
	}
	uow.bugs[repo][b.Id()] = b
	return b
}

// resolveBug finds an existing bug to stage operations on, and tracks it. To follow
// a link to a bug in a response, see linkedBug. The bugs created by the request are
// not found: their ids can't be known by the request.
func (uow *unitOfWork) resolveBug(ctx context.Context, repo *cache.RepoCache, prefix string) (*cache.BugCache, error) {
	b, err := repo.Bugs().ResolvePrefix(ctx, prefix)
	if err != nil {
		return nil, err
	}
	return uow.trackBug(repo, b), nil
}

func (uow *unitOfWork) resolveBugComment(ctx context.Context, repo *cache.RepoCache, prefix string) (*cache.BugCache, entity.CombinedId, error) {
	b, id, err := repo.Bugs().ResolveComment(ctx, prefix)
	if err != nil {
		return nil, id, err
	}
	return uow.trackBug(repo, b), id, nil
}

// linkedBug returns the bug that another entity refers to, such as the bug of a
// board item. Any field following such a link has to use it rather than the cache:
// in the payload of a mutation, the request may have created or changed the bug,
// which the cache only knows after the commit.
func linkedBug(ctx context.Context, repo *cache.RepoCache, id entity.Id) (models.BugWrapper, error) {
	// a query has no unit of work
	if uow, ok := ctx.Value(unitOfWorkCtxKey{}).(*unitOfWork); ok {
		uow.mu.Lock()
		b, ok := uow.bugs[repo][id]
		uow.mu.Unlock()
		if ok {
			return models.NewLoadedBug(b.Snapshot()), nil
		}
	}

	excerpt, err := repo.Bugs().ResolveExcerpt(id)
	if err != nil {
		return nil, err
	}
	return models.NewLazyBug(repo, excerpt), nil
}

// trackBoard adds a board to the unit of work, and returns the view to stage on: the
// one already there for this board if any, b otherwise.
func (uow *unitOfWork) trackBoard(repo *cache.RepoCache, b *cache.BoardCache) *cache.BoardCache {
	uow.mu.Lock()
	defer uow.mu.Unlock()
	if existing, ok := uow.boards[repo][b.Id()]; ok {
		return existing
	}
	if uow.boards[repo] == nil {
		uow.boards[repo] = make(map[entity.Id]*cache.BoardCache)
	}
	uow.boards[repo][b.Id()] = b
	return b
}

// resolveBoard finds an existing board to stage operations on, and tracks it. The
// boards created by the request are not found: their ids can't be known by the
// request.
func (uow *unitOfWork) resolveBoard(ctx context.Context, repo *cache.RepoCache, prefix string) (*cache.BoardCache, error) {
	b, err := repo.Boards().ResolvePrefix(ctx, prefix)
	if err != nil {
		return nil, err
	}
	return uow.trackBoard(repo, b), nil
}
