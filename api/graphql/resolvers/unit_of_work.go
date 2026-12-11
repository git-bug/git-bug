package resolvers

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/git-bug/git-bug/cache"
)

var _ graphql.HandlerExtension = CommitMutations{}
var _ graphql.ResponseInterceptor = CommitMutations{}

// CommitMutations is a gqlgen extension making the mutations of a request
// all-or-nothing: they run in a unit of work, which only stages their operations,
// committed once they all succeeded, see cache.UnitOfWork. The operations staged
// on the same entity end up in a single operation pack per author.
//
// The atomicity is per entity: when a request changes several entities and one of
// them fails to commit, the ones committed before stay.
//
// The payloads are resolved before the commit, with the ctx of the request: what
// they read of the cache includes what the request staged, except for searches,
// see cache.UnitOfWork.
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

	uowCtx, uow := cache.StartUnitOfWork(ctx)
	resp := next(uowCtx)
	if resp == nil {
		return nil
	}

	if len(resp.Errors) == 0 {
		err := uow.Commit(ctx)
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
