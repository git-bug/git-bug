package resolvers

import (
	"context"
	"time"

	"github.com/git-bug/git-bug/api/auth"
	"github.com/git-bug/git-bug/api/graphql/graph"
	"github.com/git-bug/git-bug/api/graphql/models"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/util/text"
)

var _ graph.MutationResolver = &mutationResolver{}

type mutationResolver struct {
	cache *cache.MultiRepoCache
}

func (r mutationResolver) getRepo(ref *string) (*cache.RepoCache, error) {
	if ref != nil {
		return r.cache.ResolveRepo(*ref)
	}

	_, repo, err := r.cache.DefaultRepo()
	return repo, err
}

func (r mutationResolver) getBug(ctx context.Context, repoRef *string, bugPrefix string) (*cache.RepoCache, *cache.BugCache, error) {
	repo, err := r.getRepo(repoRef)
	if err != nil {
		return nil, nil, err
	}

	b, err := repo.Bugs().ResolvePrefix(ctx, bugPrefix)
	if err != nil {
		return nil, nil, err
	}
	return repo, b, nil
}

func (r mutationResolver) BugCreate(ctx context.Context, input models.BugCreateInput) (*models.BugCreatePayload, error) {
	repo, err := r.getRepo(input.RepoRef)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	b, op, err := repo.Bugs().NewRaw(ctx, author,
		time.Now().Unix(),
		text.CleanupOneLine(input.Title),
		text.Cleanup(input.Message),
		input.Files,
		nil)
	if err != nil {
		return nil, err
	}

	return &models.BugCreatePayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BugAddComment(ctx context.Context, input models.BugAddCommentInput) (*models.BugAddCommentPayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	_, op, err := b.AddCommentRaw(author,
		time.Now().Unix(),
		text.Cleanup(input.Message),
		input.Files,
		nil)
	if err != nil {
		return nil, err
	}

	return &models.BugAddCommentPayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BugAddCommentAndClose(ctx context.Context, input models.BugAddCommentAndCloseInput) (*models.BugAddCommentAndClosePayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	_, opAddComment, err := b.AddCommentRaw(author,
		time.Now().Unix(),
		text.Cleanup(input.Message),
		input.Files,
		nil)
	if err != nil {
		return nil, err
	}

	opClose, err := b.CloseRaw(author, time.Now().Unix(), nil)
	if err != nil {
		return nil, err
	}

	return &models.BugAddCommentAndClosePayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		CommentOperation: opAddComment,
		StatusOperation:  opClose,
	}, nil
}

func (r mutationResolver) BugAddCommentAndReopen(ctx context.Context, input models.BugAddCommentAndReopenInput) (*models.BugAddCommentAndReopenPayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	_, opAddComment, err := b.AddCommentRaw(author,
		time.Now().Unix(),
		text.Cleanup(input.Message),
		input.Files,
		nil)
	if err != nil {
		return nil, err
	}

	opReopen, err := b.OpenRaw(author, time.Now().Unix(), nil)
	if err != nil {
		return nil, err
	}

	return &models.BugAddCommentAndReopenPayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		CommentOperation: opAddComment,
		StatusOperation:  opReopen,
	}, nil
}

func (r mutationResolver) BugEditComment(ctx context.Context, input models.BugEditCommentInput) (*models.BugEditCommentPayload, error) {
	repo, err := r.getRepo(input.RepoRef)
	if err != nil {
		return nil, err
	}

	b, target, err := repo.Bugs().ResolveComment(ctx, input.TargetPrefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	op, err := b.EditCommentRaw(
		author,
		time.Now().Unix(),
		target,
		text.Cleanup(input.Message),
		nil,
	)
	if err != nil {
		return nil, err
	}

	return &models.BugEditCommentPayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BugChangeLabels(ctx context.Context, input models.BugChangeLabelInput) (*models.BugChangeLabelPayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	results, op, err := b.ChangeLabelsRaw(
		author,
		time.Now().Unix(),
		text.CleanupOneLineArray(input.Added),
		text.CleanupOneLineArray(input.Removed),
		nil,
	)
	if err != nil {
		return nil, err
	}

	return &models.BugChangeLabelPayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
		Results:          pointers(results),
	}, nil
}

func (r mutationResolver) BugStatusOpen(ctx context.Context, input models.BugStatusOpenInput) (*models.BugStatusOpenPayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	op, err := b.OpenRaw(author, time.Now().Unix(), nil)
	if err != nil {
		return nil, err
	}

	return &models.BugStatusOpenPayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BugStatusClose(ctx context.Context, input models.BugStatusCloseInput) (*models.BugStatusClosePayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	op, err := b.CloseRaw(author, time.Now().Unix(), nil)
	if err != nil {
		return nil, err
	}

	return &models.BugStatusClosePayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BugSetTitle(ctx context.Context, input models.BugSetTitleInput) (*models.BugSetTitlePayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	op, err := b.SetTitleRaw(
		author,
		time.Now().Unix(),
		text.CleanupOneLine(input.Title),
		nil,
	)
	if err != nil {
		return nil, err
	}

	return &models.BugSetTitlePayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
	}, nil
}

func (r mutationResolver) BugChangeAssignees(ctx context.Context, input models.BugChangeAssigneesInput) (*models.BugChangeAssigneesPayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	inRepo := func(prefix string) (entity.Id, error) {
		excerpt, err := repo.Identities().ResolveExcerptPrefix(ctx, prefix)
		if err != nil {
			return "", err
		}
		return excerpt.Id(), nil
	}
	added, err := resolvePrefixes(input.Added, inRepo)
	if err != nil {
		return nil, err
	}
	removed, err := resolvePrefixes(input.Removed, resolveAmong(b.Snapshot().Assignees, identity.Typename, inRepo))
	if err != nil {
		return nil, err
	}

	results, op, err := b.ChangeAssigneesRaw(author, time.Now().Unix(), added, removed, nil)
	if err != nil {
		return nil, err
	}

	return &models.BugChangeAssigneesPayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
		Results:          pointers(results),
	}, nil
}

func (r mutationResolver) BugChangeDependencies(ctx context.Context, input models.BugChangeDependenciesInput) (*models.BugChangeDependenciesPayload, error) {
	repo, b, err := r.getBug(ctx, input.RepoRef, input.Prefix)
	if err != nil {
		return nil, err
	}

	author, err := auth.UserFromCtx(ctx, repo)
	if err != nil {
		return nil, err
	}

	inRepo := func(prefix string) (entity.Id, error) {
		excerpt, err := repo.Bugs().ResolveExcerptPrefix(ctx, prefix)
		if err != nil {
			return "", err
		}
		return excerpt.Id(), nil
	}
	added, err := resolvePrefixes(input.Added, inRepo)
	if err != nil {
		return nil, err
	}
	removed, err := resolvePrefixes(input.Removed, resolveAmong(b.Snapshot().Dependencies, bug.Typename, inRepo))
	if err != nil {
		return nil, err
	}

	results, op, err := b.ChangeDependenciesRaw(author, time.Now().Unix(), added, removed, nil)
	if err != nil {
		return nil, err
	}

	return &models.BugChangeDependenciesPayload{
		ClientMutationID: input.ClientMutationID,
		Bug:              models.NewLoadedBug(repo, b.Snapshot()),
		Operation:        op,
		Results:          pointers(results),
	}, nil
}

// resolvePrefixes resolves each prefix with resolve, in order.
func resolvePrefixes(prefixes []string, resolve func(prefix string) (entity.Id, error)) ([]entity.Id, error) {
	ids := make([]entity.Id, len(prefixes))
	for i, prefix := range prefixes {
		id, err := resolve(prefix)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

// resolveAmong resolves a prefix among ids first, for one that isn't in the
// repository to be found too, then with resolve. The ids are those of entities of
// the given type.
func resolveAmong(ids []entity.Id, typename string, resolve func(prefix string) (entity.Id, error)) func(prefix string) (entity.Id, error) {
	return func(prefix string) (entity.Id, error) {
		var matching []entity.Id
		for _, id := range ids {
			if id.HasPrefix(prefix) {
				matching = append(matching, id)
			}
		}
		switch len(matching) {
		case 0:
			return resolve(prefix)
		case 1:
			return matching[0], nil
		default:
			return "", entity.NewErrMultipleMatch(typename, matching)
		}
	}
}

// pointers returns pointers to the elements of s, as the models hold the elements
// of a list of objects.
func pointers[T any](s []T) []*T {
	res := make([]*T, len(s))
	for i := range s {
		res[i] = &s[i]
	}
	return res
}
