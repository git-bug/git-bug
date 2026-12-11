package cache

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entities/config"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/query"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/lamport"
)

// sharedBug is the single loaded copy of a bug, see sharedEntity. It is compiled
// with the repository config, see judgedBug, and compiled again when the config
// changes.
type sharedBug = sharedEntity[*bug.Snapshot, bug.Operation]

func newSharedBug(b *bug.Bug, cfg func() *config.Snapshot) *sharedBug {
	return &sharedBug{
		Tracked: judgedBug{Bug: b, config: cfg},
		depends: func() any { return cfg() },
	}
}

// judgedBug is a bug whose operations are judged by the repository config, see
// bug.Bug.CompileWith.
type judgedBug struct {
	*bug.Bug
	config func() *config.Snapshot
}

func (b judgedBug) Compile() *bug.Snapshot {
	return b.CompileWith(b.config())
}

// configEra returns the id of the era of the config cfg judging a bug of edit
// time editTime, see config.Snapshot.EraId: the snapshot of the bug only changes
// with it.
func configEra(cfg *config.Snapshot, editTime lamport.Time) string {
	return cfg.EraId(dag.EditClock(bug.Namespace), editTime)
}

type RepoCacheBug struct {
	*SubCache[*sharedBug, *BugExcerpt, *BugCache]

	// config returns the latest repository config, which judges the bugs
	config func() *config.Snapshot
}

// NewRepoCacheBug returns the subcache of the bugs, judged by the repository
// config that cfg returns, see judgedBug. After the config changed, the next
// sync of every bug rebuilds those it judges differently, see configEra.
func NewRepoCacheBug(repo repository.Repo,
	resolvers func() entity.Resolvers,
	getUserIdentity getUserIdentityFunc,
	cfg func() *config.Snapshot) *RepoCacheBug {

	makeView := func(shared *sharedBug, onCommit func()) *BugCache {
		return newBugCache(shared, repo, resolvers, getUserIdentity, onCommit)
	}

	makeExcerpt := func(b *sharedBug) *BugExcerpt {
		return newBugExcerpt(b.Compile(), b.CreateLamportTime(), b.EditLamportTime())
	}
	// the view compiles what it staged on top of the committed state
	makeViewExcerpt := func(b *BugCache) *BugExcerpt {
		return newBugExcerpt(b.Compile(), b.CreateLamportTime(), b.EditLamportTime())
	}

	makeIndexData := func(b *sharedBug) []string {
		snap := b.Compile()
		var res []string
		for _, comment := range snap.Comments {
			res = append(res, comment.Message)
		}
		res = append(res, snap.Title)
		return res
	}

	actions := Actions[*sharedBug]{
		ListHeads:   bug.ListHeads,
		Head:        bug.Head,
		IdsFromKeys: bug.IdsFromKeys,
		ReadWithResolver: func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, id entity.Id) (*sharedBug, error) {
			b, err := bug.ReadWithResolver(ctx, repo, resolvers, id)
			if err != nil {
				return nil, err
			}
			return newSharedBug(b, cfg), nil
		},
		Refresh: func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, shared *sharedBug) (*sharedBug, error) {
			return shared, shared.Repair(ctx, repo, resolvers)
		},
		Remove:       bug.Remove,
		RemoveAll:    bug.RemoveAll,
		MergeAll:     bug.MergeAll,
		EnsureClocks: bug.EnsureClocks,
	}

	// judged by another era of the config than when it was built
	stale := func(excerpt *BugExcerpt) bool {
		return excerpt.ConfigEra != configEra(cfg(), excerpt.EditLamportTime)
	}

	sc := NewSubCache[*sharedBug, *BugExcerpt, *BugCache](
		repo, resolvers, getUserIdentity,
		makeView, makeExcerpt, makeViewExcerpt, makeIndexData, stale, actions,
		bug.Typename, bug.Namespace,
		formatVersion, defaultMaxLoadedBugs,
	)

	return &RepoCacheBug{SubCache: sc, config: cfg}
}

// ResolveSnapshot returns the state of the bug matching the exact given id, to
// read it. Within a unit of work holding a view of the bug, it is the state of
// that view, see UnitOfWork; reading doesn't add the bug to the unit of work, only
// Resolve does, to change it. The snapshot is shared and must not be modified.
func (c *RepoCacheBug) ResolveSnapshot(ctx context.Context, id entity.Id) (*bug.Snapshot, error) {
	if view, ok := c.heldView(ctx, id); ok {
		return view.Snapshot(), nil
	}
	shared, err := c.loaded(ctx, id)
	if err != nil {
		return nil, err
	}
	return shared.Compile(), nil
}

// ResolveBugCreateMetadata retrieve a bug that has the exact given metadata on
// its Create operation, that is, the first operation. It fails if multiple bugs
// match.
func (c *RepoCacheBug) ResolveBugCreateMetadata(ctx context.Context, key string, value string) (*BugCache, error) {
	return c.ResolveMatcher(ctx, func(excerpt *BugExcerpt) bool {
		return excerpt.CreateMetadata[key] == value
	})
}

// ResolveComment search for a Bug/Comment combination matching the merged
// bug/comment Id prefix. Returns the Bug containing the Comment and the Comment's
// Id.
func (c *RepoCacheBug) ResolveComment(ctx context.Context, prefix string) (*BugCache, entity.CombinedId, error) {
	bugPrefix, _ := entity.SeparateIds(prefix)
	bugCandidate := make([]entity.Id, 0, 5)

	// build a list of possible matching bugs
	c.eachExcerpt(ctx, func(excerpt *BugExcerpt) {
		if excerpt.Id().HasPrefix(bugPrefix) {
			bugCandidate = append(bugCandidate, excerpt.Id())
		}
	})

	matchingBugIds := make([]entity.Id, 0, 5)
	matchingCommentId := entity.UnsetCombinedId

	// search for matching comments
	// searching every bug candidate allow for some collision with the bug prefix only,
	// before being refined with the full comment prefix
	for _, bugId := range bugCandidate {
		snap, err := c.ResolveSnapshot(ctx, bugId)
		if err != nil {
			return nil, entity.UnsetCombinedId, err
		}

		for _, comment := range snap.Comments {
			if comment.CombinedId().HasPrefix(prefix) {
				matchingBugIds = append(matchingBugIds, bugId)
				matchingCommentId = comment.CombinedId()
			}
		}
	}

	if len(matchingBugIds) > 1 {
		return nil, entity.UnsetCombinedId, entity.NewErrMultipleMatch("bug/comment", matchingBugIds)
	} else if len(matchingBugIds) == 0 {
		return nil, entity.UnsetCombinedId, errors.New("comment doesn't exist")
	}

	// the candidates are only read: the bug holding the comment is the one to
	// change
	b, err := c.Resolve(ctx, matchingBugIds[0])
	if err != nil {
		return nil, entity.UnsetCombinedId, err
	}
	return b, matchingCommentId, nil
}

// Query return the id of all Bug matching the given Query. It works on the
// committed state, even within a unit of work: the search index has nothing else.
func (c *RepoCacheBug) Query(ctx context.Context, q *query.Query) ([]entity.Id, error) {
	if q == nil {
		return c.AllIds(), nil
	}

	matcher := compileMatcher(q.Filters)

	// The search and the filters run without muMaps, which a slow search
	// would hold for as long: a sync waiting for it would then hold back every
	// reader. Only the excerpts are taken under it; they are replaced, never
	// changed, so they can be read after.
	var hits []string
	if q.Search != nil {
		index, err := c.repo.GetIndex(c.namespace, c.version)
		if err != nil {
			return nil, err
		}

		hits, err = index.Search(ctx, q.Search)
		if err != nil {
			return nil, err
		}
	}

	var found []*BugExcerpt
	c.muMaps.RLock()
	if q.Search != nil {
		for _, hit := range hits {
			// the index can be ahead of the excerpts, see SubCache.syncEntitiesLocked
			if excerpt, ok := c.excerpts[entity.Id(hit)]; ok {
				found = append(found, excerpt)
			}
		}
	} else {
		found = slices.Collect(maps.Values(c.excerpts))
	}
	c.muMaps.RUnlock()

	var filtered []*BugExcerpt
	for _, excerpt := range found {
		if matcher.Match(ctx, excerpt, c.resolvers()) {
			filtered = append(filtered, excerpt)
		}
	}

	var sorter sort.Interface

	switch q.OrderBy {
	case query.OrderById:
		sorter = BugsById(filtered)
	case query.OrderByCreation:
		sorter = BugsByCreationTime(filtered)
	case query.OrderByEdit:
		sorter = BugsByEditTime(filtered)
	default:
		return nil, errors.New("missing sort type")
	}

	switch q.OrderDirection {
	case query.OrderAscending:
		// Nothing to do
	case query.OrderDescending:
		sorter = sort.Reverse(sorter)
	default:
		return nil, errors.New("missing sort direction")
	}

	sort.Sort(sorter)

	result := make([]entity.Id, len(filtered))

	for i, val := range filtered {
		result[i] = val.Id()
	}

	return result, nil
}

// ValidLabels returns the labels that may be added to a bug, sorted: the labels
// the config allows if it restricts them, otherwise the known labels, see
// KnownLabels.
func (c *RepoCacheBug) ValidLabels() []common.Label {
	if allowed := c.config().Labels.AllowedNames(); len(allowed) > 0 {
		return allowed
	}
	return c.KnownLabels()
}

// KnownLabels returns the labels bugs can be searched by, sorted: those used
// by a bug, and those the config defines or allows. A bug keeps a label the
// config no longer allows, so it may have labels that aren't valid, see
// ValidLabels.
func (c *RepoCacheBug) KnownLabels() []common.Label {
	labels := c.config().Labels

	set := map[common.Label]struct{}{}
	for _, l := range labels.Names() {
		set[l] = struct{}{}
	}
	for _, l := range labels.AllowedNames() {
		set[l] = struct{}{}
	}

	c.muMaps.RLock()
	for _, excerpt := range c.excerpts {
		for _, l := range excerpt.Labels {
			set[l] = struct{}{}
		}
	}
	c.muMaps.RUnlock()

	return slices.Sorted(maps.Keys(set))
}

// Dependents returns the ids of the bugs that have the given bug as a
// dependency, sorted. The given bug doesn't have to be in the repository.
// Within a unit of work, it sees the views of the unit of work, see UnitOfWork.
func (c *RepoCacheBug) Dependents(ctx context.Context, id entity.Id) []entity.Id {
	var res []entity.Id
	c.eachExcerpt(ctx, func(excerpt *BugExcerpt) {
		if slices.Contains(excerpt.Dependencies, id) {
			res = append(res, excerpt.Id())
		}
	})
	slices.Sort(res)
	return res
}

// Ready returns whether a bug is ready: open, with all its dependencies closed.
// A dependency that isn't in the repository isn't known to be closed, so a bug
// that has one isn't ready. Within a unit of work, it sees the views of the unit
// of work, see UnitOfWork.
func (c *RepoCacheBug) Ready(ctx context.Context, id entity.Id) (bool, error) {
	// the committed excerpts are read in one go, for the bug and its dependencies
	// to come from the same state
	held := c.heldExcerpts(ctx)
	c.muMaps.RLock()
	defer c.muMaps.RUnlock()

	excerptOf := func(id entity.Id) (*BugExcerpt, bool) {
		if excerpt, ok := held[id]; ok {
			return excerpt, true
		}
		excerpt, ok := c.excerpts[id]
		return excerpt, ok
	}

	excerpt, ok := excerptOf(id)
	if !ok {
		return false, entity.NewErrNotFound(c.typename)
	}
	if excerpt.Status != common.OpenStatus {
		return false, nil
	}
	for _, dependency := range excerpt.Dependencies {
		d, ok := excerptOf(dependency)
		if !ok || d.Status != common.ClosedStatus {
			return false, nil
		}
	}
	return true, nil
}

// New create a new bug
// The creation is staged, like any operation: Commit writes the new bug in the
// repository.
func (c *RepoCacheBug) New(ctx context.Context, title string, message string) (*BugCache, *bug.CreateOperation, error) {
	return c.NewWithFiles(ctx, title, message, nil)
}

// NewWithFiles create a new bug with attached files for the message
// The creation is staged, like any operation: Commit writes the new bug in the
// repository.
func (c *RepoCacheBug) NewWithFiles(ctx context.Context, title string, message string, files []repository.Hash) (*BugCache, *bug.CreateOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, nil, err
	}

	return c.NewRaw(ctx, author, time.Now().Unix(), title, message, files, nil)
}

// NewRaw create a new bug with attached files for the message, as
// well as metadata for the Create operation.
// The creation is staged, like any operation: Commit writes the new bug in the
// repository. Until then, the bug is only known to the returned view, or within a
// unit of work, to the unit of work, which it joins, see UnitOfWork.
func (c *RepoCacheBug) NewRaw(ctx context.Context, author identity.Interface, unixTime int64, title string, message string, files []repository.Hash, metadata map[string]string) (*BugCache, *bug.CreateOperation, error) {
	op := bug.NewCreateOp(author, unixTime, title, message, files)
	for key, val := range metadata {
		op.SetMetadata(key, val)
	}
	if err := op.Validate(); err != nil {
		return nil, nil, err
	}

	cached := c.newView(newSharedBug(bug.NewBug(), c.config))
	cached.Append(op)
	return c.join(ctx, cached), op, nil
}
