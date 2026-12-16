package models

import (
	"context"
	"sync"
	"time"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

// BugWrapper is an interface used by the GraphQL resolvers to handle a bug.
// Depending on the situation, a Bug can already be fully loaded in memory or not.
// This interface is used to wrap either a lazyBug or a loadedBug depending on the situation.
type BugWrapper interface {
	Id() entity.Id
	LastEdit() time.Time
	Status() common.Status
	Title() string
	Comments(ctx context.Context) ([]bug.Comment, error)
	Labels() []common.Label
	Author(ctx context.Context) (IdentityWrapper, error)
	Actors(ctx context.Context) ([]IdentityWrapper, error)
	Participants(ctx context.Context) ([]IdentityWrapper, error)
	CreatedAt() time.Time
	Timeline(ctx context.Context) ([]bug.TimelineItem, error)
	Operations(ctx context.Context) ([]dag.Operation, error)
	// Assignees returns the ids of the assignees of the bug, sorted.
	Assignees() []entity.Id
	// Dependencies returns the ids of the dependencies of the bug, sorted.
	Dependencies() []entity.Id

	// Repo is the repository the bug comes from, see the package documentation.
	Repo() *cache.RepoCache

	// IsAuthored is a sign-post method for gqlgen, to mark compliance to an interface.
	IsAuthored()
	// IsEntity is a sign post-method for gqlgen, to mark compliance to an interface.
	IsEntity()
}

var _ BugWrapper = &lazyBug{}

// lazyBug is a lazy-loading wrapper that fetches data from the cache (BugExcerpt) in priority,
// and load the complete bug and snapshot only when necessary.
type lazyBug struct {
	cache   *cache.RepoCache
	excerpt *cache.BugExcerpt

	mu   sync.Mutex
	snap *bug.Snapshot
}

func NewLazyBug(cache *cache.RepoCache, excerpt *cache.BugExcerpt) *lazyBug {
	return &lazyBug{
		cache:   cache,
		excerpt: excerpt,
	}
}

func (lb *lazyBug) load(ctx context.Context) error {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	if lb.snap != nil {
		return nil
	}

	snap, err := lb.cache.Bugs().ResolveSnapshot(ctx, lb.excerpt.Id())
	if err != nil {
		return err
	}

	lb.snap = snap
	return nil
}

func (lb *lazyBug) identity(ctx context.Context, id entity.Id) (IdentityWrapper, error) {
	i, err := lb.cache.Identities().ResolveExcerpt(ctx, id)
	if err != nil {
		return nil, err
	}
	return &lazyIdentity{cache: lb.cache, excerpt: i}, nil
}

func (lb *lazyBug) Id() entity.Id {
	return lb.excerpt.Id()
}

func (lb *lazyBug) LastEdit() time.Time {
	return lb.excerpt.EditTime()
}

func (lb *lazyBug) Status() common.Status {
	return lb.excerpt.Status
}

func (lb *lazyBug) Title() string {
	return lb.excerpt.Title
}

func (lb *lazyBug) Comments(ctx context.Context) ([]bug.Comment, error) {
	err := lb.load(ctx)
	if err != nil {
		return nil, err
	}
	return lb.snap.Comments, nil
}

func (lb *lazyBug) Labels() []common.Label {
	return lb.excerpt.Labels
}

func (lb *lazyBug) Author(ctx context.Context) (IdentityWrapper, error) {
	return lb.identity(ctx, lb.excerpt.AuthorId)
}

func (lb *lazyBug) Actors(ctx context.Context) ([]IdentityWrapper, error) {
	result := make([]IdentityWrapper, len(lb.excerpt.Actors))
	for i, actorId := range lb.excerpt.Actors {
		actor, err := lb.identity(ctx, actorId)
		if err != nil {
			return nil, err
		}
		result[i] = actor
	}
	return result, nil
}

func (lb *lazyBug) Participants(ctx context.Context) ([]IdentityWrapper, error) {
	result := make([]IdentityWrapper, len(lb.excerpt.Participants))
	for i, participantId := range lb.excerpt.Participants {
		participant, err := lb.identity(ctx, participantId)
		if err != nil {
			return nil, err
		}
		result[i] = participant
	}
	return result, nil
}

func (lb *lazyBug) CreatedAt() time.Time {
	return lb.excerpt.CreateTime()
}

func (lb *lazyBug) Timeline(ctx context.Context) ([]bug.TimelineItem, error) {
	err := lb.load(ctx)
	if err != nil {
		return nil, err
	}
	return lb.snap.Timeline, nil
}

func (lb *lazyBug) Operations(ctx context.Context) ([]dag.Operation, error) {
	err := lb.load(ctx)
	if err != nil {
		return nil, err
	}
	return lb.snap.Operations, nil
}

func (lb *lazyBug) Assignees() []entity.Id {
	return lb.excerpt.Assignees
}

func (lb *lazyBug) Dependencies() []entity.Id {
	return lb.excerpt.Dependencies
}

func (lb *lazyBug) Repo() *cache.RepoCache {
	return lb.cache
}

// IsAuthored is a sign-post method for gqlgen, to mark compliance to an interface.
func (lb *lazyBug) IsAuthored() {}

// IsEntity is a sign post-method for gqlgen, to mark compliance to an interface.
func (lb *lazyBug) IsEntity() {}

var _ BugWrapper = &loadedBug{}

type loadedBug struct {
	*bug.Snapshot
	repo *cache.RepoCache
}

// NewLoadedBug wraps the snapshot of a bug of repo.
func NewLoadedBug(repo *cache.RepoCache, snap *bug.Snapshot) *loadedBug {
	return &loadedBug{Snapshot: snap, repo: repo}
}

func (l *loadedBug) LastEdit() time.Time {
	return l.Snapshot.EditTime()
}

func (l *loadedBug) Status() common.Status {
	return l.Snapshot.Status
}

func (l *loadedBug) Title() string {
	return l.Snapshot.Title
}

func (l *loadedBug) Comments(ctx context.Context) ([]bug.Comment, error) {
	return l.Snapshot.Comments, nil
}

func (l *loadedBug) Labels() []common.Label {
	return l.Snapshot.Labels
}

func (l *loadedBug) Author(context.Context) (IdentityWrapper, error) {
	return NewLoadedIdentity(l.Snapshot.Author), nil
}

func (l *loadedBug) Actors(context.Context) ([]IdentityWrapper, error) {
	res := make([]IdentityWrapper, len(l.Snapshot.Actors))
	for i, actor := range l.Snapshot.Actors {
		res[i] = NewLoadedIdentity(actor)
	}
	return res, nil
}

func (l *loadedBug) Participants(context.Context) ([]IdentityWrapper, error) {
	res := make([]IdentityWrapper, len(l.Snapshot.Participants))
	for i, participant := range l.Snapshot.Participants {
		res[i] = NewLoadedIdentity(participant)
	}
	return res, nil
}

func (l *loadedBug) CreatedAt() time.Time {
	return l.Snapshot.CreateTime
}

func (l *loadedBug) Timeline(ctx context.Context) ([]bug.TimelineItem, error) {
	return l.Snapshot.Timeline, nil
}

func (l *loadedBug) Operations(ctx context.Context) ([]dag.Operation, error) {
	return l.Snapshot.Operations, nil
}

func (l *loadedBug) Assignees() []entity.Id {
	return l.Snapshot.Assignees
}

func (l *loadedBug) Dependencies() []entity.Id {
	return l.Snapshot.Dependencies
}

func (l *loadedBug) Repo() *cache.RepoCache {
	return l.repo
}

// IsAuthored is a sign-post method for gqlgen, to mark compliance to an interface.
func (l *loadedBug) IsAuthored() {}

// IsEntity is a sign post-method for gqlgen, to mark compliance to an interface.
func (l *loadedBug) IsEntity() {}
