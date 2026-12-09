package cache

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/util"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/config"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/misc/random_bugs"
	"github.com/git-bug/git-bug/query"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/repository/repotest"
	"github.com/git-bug/git-bug/util/lamport"
)

type observerEvent struct {
	typename string
	id       entity.Id
}

var _ Observer = &observer{}

type observer struct {
	created []observerEvent
	updated []observerEvent
	removed []observerEvent
}

func (o *observer) EntityEvent(event EntityEventType, _ string, typename string, id entity.Id) {
	switch event {
	case EntityEventCreated:
		o.created = append(o.created, observerEvent{typename, id})
	case EntityEventUpdated:
		o.updated = append(o.updated, observerEvent{typename, id})
	case EntityEventRemoved:
		o.removed = append(o.removed, observerEvent{typename, id})
	}
}

func TestCache(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)

	indexCount := func(t testing.TB, name string) uint64 {
		t.Helper()
		idx, err := repo.GetIndex(name, formatVersion)
		require.NoError(t, err)
		builtFrom, err := idx.AllBuiltFrom(t.Context())
		require.NoError(t, err)
		return uint64(len(builtFrom))
	}
	assertOberserverEvent := func(obs observer, created, updated, removed int) {
		t.Helper()
		require.Len(t, obs.created, created)
		require.Len(t, obs.updated, updated)
		require.Len(t, obs.removed, removed)
	}

	cache := openTestRepoCache(t, repo)

	var obsIdentity, obsBug observer
	require.NoError(t, cache.registerObserver("repotest", identity.Typename, &obsIdentity))
	require.NoError(t, cache.registerObserver("repotest", bug.Typename, &obsBug))

	// Create, set and get user identity
	iden1, err := cache.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	assertOberserverEvent(obsIdentity, 1, 0, 0)
	assertOberserverEvent(obsBug, 0, 0, 0)
	err = cache.SetUserIdentity(t.Context(), iden1)
	require.NoError(t, err)
	userIden, err := cache.GetUserIdentity(t.Context())
	require.NoError(t, err)
	require.Equal(t, iden1.Id(), userIden.Id())

	// it's possible to create two identical identities
	iden2, err := cache.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	assertOberserverEvent(obsIdentity, 2, 0, 0)
	assertOberserverEvent(obsBug, 0, 0, 0)

	// Two identical identities yield a different id
	require.NotEqual(t, iden1.Id(), iden2.Id())

	// There are now two identities in the cache
	require.Len(t, cache.Identities().AllIds(), 2)
	require.Len(t, cache.identities.excerpts, 2)
	require.Len(t, cache.identities.cached, 2)
	require.Equal(t, uint64(2), indexCount(t, identity.Namespace))
	require.Equal(t, uint64(0), indexCount(t, bug.Namespace))

	// Create a bug
	bug1, _, err := cache.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, bug1.Commit(t.Context()))
	assertOberserverEvent(obsIdentity, 2, 0, 0)
	assertOberserverEvent(obsBug, 1, 0, 0)

	// It's possible to create two identical bugs
	bug2, _, err := cache.Bugs().New(t.Context(), "title", "marker")
	require.NoError(t, err)
	require.NoError(t, bug2.Commit(t.Context()))
	assertOberserverEvent(obsIdentity, 2, 0, 0)
	assertOberserverEvent(obsBug, 2, 0, 0)

	// two identical bugs yield a different id
	require.NotEqual(t, bug1.Id(), bug2.Id())

	// There is now two bugs in the cache
	require.Len(t, cache.Bugs().AllIds(), 2)
	require.Len(t, cache.bugs.excerpts, 2)
	require.Len(t, cache.bugs.cached, 2)
	require.Equal(t, uint64(2), indexCount(t, identity.Namespace))
	require.Equal(t, uint64(2), indexCount(t, bug.Namespace))

	// Resolving
	_, err = cache.Identities().Resolve(t.Context(), iden1.Id())
	require.NoError(t, err)
	_, err = cache.Identities().ResolveExcerpt(t.Context(), iden1.Id())
	require.NoError(t, err)
	_, err = cache.Identities().ResolvePrefix(t.Context(), iden1.Id().String()[:10])
	require.NoError(t, err)

	_, err = cache.Bugs().Resolve(t.Context(), bug1.Id())
	require.NoError(t, err)
	_, err = cache.Bugs().ResolveExcerpt(t.Context(), bug1.Id())
	require.NoError(t, err)
	_, err = cache.Bugs().ResolvePrefix(t.Context(), bug1.Id().String()[:10])
	require.NoError(t, err)

	// Querying
	q, err := query.Parse("status:open author:descartes sort:edit-asc")
	require.NoError(t, err)
	res, err := cache.Bugs().Query(t.Context(), q)
	require.NoError(t, err)
	require.Len(t, res, 2)

	q, err = query.Parse("status:open marker") // full-text search
	require.NoError(t, err)
	res, err = cache.Bugs().Query(t.Context(), q)
	require.NoError(t, err)
	require.Len(t, res, 1)

	// Updating, only committed changes are visible
	_, _, err = bug1.AddComment(t.Context(), "new comment")
	require.NoError(t, err)
	assertOberserverEvent(obsIdentity, 2, 0, 0)
	assertOberserverEvent(obsBug, 2, 0, 0)
	require.Equal(t, 1, lenComments(t, cache, bug1.Id()))
	require.NoError(t, bug1.Commit(t.Context()))
	assertOberserverEvent(obsIdentity, 2, 0, 0)
	assertOberserverEvent(obsBug, 2, 1, 0)
	require.Equal(t, 2, lenComments(t, cache, bug1.Id()))

	// Close
	require.NoError(t, cache.Close())
	require.Empty(t, cache.bugs.cached)
	require.Empty(t, cache.bugs.excerpts)
	require.Empty(t, cache.identities.cached)
	require.Empty(t, cache.identities.excerpts)

	// Reload, only the excerpts are loaded
	cache = openTestRepoCache(t, repo)
	require.NoError(t, cache.registerObserver("repotest", identity.Typename, &obsIdentity))
	require.NoError(t, cache.registerObserver("repotest", bug.Typename, &obsBug))

	require.Len(t, cache.bugs.cached, 0)
	require.Len(t, cache.bugs.excerpts, 2)
	require.Len(t, cache.identities.cached, 0)
	require.Len(t, cache.identities.excerpts, 2)
	require.Equal(t, uint64(2), indexCount(t, identity.Namespace))
	require.Equal(t, uint64(2), indexCount(t, bug.Namespace))

	// Resolving load from the disk
	_, err = cache.Identities().Resolve(t.Context(), iden1.Id())
	require.NoError(t, err)
	_, err = cache.Identities().ResolveExcerpt(t.Context(), iden1.Id())
	require.NoError(t, err)
	_, err = cache.Identities().ResolvePrefix(t.Context(), iden1.Id().String()[:10])
	require.NoError(t, err)

	_, err = cache.Bugs().Resolve(t.Context(), bug1.Id())
	require.NoError(t, err)
	_, err = cache.Bugs().ResolveExcerpt(t.Context(), bug1.Id())
	require.NoError(t, err)
	_, err = cache.Bugs().ResolvePrefix(t.Context(), bug1.Id().String()[:10])
	require.NoError(t, err)

	require.Len(t, cache.bugs.cached, 1)
	require.Len(t, cache.bugs.excerpts, 2)
	require.Len(t, cache.identities.cached, 1)
	require.Len(t, cache.identities.excerpts, 2)
	require.Equal(t, uint64(2), indexCount(t, identity.Namespace))
	require.Equal(t, uint64(2), indexCount(t, bug.Namespace))

	// Remove + RemoveAll
	err = cache.Identities().Remove(t.Context(), iden1.Id().String()[:10])
	require.NoError(t, err)
	assertOberserverEvent(obsIdentity, 2, 0, 1)
	assertOberserverEvent(obsBug, 2, 1, 0)
	err = cache.Bugs().Remove(t.Context(), bug1.Id().String()[:10])
	require.NoError(t, err)
	assertOberserverEvent(obsIdentity, 2, 0, 1)
	assertOberserverEvent(obsBug, 2, 1, 1)
	require.Len(t, cache.bugs.cached, 0)
	require.Len(t, cache.bugs.excerpts, 1)
	require.Len(t, cache.identities.cached, 0)
	require.Len(t, cache.identities.excerpts, 1)
	require.Equal(t, uint64(1), indexCount(t, identity.Namespace))
	require.Equal(t, uint64(1), indexCount(t, bug.Namespace))

	_, err = cache.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	assertOberserverEvent(obsIdentity, 3, 0, 1)
	assertOberserverEvent(obsBug, 2, 1, 1)
	created, _, err := cache.Bugs().NewRaw(t.Context(), iden2, time.Now().Unix(), "title", "message", nil, nil)
	require.NoError(t, err)
	require.NoError(t, created.Commit(t.Context()))
	assertOberserverEvent(obsIdentity, 3, 0, 1)
	assertOberserverEvent(obsBug, 3, 1, 1)

	err = cache.RemoveAll(t.Context())
	require.NoError(t, err)
	assertOberserverEvent(obsIdentity, 3, 0, 3)
	assertOberserverEvent(obsBug, 3, 1, 3)
	require.Len(t, cache.bugs.cached, 0)
	require.Len(t, cache.bugs.excerpts, 0)
	require.Len(t, cache.identities.cached, 0)
	require.Len(t, cache.identities.excerpts, 0)
	require.Equal(t, uint64(0), indexCount(t, identity.Namespace))
	require.Equal(t, uint64(0), indexCount(t, bug.Namespace))

	// Close
	require.NoError(t, cache.Close())
	require.Empty(t, cache.bugs.cached)
	require.Empty(t, cache.bugs.excerpts)
	require.Empty(t, cache.identities.cached)
	require.Empty(t, cache.identities.excerpts)
}

func TestCachePushPull(t *testing.T) {
	repoA, repoB, _ := repotest.SetupGoGitReposAndRemote(t)

	cacheA := createTestRepoCacheNoEvents(t, repoA)
	cacheB := createTestRepoCacheNoEvents(t, repoB)

	// Create, set and get user identity
	reneA, err := cacheA.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	err = cacheA.SetUserIdentity(t.Context(), reneA)
	require.NoError(t, err)
	isaacB, err := cacheB.Identities().New(t.Context(), "Isaac Newton", "isaac@newton.uk")
	require.NoError(t, err)
	err = cacheB.SetUserIdentity(t.Context(), isaacB)
	require.NoError(t, err)

	// distribute the identity
	_, err = cacheA.Push(t.Context(), "origin")
	require.NoError(t, err)
	err = cacheB.Pull(t.Context(), "origin")
	require.NoError(t, err)

	// Create a bug in A
	bug1A, _, err := cacheA.Bugs().New(t.Context(), "bug1", "message")
	require.NoError(t, err)
	require.NoError(t, bug1A.Commit(t.Context()))

	// A --> remote --> B
	_, err = cacheA.Push(t.Context(), "origin")
	require.NoError(t, err)

	err = cacheB.Pull(t.Context(), "origin")
	require.NoError(t, err)

	require.Len(t, cacheB.Bugs().AllIds(), 1)

	// a merge doesn't load the bug in memory, as a merge is not a use of it
	require.Empty(t, cacheB.bugs.cached)

	// retrieve and set identity
	reneB, err := cacheB.Identities().Resolve(t.Context(), reneA.Id())
	require.NoError(t, err)

	err = cacheB.SetUserIdentity(t.Context(), reneB)
	require.NoError(t, err)

	// B --> remote --> A
	bug2B, _, err := cacheB.Bugs().New(t.Context(), "bug2", "message")
	require.NoError(t, err)
	require.NoError(t, bug2B.Commit(t.Context()))

	_, err = cacheB.Push(t.Context(), "origin")
	require.NoError(t, err)

	err = cacheA.Pull(t.Context(), "origin")
	require.NoError(t, err)

	require.Len(t, cacheA.Bugs().AllIds(), 2)

	// in A, bug1 is loaded as it was created there, bug2 is not
	require.Len(t, cacheA.bugs.cached, 1)

	// B updates both bugs
	for _, id := range []entity.Id{bug1A.Id(), bug2B.Id()} {
		b, err := cacheB.Bugs().Resolve(t.Context(), id)
		require.NoError(t, err)
		_, _, err = b.AddComment(t.Context(), "comment")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
	}

	_, err = cacheB.Push(t.Context(), "origin")
	require.NoError(t, err)

	err = cacheA.Pull(t.Context(), "origin")
	require.NoError(t, err)

	// the loaded bug1 is replaced with the merged version, so that it's not
	// outdated, and bug2 is still not loaded
	require.Len(t, cacheA.bugs.cached, 1)
	require.Equal(t, 1, cacheA.bugs.lru.Len())

	bug1A, err = cacheA.Bugs().Resolve(t.Context(), bug1A.Id())
	require.NoError(t, err)
	require.Len(t, bug1A.Snapshot().Comments, 2)
}

// searchObserver records the events it receives, and whether the entity could
// already be found by a full-text search for term when the event was received.
type searchObserver struct {
	cache  *RepoCache
	term   string
	events []searchEvent
}

type searchEvent struct {
	event EntityEventType
	id    entity.Id
	found bool
}

func (o *searchObserver) EntityEvent(event EntityEventType, _ string, _ string, id entity.Id) {
	// no require here, as this doesn't run in the test goroutine
	found := false
	q, err := query.Parse(o.term)
	if err == nil {
		res, err := o.cache.Bugs().Query(context.Background(), q)
		found = err == nil && slices.Contains(res, id)
	}
	o.events = append(o.events, searchEvent{event: event, id: id, found: found})
}

// watch resets the recorded events, and sets the term to search for.
func (o *searchObserver) watch(term string) {
	o.term = term
	o.events = nil
}

// Entities created or updated by a merge must be up to date in the excerpts and
// the full-text index by the time observers are notified, the same way as
// entities created or changed locally.
func TestCacheMerge(t *testing.T) {
	repoA, repoB, _ := repotest.SetupGoGitReposAndRemote(t)

	cacheA := createTestRepoCacheNoEvents(t, repoA)
	cacheB := createTestRepoCacheNoEvents(t, repoB)

	reneA, err := cacheA.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	err = cacheA.SetUserIdentity(t.Context(), reneA)
	require.NoError(t, err)

	search := func(t *testing.T, cache *RepoCache, term string) []entity.Id {
		t.Helper()
		q, err := query.Parse(term)
		require.NoError(t, err)
		res, err := cache.Bugs().Query(t.Context(), q)
		require.NoError(t, err)
		return res
	}

	obs := &searchObserver{cache: cacheB}
	require.NoError(t, cacheB.registerObserver("repotest", bug.Typename, obs))

	// A creates a bug holding a unique marker
	bugA, _, err := cacheA.Bugs().New(t.Context(), "title", "markercreate")
	require.NoError(t, err)
	require.NoError(t, bugA.Commit(t.Context()))

	_, err = cacheA.Push(t.Context(), "origin")
	require.NoError(t, err)

	// a bug merged as new is searchable in B, already when observers are notified
	obs.watch("markercreate")
	err = cacheB.Pull(t.Context(), "origin")
	require.NoError(t, err)
	require.Equal(t, []entity.Id{bugA.Id()}, search(t, cacheB, "markercreate"))
	require.Equal(t, []searchEvent{{EntityEventCreated, bugA.Id(), true}}, obs.events)

	// A adds a comment holding a second marker
	_, _, err = bugA.AddComment(t.Context(), "markerupdate")
	require.NoError(t, err)
	err = bugA.Commit(t.Context())
	require.NoError(t, err)

	_, err = cacheA.Push(t.Context(), "origin")
	require.NoError(t, err)

	// the new text of a bug merged as updated is searchable in B, already when
	// observers are notified
	obs.watch("markerupdate")
	err = cacheB.Pull(t.Context(), "origin")
	require.NoError(t, err)
	require.Equal(t, []entity.Id{bugA.Id()}, search(t, cacheB, "markerupdate"))
	require.Equal(t, []searchEvent{{EntityEventUpdated, bugA.Id(), true}}, obs.events)

	// a merge commit requires a user identity in B
	reneB, err := cacheB.Identities().Resolve(t.Context(), reneA.Id())
	require.NoError(t, err)
	err = cacheB.SetUserIdentity(t.Context(), reneB)
	require.NoError(t, err)

	// A comments and closes the bug while B comments, so B needs a merge commit
	_, _, err = bugA.AddComment(t.Context(), "markerremote")
	require.NoError(t, err)
	_, err = bugA.Close(t.Context())
	require.NoError(t, err)
	err = bugA.Commit(t.Context())
	require.NoError(t, err)

	_, err = cacheA.Push(t.Context(), "origin")
	require.NoError(t, err)

	bugB, err := cacheB.Bugs().Resolve(t.Context(), bugA.Id())
	require.NoError(t, err)
	_, _, err = bugB.AddComment(t.Context(), "markerlocal")
	require.NoError(t, err)
	err = bugB.Commit(t.Context())
	require.NoError(t, err)

	// the text of both sides of a merge commit is searchable in B, already when
	// observers are notified
	obs.watch("markerremote")
	err = cacheB.Pull(t.Context(), "origin")
	require.NoError(t, err)
	require.Equal(t, []entity.Id{bugA.Id()}, search(t, cacheB, "markerremote"))
	require.Equal(t, []entity.Id{bugA.Id()}, search(t, cacheB, "markerlocal"))
	require.Equal(t, []searchEvent{{EntityEventUpdated, bugA.Id(), true}}, obs.events)

	// the excerpt holds the merged state as well
	require.Equal(t, []entity.Id{bugA.Id()}, search(t, cacheB, "status:closed"))

	// the merged bug can still be changed in B
	bugB, err = cacheB.Bugs().Resolve(t.Context(), bugA.Id())
	require.NoError(t, err)
	_, _, err = bugB.AddComment(t.Context(), "markeraftermerge")
	require.NoError(t, err)
	err = bugB.Commit(t.Context())
	require.NoError(t, err)

	// the index record matches the excerpts, so the next load won't detect a
	// mismatch and rebuild the cache
	indexCount := func(t *testing.T, name string) uint64 {
		t.Helper()
		idx, err := repoB.GetIndex(name, formatVersion)
		require.NoError(t, err)
		builtFrom, err := idx.AllBuiltFrom(t.Context())
		require.NoError(t, err)
		return uint64(len(builtFrom))
	}
	require.Equal(t, uint64(len(cacheB.Bugs().AllIds())), indexCount(t, bug.Namespace))
	require.Equal(t, uint64(len(cacheB.Identities().AllIds())), indexCount(t, identity.Namespace))
}

// Pulling into a fresh repo must not require a user identity, otherwise it's
// impossible to adopt an identity that only exists on the remote.
// See https://github.com/git-bug/git-bug/issues/1003
func TestCachePullWithoutIdentity(t *testing.T) {
	repoA, repoB, _ := repotest.SetupGoGitReposAndRemote(t)

	cacheA := createTestRepoCacheNoEvents(t, repoA)
	cacheB := createTestRepoCacheNoEvents(t, repoB)

	reneA, err := cacheA.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	err = cacheA.SetUserIdentity(t.Context(), reneA)
	require.NoError(t, err)

	created, _, err := cacheA.Bugs().New(t.Context(), "bug1", "message")
	require.NoError(t, err)
	require.NoError(t, created.Commit(t.Context()))

	_, err = cacheA.Push(t.Context(), "origin")
	require.NoError(t, err)

	// B has no identity set
	_, err = cacheB.GetUserIdentity(t.Context())
	require.ErrorIs(t, err, identity.ErrNoIdentitySet)

	err = cacheB.Pull(t.Context(), "origin")
	require.NoError(t, err)

	require.Len(t, cacheB.Identities().AllIds(), 1)
	require.Len(t, cacheB.Bugs().AllIds(), 1)

	// adopt the pulled identity
	reneB, err := cacheB.Identities().Resolve(t.Context(), reneA.Id())
	require.NoError(t, err)
	err = cacheB.SetUserIdentity(t.Context(), reneB)
	require.NoError(t, err)

	userB, err := cacheB.GetUserIdentity(t.Context())
	require.NoError(t, err)
	require.Equal(t, reneA.Id(), userB.Id())

	// concurrent edition of the bug on both sides
	bugA, err := cacheA.Bugs().ResolvePrefix(t.Context(), "")
	require.NoError(t, err)
	_, _, err = bugA.AddComment(t.Context(), "from A")
	require.NoError(t, err)
	require.NoError(t, bugA.Commit(t.Context()))
	_, err = cacheA.Push(t.Context(), "origin")
	require.NoError(t, err)

	bugB, err := cacheB.Bugs().Resolve(t.Context(), bugA.Id())
	require.NoError(t, err)
	_, _, err = bugB.AddComment(t.Context(), "from B")
	require.NoError(t, err)
	require.NoError(t, bugB.Commit(t.Context()))

	// a merge commit is required, which needs an identity
	err = cacheB.ClearUserIdentity()
	require.NoError(t, err)

	_, err = cacheB.Fetch(t.Context(), "origin")
	require.NoError(t, err)
	var mergeErrs []error
	for result := range cacheB.MergeAll(t.Context(), "origin") {
		if result.Err != nil {
			mergeErrs = append(mergeErrs, result.Err)
		}
	}
	require.Len(t, mergeErrs, 1)
	require.ErrorIs(t, mergeErrs[0], identity.ErrNoIdentitySet)
}

func TestRemove(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)
	remoteA := repotest.NewGoGitRepo(t, true)
	remoteB := repotest.NewGoGitRepo(t, true)

	repotest.AddRemote(t, repo, "remoteA", remoteA.GitDir)
	repotest.AddRemote(t, repo, "remoteB", remoteB.GitDir)

	repoCache := createTestRepoCacheNoEvents(t, repo)

	rene, err := repoCache.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)

	err = repoCache.SetUserIdentity(t.Context(), rene)
	require.NoError(t, err)

	kept, _, err := repoCache.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, kept.Commit(t.Context()))

	// and one more for testing
	b1, _, err := repoCache.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, b1.Commit(t.Context()))

	_, err = repoCache.Push(t.Context(), "remoteA")
	require.NoError(t, err)

	_, err = repoCache.Push(t.Context(), "remoteB")
	require.NoError(t, err)

	_, err = repoCache.Fetch(t.Context(), "remoteA")
	require.NoError(t, err)

	_, err = repoCache.Fetch(t.Context(), "remoteB")
	require.NoError(t, err)

	for _, remote := range []string{"remoteA", "remoteB"} {
		_, err = repo.ResolveTrackingRef(t.Context(), remote, bug.Namespace, b1.Id().String())
		require.NoError(t, err)
	}

	err = repoCache.Bugs().Remove(t.Context(), b1.Id().String())
	require.NoError(t, err)
	require.Len(t, repoCache.bugs.cached, 1)
	require.Len(t, repoCache.bugs.excerpts, 1)

	_, err = repoCache.Bugs().Resolve(t.Context(), b1.Id())
	require.True(t, entity.IsErrNotFound(err))

	// the local reference is removed, and so are the tracking ones on every
	// remote, leaving the other bug alone
	_, err = repo.ResolveRef(t.Context(), bug.Namespace, b1.Id().String())
	require.ErrorIs(t, err, repository.ErrNotFound)
	for _, remote := range []string{"remoteA", "remoteB"} {
		_, err = repo.ResolveTrackingRef(t.Context(), remote, bug.Namespace, b1.Id().String())
		require.ErrorIs(t, err, repository.ErrNotFound)
		_, err = repo.ResolveTrackingRef(t.Context(), remote, bug.Namespace, kept.Id().String())
		require.NoError(t, err)
	}
}

func TestCacheEviction(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)
	repoCache := createTestRepoCacheNoEvents(t, repo)
	repoCache.setCacheSize(2)

	require.Equal(t, 2, repoCache.bugs.maxLoaded)
	require.Len(t, repoCache.bugs.cached, 0)
	require.Equal(t, repoCache.bugs.lru.Len(), 0)

	// Generating some bugs
	rene, err := repoCache.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	err = repoCache.SetUserIdentity(t.Context(), rene)
	require.NoError(t, err)

	bug1, _, err := repoCache.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, bug1.Commit(t.Context()))

	checkBugPresence(t, repoCache, bug1, true)
	require.Len(t, repoCache.bugs.cached, 1)
	require.Equal(t, 1, repoCache.bugs.lru.Len())

	bug2, _, err := repoCache.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, bug2.Commit(t.Context()))

	checkBugPresence(t, repoCache, bug1, true)
	checkBugPresence(t, repoCache, bug2, true)
	require.Len(t, repoCache.bugs.cached, 2)
	require.Equal(t, 2, repoCache.bugs.lru.Len())

	// Number of bugs should not exceed max size of lruCache, oldest one should be evicted
	bug3, _, err := repoCache.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, bug3.Commit(t.Context()))

	require.Len(t, repoCache.bugs.cached, 2)
	require.Equal(t, 2, repoCache.bugs.lru.Len())
	checkBugPresence(t, repoCache, bug1, false)
	checkBugPresence(t, repoCache, bug2, true)
	checkBugPresence(t, repoCache, bug3, true)

	// Resolving a bug makes it the most recently used, so the next one to be
	// evicted is bug3, not bug2
	_, err = repoCache.Bugs().Resolve(t.Context(), bug2.Id())
	require.NoError(t, err)
	oldestId, _ := repoCache.bugs.lru.GetOldest()
	require.Equal(t, bug3.Id(), oldestId)

	bug4, _, err := repoCache.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, bug4.Commit(t.Context()))

	checkBugPresence(t, repoCache, bug1, false)
	checkBugPresence(t, repoCache, bug2, true)
	checkBugPresence(t, repoCache, bug3, false)
	checkBugPresence(t, repoCache, bug4, true)
	require.Len(t, repoCache.bugs.cached, 2)
	require.Equal(t, 2, repoCache.bugs.lru.Len())
}

func TestBuildConcurrentResolve(t *testing.T) {
	// See https://github.com/git-bug/git-bug/issues/1226
	// Bugs and identities subcaches are built concurrently, and reading bugs
	// resolves their authors through the identities subcache.

	repo := repotest.NewGoGitRepo(t, false)
	random_bugs.FillRepoWithSeed(t.Context(), repo, 20, 42)

	repoCache := createTestRepoCacheNoEvents(t, repo)

	for _, id := range repoCache.Bugs().AllIds() {
		b, err := repoCache.Bugs().Resolve(t.Context(), id)
		require.NoError(t, err)

		// the author was resolved through the identities subcache, which
		// loaded it
		author := b.Snapshot().Author
		require.IsType(t, &IdentityCache{}, author)
		repoCache.identities.muMaps.RLock()
		_, loaded := repoCache.identities.cached[author.Id()]
		repoCache.identities.muMaps.RUnlock()
		require.True(t, loaded)
	}
}

func TestLongDescription(t *testing.T) {
	// See https://github.com/git-bug/git-bug/issues/606

	text := strings.Repeat("x", 65536)

	repo := repotest.NewGoGitRepo(t, false)

	backend := createTestRepoCacheNoEvents(t, repo)

	i, err := backend.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)

	created, _, err := backend.Bugs().NewRaw(t.Context(), i, time.Now().Unix(), text, text, nil, nil)
	require.NoError(t, err)
	require.NoError(t, created.Commit(t.Context()))
}

func TestResolveOperationWithMetadataFromSetMetadata(t *testing.T) {
	// See https://github.com/git-bug/git-bug/issues/1582
	// Bridges mark exported operations with a SetMetadata operation. That
	// metadata must be found on a freshly loaded entity, before anything
	// compiled its snapshot.

	repo := repotest.NewGoGitRepo(t, false)

	backend := openTestRepoCache(t, repo)

	i, err := backend.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, backend.SetUserIdentity(t.Context(), i))

	b, _, err := backend.Bugs().New(t.Context(), "title", "message")
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context()))
	_, commentOp, err := b.AddComment(t.Context(), "comment")
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context()))

	_, err = b.SetMetadata(t.Context(), commentOp.Id(), map[string]string{"key": "value"})
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context()))

	require.NoError(t, backend.Close())

	// reopen the cache, as a separate process would
	backend = createTestRepoCacheNoEvents(t, repo)

	b, err = backend.Bugs().Resolve(t.Context(), b.Id())
	require.NoError(t, err)

	opId, err := b.ResolveOperationWithMetadata("key", "value")
	require.NoError(t, err)
	require.Equal(t, commentOp.Id(), opId)
}

func checkBugPresence(t *testing.T, cache *RepoCache, bug *BugCache, presence bool) {
	t.Helper()

	id := bug.Id()
	require.Equal(t, presence, cache.bugs.lru.Contains(id))
	b, ok := cache.bugs.cached[id]
	require.Equal(t, presence, ok)
	if ok {
		require.Same(t, bug.shared, b)
	}
}

// openTestRepoCache opens a cache on repo, with no change source: the tests
// sync explicitly, and check what a sync does. The caller closes the cache; if
// the test fails before it does, the cache is closed with the test.
func openTestRepoCache(t testing.TB, repo repository.Repo) *RepoCache {
	t.Helper()

	cache, err := NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)

	t.Cleanup(func() {
		if t.Failed() {
			// may have been closed already: the error is of no use
			_ = cache.Close()
		}
	})

	return cache
}

// createTestRepoCacheNoEvents opens a cache on repo like openTestRepoCache,
// closed at the end of the test.
func createTestRepoCacheNoEvents(t testing.TB, repo repository.Repo) *RepoCache {
	t.Helper()

	cache := openTestRepoCache(t, repo)

	t.Cleanup(func() {
		require.NoError(t, cache.Close())
	})

	return cache
}

// Clocks that aren't usable are rebuilt when the cache opens, before anything
// is written: an identity records every clock in each of its versions, and
// couldn't otherwise be edited until some bug rebuilt them.
func TestCacheRebuildsUnusableClocks(t *testing.T) {
	damages := map[string]func(t *testing.T, repo repository.Repo, name string){
		// what clocks written before they carried a checksum look like
		"legacy": func(t *testing.T, repo repository.Repo, name string) {
			err := util.WriteFile(repo.LocalStorage(), filepath.Join("clocks", name), []byte("42"), 0644)
			require.NoError(t, err)
		},
		"missing": func(t *testing.T, repo repository.Repo, name string) {
			err := repo.LocalStorage().Remove(filepath.Join("clocks", name))
			require.NoError(t, err)
		},
	}

	clocks := []string{
		bug.Namespace + "-create", bug.Namespace + "-edit",
		board.Namespace + "-create", board.Namespace + "-edit",
		config.Namespace + "-create", config.Namespace + "-edit",
	}

	clockTimes := func(t *testing.T, repo repository.Repo) map[string]lamport.Time {
		t.Helper()
		times := make(map[string]lamport.Time)
		for _, name := range clocks {
			clock, err := repo.GetClock(name)
			require.NoError(t, err)
			times[name], err = clock.Time()
			require.NoError(t, err)
		}
		return times
	}

	for name, damage := range damages {
		t.Run(name, func(t *testing.T) {
			repo := repotest.NewGoGitRepo(t, false)

			cache := openTestRepoCache(t, repo)

			iden, err := cache.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
			require.NoError(t, err)
			require.NoError(t, cache.SetUserIdentity(t.Context(), iden))

			for i := 0; i < 3; i++ {
				created, _, err := cache.Bugs().New(t.Context(), "title", "message")
				require.NoError(t, err)
				require.NoError(t, created.Commit(t.Context()))
			}
			for i := 0; i < 2; i++ {
				created, _, err := cache.Boards().New(t.Context(), "title", "")
				require.NoError(t, err)
				require.NoError(t, created.Commit(t.Context()))
			}

			// this version records the clocks: the next one can't hold less
			require.NoError(t, iden.Mutate(repo, func(m *identity.Mutator) { m.Name = "Descartes" }))
			require.NoError(t, iden.Commit(t.Context()))

			before := clockTimes(t, repo)
			require.NoError(t, cache.Close())

			for _, name := range clocks {
				damage(t, repo, name)
			}

			// opening the cache brings the clocks back from the entities, exactly
			// where they were since every time issued went into a commit
			cache = openTestRepoCache(t, repo)
			require.Equal(t, before, clockTimes(t, repo))

			iden, err = cache.Identities().Resolve(t.Context(), iden.Id())
			require.NoError(t, err)
			require.NoError(t, iden.Mutate(repo, func(m *identity.Mutator) { m.Name = "René" }))
			require.NoError(t, iden.Commit(t.Context()))
			require.Equal(t, before, iden.LastModificationLamports())
			require.NoError(t, cache.Close())

			// and what was written reads back
			cache = openTestRepoCache(t, repo)
			iden, err = cache.Identities().Resolve(t.Context(), iden.Id())
			require.NoError(t, err)
			require.Equal(t, "René", iden.Name())
			require.NoError(t, cache.Close())
		})
	}
}
