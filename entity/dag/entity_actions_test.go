package dag

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/lamport"
)

func allEntities(t testing.TB, bugs <-chan entity.StreamedEntity[*Foo]) []*Foo {
	t.Helper()

	var result []*Foo
	for streamed := range bugs {
		require.NoError(t, streamed.Err)

		result = append(result, streamed.Entity)
	}
	return result
}

func TestEntityPushPull(t *testing.T) {
	repoA, repoB, _, id1, id2, resolvers, def := makeTestContextRemote(t)

	// A --> remote --> B
	e := New(def)
	e.Append(newOp1(id1, "foo"))

	err := e.Commit(t.Context(), repoA)
	require.NoError(t, err)

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	err = Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id1)
	require.NoError(t, err)

	entities := allEntities(t, ReadAll(t.Context(), def, wrapper, repoB, resolvers))
	require.Len(t, entities, 1)

	// B --> remote --> A
	e = New(def)
	e.Append(newOp2(id2, "bar"))

	err = e.Commit(t.Context(), repoB)
	require.NoError(t, err)

	_, err = Push(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	err = Pull(t.Context(), def, wrapper, repoA, resolvers, "remote", id1)
	require.NoError(t, err)

	entities = allEntities(t, ReadAll(t.Context(), def, wrapper, repoB, resolvers))
	require.Len(t, entities, 2)
}

func TestListLocalIds(t *testing.T) {
	repoA, repoB, _, id1, id2, resolvers, def := makeTestContextRemote(t)

	// A --> remote --> B
	e := New(def)
	e.Append(newOp1(id1, "foo"))
	err := e.Commit(t.Context(), repoA)
	require.NoError(t, err)

	e = New(def)
	e.Append(newOp2(id2, "bar"))
	err = e.Commit(t.Context(), repoA)
	require.NoError(t, err)

	listLocalIds(t, def, repoA, 2)
	listLocalIds(t, def, repoB, 0)

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	listLocalIds(t, def, repoA, 2)
	listLocalIds(t, def, repoB, 0)

	err = Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id1)
	require.NoError(t, err)

	listLocalIds(t, def, repoA, 2)
	listLocalIds(t, def, repoB, 2)
}

// A reference of the namespace whose key can't hold an Entity is ignored everywhere,
// and the key of an Entity in the outdated repository format is an error everywhere.
func TestKeysNotEntities(t *testing.T) {
	// setup returns two repositories sharing a remote, the first one with an Entity
	// and a reference with this key to a commit that isn't an Entity, both pushed and
	// fetched by the second one
	setup := func(t *testing.T, key string) (repository.Repo, repository.Repo, identity.Interface, entity.Resolvers, Definition, *Entity) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		e := New(def)
		e.Append(newOp1(id1, "foo"))
		require.NoError(t, e.Commit(t.Context(), repoA))

		tree, err := repoA.StoreTree(t.Context(), nil)
		require.NoError(t, err)
		commit, err := repoA.StoreCommit(t.Context(), tree)
		require.NoError(t, err)
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, key, "", commit))

		_, err = Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		_, err = Fetch(t.Context(), def, repoB, "remote")
		require.NoError(t, err)

		return repoA, repoB, id1, resolvers, def, e
	}

	// without clocks, EnsureClocks reads every reference to rebuild them
	removeClocks := func(t *testing.T, repo repository.Repo, def Definition) {
		removeClock(t, repo, def.creationClock())
		removeClock(t, repo, def.editClock())
	}

	mergeAll := func(t *testing.T, repo repository.Repo, author identity.Interface, resolvers entity.Resolvers, def Definition) map[entity.Id]entity.MergeStatus {
		statuses := make(map[entity.Id]entity.MergeStatus)
		for result := range MergeAll(t.Context(), def, wrapper, repo, resolvers, "remote", author) {
			require.NoError(t, result.Err)
			statuses[result.Id] = result.Status
		}
		return statuses
	}

	t.Run("ignored", func(t *testing.T) {
		const key = "not-an-id"
		repoA, repoB, id1, resolvers, def, e := setup(t, key)

		ids, err := ListLocalIds(t.Context(), def, repoA)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{e.Id()}, ids)

		heads, err := ListHeads(t.Context(), def, repoA)
		require.NoError(t, err)
		require.Equal(t, map[entity.Id]repository.Hash{e.Id(): e.LastCommit()}, heads)

		require.Equal(t, []entity.Id{e.Id()}, IdsFromKeys(def, []string{key, e.Id().String()}))

		var read []*Foo
		for streamed := range ReadAll(t.Context(), def, wrapper, repoA, resolvers) {
			require.NoError(t, streamed.Err)
			require.EqualValues(t, 1, streamed.TotalEntities)
			read = append(read, streamed.Entity)
		}
		require.Len(t, read, 1)

		removeClocks(t, repoA, def)
		require.NoError(t, EnsureClocks(t.Context(), def, repoA))

		require.Equal(t, map[entity.Id]entity.MergeStatus{e.Id(): entity.MergeStatusNew}, mergeAll(t, repoB, id1, resolvers, def))
		_, err = repoB.ResolveRef(t.Context(), def.Namespace, key)
		require.ErrorIs(t, err, repository.ErrNotFound)
		require.NoError(t, Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id1))

		require.NoError(t, RemoveAll(t.Context(), def, repoA))
		ids, err = ListLocalIds(t.Context(), def, repoA)
		require.NoError(t, err)
		require.Empty(t, ids)
		_, err = repoA.ResolveRef(t.Context(), def.Namespace, key)
		require.NoError(t, err)
	})

	t.Run("outdated format", func(t *testing.T) {
		key := strings.Repeat("0", 40)
		repoA, repoB, id1, resolvers, def, e := setup(t, key)

		_, err := ListLocalIds(t.Context(), def, repoA)
		require.ErrorIs(t, err, entity.ErrOutdatedId)

		_, err = ListHeads(t.Context(), def, repoA)
		require.ErrorIs(t, err, entity.ErrOutdatedId)

		// ListHeads reports it
		require.Equal(t, []entity.Id{e.Id()}, IdsFromKeys(def, []string{key, e.Id().String()}))

		var readErr error
		for streamed := range ReadAll(t.Context(), def, wrapper, repoA, resolvers) {
			if streamed.Err != nil {
				readErr = streamed.Err
			}
		}
		require.ErrorIs(t, readErr, entity.ErrOutdatedId)

		removeClocks(t, repoA, def)
		require.ErrorIs(t, EnsureClocks(t.Context(), def, repoA), entity.ErrOutdatedId)

		require.Equal(t, map[entity.Id]entity.MergeStatus{
			e.Id():         entity.MergeStatusNew,
			entity.Id(key): entity.MergeStatusInvalid,
		}, mergeAll(t, repoB, id1, resolvers, def))
		_, err = repoB.ResolveRef(t.Context(), def.Namespace, key)
		require.ErrorIs(t, err, repository.ErrNotFound)
		require.Error(t, Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id1))

		// nothing is removed
		require.ErrorIs(t, RemoveAll(t.Context(), def, repoA), entity.ErrOutdatedId)
		_, err = repoA.ResolveRef(t.Context(), def.Namespace, e.Id().String())
		require.NoError(t, err)
	})
}

func TestHeads(t *testing.T) {
	repo, _, _, id1, id2, _, def := makeTestContextRemote(t)

	e1 := New(def)
	e1.Append(newOp1(id1, "foo"))
	require.NoError(t, e1.Commit(t.Context(), repo))
	e2 := New(def)
	e2.Append(newOp2(id2, "bar"))
	require.NoError(t, e2.Commit(t.Context(), repo))

	t.Run("ListHeads", func(t *testing.T) {
		heads, err := ListHeads(t.Context(), def, repo)
		require.NoError(t, err)
		require.Equal(t, map[entity.Id]repository.Hash{
			e1.Id(): e1.LastCommit(),
			e2.Id(): e2.LastCommit(),
		}, heads)
	})

	t.Run("Head", func(t *testing.T) {
		head, err := Head(t.Context(), def, repo, e1.Id())
		require.NoError(t, err)
		require.Equal(t, e1.LastCommit(), head)

		_, err = Head(t.Context(), def, repo, entity.DeriveId([]byte("missing")))
		require.ErrorIs(t, err, repository.ErrNotFound)
	})

	t.Run("singleton", func(t *testing.T) {
		singleton := def
		singleton.SingletonKey = "config"
		_, err := ListHeads(t.Context(), singleton, repo)
		require.Error(t, err)
		_, err = Head(t.Context(), singleton, repo, e1.Id())
		require.Error(t, err)
		require.Empty(t, IdsFromKeys(singleton, []string{"config", e1.Id().String()}))
	})
}

func listLocalIds(t *testing.T, def Definition, repo repository.RepoData, expectedCount int) {
	ids, err := ListLocalIds(t.Context(), def, repo)
	require.NoError(t, err)
	require.Len(t, ids, expectedCount)
}

func assertMergeResults(t *testing.T, expected []entity.MergeResult, results <-chan entity.MergeResult) {
	t.Helper()

	var allResults []entity.MergeResult
	for result := range results {
		allResults = append(allResults, result)
	}

	require.Equal(t, len(expected), len(allResults))

	sort.Slice(allResults, func(i, j int) bool {
		return allResults[i].Id < allResults[j].Id
	})
	sort.Slice(expected, func(i, j int) bool {
		return expected[i].Id < expected[j].Id
	})

	for i, result := range allResults {
		require.NoError(t, result.Err)

		require.Equal(t, expected[i].Id, result.Id)
		require.Equal(t, expected[i].Status, result.Status)

		i++
	}
}

func assertEqualRefs(t *testing.T, repoA, repoB repository.RepoData, namespace string) {
	t.Helper()

	refsA, err := repoA.ListRefs(t.Context(), namespace)
	require.NoError(t, err)
	refsB, err := repoB.ListRefs(t.Context(), namespace)
	require.NoError(t, err)

	require.NotEmpty(t, refsA)
	require.Equal(t, refsA, refsB)
}

func assertNotEqualRefs(t *testing.T, repoA, repoB repository.RepoData, namespace string) {
	t.Helper()

	refsA, err := repoA.ListRefs(t.Context(), namespace)
	require.NoError(t, err)
	refsB, err := repoB.ListRefs(t.Context(), namespace)
	require.NoError(t, err)

	require.NotEmpty(t, refsA)
	require.ElementsMatch(t, slices.Collect(maps.Keys(refsA)), slices.Collect(maps.Keys(refsB)))

	for id, commitA := range refsA {
		require.NotEqual(t, commitA, refsB[id])
	}
}

func TestMerge(t *testing.T) {
	repoA, repoB, _, id1, id2, resolvers, def := makeTestContextRemote(t)

	// SCENARIO 1
	// if the remote Entity doesn't exist locally, it's created

	// 2 entities in repoA + push to remote
	e1A := New(def)
	e1A.Append(newOp1(id1, "foo"))
	err := e1A.Commit(t.Context(), repoA)
	require.NoError(t, err)

	e2A := New(def)
	e2A.Append(newOp2(id2, "bar"))
	err = e2A.Commit(t.Context(), repoA)
	require.NoError(t, err)

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	// repoB: fetch + merge from remote

	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	results := MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1)

	assertMergeResults(t, []entity.MergeResult{
		{
			Id:     e1A.Id(),
			Status: entity.MergeStatusNew,
		},
		{
			Id:     e2A.Id(),
			Status: entity.MergeStatusNew,
		},
	}, results)

	assertEqualRefs(t, repoA, repoB, def.Namespace)

	// SCENARIO 2
	// if the remote and local Entity have the same state, nothing is changed

	results = MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1)

	assertMergeResults(t, []entity.MergeResult{
		{
			Id:     e1A.Id(),
			Status: entity.MergeStatusNothing,
		},
		{
			Id:     e2A.Id(),
			Status: entity.MergeStatusNothing,
		},
	}, results)

	assertEqualRefs(t, repoA, repoB, def.Namespace)

	// SCENARIO 3
	// if the local Entity has new commits but the remote don't, nothing is changed

	e1A.Append(newOp1(id1, "barbar"))
	err = e1A.Commit(t.Context(), repoA)
	require.NoError(t, err)

	e2A.Append(newOp2(id2, "barbarbar"))
	err = e2A.Commit(t.Context(), repoA)
	require.NoError(t, err)

	results = MergeAll(t.Context(), def, wrapper, repoA, resolvers, "remote", id1)

	assertMergeResults(t, []entity.MergeResult{
		{
			Id:     e1A.Id(),
			Status: entity.MergeStatusNothing,
		},
		{
			Id:     e2A.Id(),
			Status: entity.MergeStatusNothing,
		},
	}, results)

	assertNotEqualRefs(t, repoA, repoB, def.Namespace)

	// SCENARIO 4
	// if the remote has new commit, the local bug is updated to match the same history
	// (fast-forward update)

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	results = MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1)

	assertMergeResults(t, []entity.MergeResult{
		{
			Id:     e1A.Id(),
			Status: entity.MergeStatusUpdated,
		},
		{
			Id:     e2A.Id(),
			Status: entity.MergeStatusUpdated,
		},
	}, results)

	assertEqualRefs(t, repoA, repoB, def.Namespace)

	// SCENARIO 5
	// if both local and remote Entity have new commits (that is, we have a concurrent edition),
	// a merge commit with an empty operationPack is created to join both branch and form a DAG.

	e1A.Append(newOp1(id1, "barbarfoo"))
	err = e1A.Commit(t.Context(), repoA)
	require.NoError(t, err)

	e2A.Append(newOp2(id2, "barbarbarfoo"))
	err = e2A.Commit(t.Context(), repoA)
	require.NoError(t, err)

	e1B, err := Read(t.Context(), def, wrapper, repoB, resolvers, e1A.Id())
	require.NoError(t, err)

	e2B, err := Read(t.Context(), def, wrapper, repoB, resolvers, e2A.Id())
	require.NoError(t, err)

	e1B.Append(newOp1(id1, "barbarfoofoo"))
	err = e1B.Commit(t.Context(), repoB)
	require.NoError(t, err)

	e2B.Append(newOp2(id2, "barbarbarfoofoo"))
	err = e2B.Commit(t.Context(), repoB)
	require.NoError(t, err)

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	results = MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1)

	assertMergeResults(t, []entity.MergeResult{
		{
			Id:     e1A.Id(),
			Status: entity.MergeStatusUpdated,
		},
		{
			Id:     e2A.Id(),
			Status: entity.MergeStatusUpdated,
		},
	}, results)

	assertNotEqualRefs(t, repoA, repoB, def.Namespace)

	_, err = Push(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	_, err = Fetch(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	results = MergeAll(t.Context(), def, wrapper, repoA, resolvers, "remote", id1)

	assertMergeResults(t, []entity.MergeResult{
		{
			Id:     e1A.Id(),
			Status: entity.MergeStatusUpdated,
		},
		{
			Id:     e2A.Id(),
			Status: entity.MergeStatusUpdated,
		},
	}, results)

	// make sure that the graphs become stable over multiple repo, due to the
	// fast-forward
	assertEqualRefs(t, repoA, repoB, def.Namespace)
}

// Merging without an author must work, except when a merge commit is required.
// See https://github.com/git-bug/git-bug/issues/1003
func TestMergeWithoutAuthor(t *testing.T) {
	repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

	eA := New(def)
	eA.Append(newOp1(id1, "foo"))
	err := eA.Commit(t.Context(), repoA)
	require.NoError(t, err)

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	// new entity: no author needed
	results := MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", nil)
	assertMergeResults(t, []entity.MergeResult{
		{Id: eA.Id(), Status: entity.MergeStatusNew},
	}, results)

	// concurrent edition on both sides
	eA.Append(newOp1(id1, "bar"))
	err = eA.Commit(t.Context(), repoA)
	require.NoError(t, err)

	eB, err := Read(t.Context(), def, wrapper, repoB, resolvers, eA.Id())
	require.NoError(t, err)
	eB.Append(newOp1(id1, "foobar"))
	err = eB.Commit(t.Context(), repoB)
	require.NoError(t, err)

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)
	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	before, err := repoB.ResolveRef(t.Context(), def.Namespace, eA.Id().String())
	require.NoError(t, err)

	// merge commit required: error, and the local entity is left untouched
	var all []entity.MergeResult
	for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", nil) {
		all = append(all, result)
	}
	require.Len(t, all, 1)
	require.Equal(t, entity.MergeStatusError, all[0].Status)
	require.Equal(t, eA.Id(), all[0].Id)
	require.ErrorIs(t, all[0].Err, identity.ErrNoIdentitySet)

	after, err := repoB.ResolveRef(t.Context(), def.Namespace, eA.Id().String())
	require.NoError(t, err)
	require.Equal(t, before, after)

	// with an author, the merge goes through
	results = MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1)
	assertMergeResults(t, []entity.MergeResult{
		{Id: eA.Id(), Status: entity.MergeStatusUpdated},
	}, results)
}

// A merge commit joins the branches: a read then holds the operations of both,
// and further changes can be committed on top.
func TestMergeConcurrentJoinsBranches(t *testing.T) {
	repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

	eA := New(def)
	eA.Append(newOp1(id1, "foo"))
	require.NoError(t, eA.Commit(t.Context(), repoA))

	_, err := Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)
	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)
	for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1) {
		require.NoError(t, result.Err)
	}

	// concurrent edition on both sides
	eA.Append(newOp1(id1, "remote"))
	require.NoError(t, eA.Commit(t.Context(), repoA))

	eB, err := Read(t.Context(), def, wrapper, repoB, resolvers, eA.Id())
	require.NoError(t, err)
	eB.Append(newOp1(id1, "local"))
	require.NoError(t, eB.Commit(t.Context(), repoB))

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)
	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	var all []entity.MergeResult
	for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1) {
		all = append(all, result)
	}
	require.Len(t, all, 1)
	require.NoError(t, all[0].Err)
	require.Equal(t, entity.MergeStatusUpdated, all[0].Status)

	merged, err := Read(t.Context(), def, wrapper, repoB, resolvers, eA.Id())
	require.NoError(t, err)

	var fields []string
	for _, op := range merged.Operations() {
		fields = append(fields, op.(*op1).Field1)
	}
	require.ElementsMatch(t, []string{"foo", "remote", "local"}, fields)

	merged.Append(newOp1(id1, "after"))
	require.NoError(t, merged.Commit(t.Context(), repoB))
}

// A merge commit joins branches of any length since their common ancestor, and the
// result must be readable on both sides.
func TestMergeUnequalBranches(t *testing.T) {
	for _, tc := range []struct{ local, remote int }{
		{1, 1}, {2, 1}, {1, 2}, {3, 1}, {1, 3}, {4, 2},
	} {
		t.Run(fmt.Sprintf("local %d remote %d", tc.local, tc.remote), func(t *testing.T) {
			repoA, repoB, _, id1, id2, resolvers, def := makeTestContextRemote(t)

			eA := wrapper(New(def))
			eA.Append(newOp1(id1, "root"))
			require.NoError(t, eA.Commit(t.Context(), repoA))
			_, err := Push(t.Context(), def, repoA, "remote")
			require.NoError(t, err)
			require.NoError(t, Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id2))

			// one commit per operation
			for i := range tc.remote {
				eA.Append(newOp2(id1, fmt.Sprintf("remote %d", i)))
				require.NoError(t, eA.Commit(t.Context(), repoA))
			}
			eB, err := Read(t.Context(), def, wrapper, repoB, resolvers, eA.Id())
			require.NoError(t, err)
			for i := range tc.local {
				eB.Append(newOp2(id2, fmt.Sprintf("local %d", i)))
				require.NoError(t, eB.Commit(t.Context(), repoB))
			}

			// merge in B, then fast-forward in A
			_, err = Push(t.Context(), def, repoA, "remote")
			require.NoError(t, err)
			require.NoError(t, Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id2))
			_, err = Push(t.Context(), def, repoB, "remote")
			require.NoError(t, err)
			require.NoError(t, Pull(t.Context(), def, wrapper, repoA, resolvers, "remote", id1))

			readB, err := Read(t.Context(), def, wrapper, repoB, resolvers, eA.Id())
			require.NoError(t, err)
			require.Len(t, readB.Operations(), 1+tc.local+tc.remote)

			readA, err := Read(t.Context(), def, wrapper, repoA, resolvers, eA.Id())
			require.NoError(t, err)
			require.Equal(t, readB.LastCommit(), readA.LastCommit())
			require.Equal(t, readB.Operations(), readA.Operations())
		})
	}
}

// The same first operation committed twice gives two histories with the same id but
// different roots: they are never joined, as a DAG with two roots can't be read.
func TestMergeUnrelatedHistories(t *testing.T) {
	repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

	op := newOp1(id1, "foo")
	eA := New(def)
	eA.Append(op)
	require.NoError(t, eA.Commit(t.Context(), repoA))

	// a higher edit time in B gives another root commit
	_, err := repoB.GetOrCreateClock(def.editClock(), 10)
	require.NoError(t, err)
	eB := New(def)
	eB.Append(op)
	require.NoError(t, eB.Commit(t.Context(), repoB))

	require.Equal(t, eA.Id(), eB.Id())
	require.NotEqual(t, eA.LastCommit(), eB.LastCommit())

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)
	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	var all []entity.MergeResult
	for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1) {
		require.NoError(t, result.Err)
		all = append(all, result)
	}
	require.Len(t, all, 1)
	require.Equal(t, eA.Id(), all[0].Id)
	require.Equal(t, entity.MergeStatusConflict, all[0].Status)

	// nothing changed locally, and the entity is still readable
	local, err := repoB.ResolveRef(t.Context(), def.Namespace, eB.Id().String())
	require.NoError(t, err)
	require.Equal(t, eB.LastCommit(), local)
	_, err = Read(t.Context(), def, wrapper, repoB, resolvers, eB.Id())
	require.NoError(t, err)

	// Pull reports it as a failure
	require.Error(t, Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id1))
}

// Invalid remote data must never reach the local entities, whether the merge
// would create, fast-forward or join the local entity with a merge commit.
func TestMergeInvalidRemote(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing bool // the entity already exists locally
		diverged bool // the local entity has new commits
	}{
		{name: "new"},
		{name: "fast-forward", existing: true},
		{name: "merge commit", existing: true, diverged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

			eA := New(def)
			eA.Append(newOp1(id1, "foo"))
			require.NoError(t, eA.Commit(t.Context(), repoA))

			if tc.existing {
				_, err := Push(t.Context(), def, repoA, "remote")
				require.NoError(t, err)
				_, err = Fetch(t.Context(), def, repoB, "remote")
				require.NoError(t, err)
				for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1) {
					require.NoError(t, result.Err)
				}
			}

			if tc.diverged {
				eB, err := Read(t.Context(), def, wrapper, repoB, resolvers, eA.Id())
				require.NoError(t, err)
				eB.Append(newOp1(id1, "bar"))
				require.NoError(t, eB.Commit(t.Context(), repoB))
			}

			// A adds a commit whose edit time isn't after its parent's, which is
			// illegal for any entity. Entity.Commit always takes a fresh edit time,
			// so the operationPack is written directly.
			opp := &operationPack{
				Author:     id1,
				Operations: []Operation{newOp1(id1, "baz")},
				EditTime:   eA.editTime,
			}
			forged, err := opp.Write(t.Context(), def, repoA, eA.lastCommit)
			require.NoError(t, err)
			require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, eA.Id().String(), eA.lastCommit, forged))

			_, err = Push(t.Context(), def, repoA, "remote")
			require.NoError(t, err)
			_, err = Fetch(t.Context(), def, repoB, "remote")
			require.NoError(t, err)

			resolveLocal := func() repository.Hash {
				hash, err := repoB.ResolveRef(t.Context(), def.Namespace, eA.Id().String())
				if err == repository.ErrNotFound {
					return ""
				}
				require.NoError(t, err)
				return hash
			}
			before := resolveLocal()

			var all []entity.MergeResult
			for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1) {
				all = append(all, result)
			}
			require.Len(t, all, 1)
			require.NoError(t, all[0].Err)
			require.Equal(t, eA.Id(), all[0].Id)
			require.Equal(t, entity.MergeStatusInvalid, all[0].Status)
			require.Contains(t, all[0].Reason, "lamport clock ordering doesn't match the DAG")

			require.Equal(t, before, resolveLocal())
		})
	}
}

func TestMergeInvalidOperation(t *testing.T) {
	for _, kind := range []struct {
		name             string
		validatePosition func(op Operation, isRoot bool) error
		field1           string
		reason           string
	}{
		{name: "invalid in itself", field1: invalidField1, reason: "field_1 is invalid"},
		{name: "invalid at its position", validatePosition: rootOp1, field1: "second", reason: "only one op1 allowed"},
	} {
		t.Run(kind.name, func(t *testing.T) {
			for _, tc := range []struct {
				name     string
				held     bool // the local entity holds the invalid operation already
				existing bool // the entity already exists locally
				diverged bool // the local entity has new commits
				status   entity.MergeStatus
			}{
				{name: "new, taken in", status: entity.MergeStatusInvalid},
				{name: "fast-forward, taken in", existing: true, status: entity.MergeStatusInvalid},
				{name: "merge commit, taken in", existing: true, diverged: true, status: entity.MergeStatusInvalid},
				{name: "fast-forward, held", existing: true, held: true, status: entity.MergeStatusUpdated},
				{name: "merge commit, held", existing: true, held: true, diverged: true, status: entity.MergeStatusUpdated},
			} {
				t.Run(tc.name, func(t *testing.T) {
					repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)
					def.ValidatePosition = kind.validatePosition

					eA := New(def)
					eA.Append(newOp1(id1, "foo"))
					require.NoError(t, eA.Commit(t.Context(), repoA))
					if tc.held {
						writeInvalid(t, def, repoA, eA, newOp1(id1, kind.field1))
					}

					if tc.existing {
						_, err := Push(t.Context(), def, repoA, "remote")
						require.NoError(t, err)
						_, err = Fetch(t.Context(), def, repoB, "remote")
						require.NoError(t, err)
						// B takes the entity as it is, as a client with earlier rules could have
						head, err := repoA.ResolveRef(t.Context(), def.Namespace, eA.Id().String())
						require.NoError(t, err)
						require.NoError(t, repoB.UpdateRef(t.Context(), def.Namespace, eA.Id().String(), "", head))
					}

					if tc.diverged {
						eB, err := Read(t.Context(), def, wrapper, repoB, resolvers, eA.Id())
						require.NoError(t, err)
						eB.Append(newOp2(id1, "bar"))
						require.NoError(t, eB.Commit(t.Context(), repoB))
					}

					// A adds a commit: an invalid operation, or a valid one on top of the
					// held invalid one
					readA, err := Read(t.Context(), def, wrapper, repoA, resolvers, eA.Id())
					require.NoError(t, err)
					if tc.held {
						readA.Append(newOp2(id1, "baz"))
						require.NoError(t, readA.Commit(t.Context(), repoA))
					} else {
						writeInvalid(t, def, repoA, readA.Entity, newOp1(id1, kind.field1))
					}

					_, err = Push(t.Context(), def, repoA, "remote")
					require.NoError(t, err)
					_, err = Fetch(t.Context(), def, repoB, "remote")
					require.NoError(t, err)

					var all []entity.MergeResult
					for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1) {
						all = append(all, result)
					}
					require.Len(t, all, 1)
					require.NoError(t, all[0].Err)
					require.Equal(t, tc.status, all[0].Status, all[0].Reason)
					if tc.status == entity.MergeStatusInvalid {
						require.Contains(t, all[0].Reason, kind.reason)
					}
				})
			}
		})
	}
}

// Pull fails on an entity that can't be merged, and merges the others all the
// same.
func TestPullContinuesOnFailure(t *testing.T) {
	repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

	var ids []entity.Id
	for _, msg := range []string{"foo", "bar", "baz", "qux"} {
		e := New(def)
		e.Append(newOp1(id1, msg))
		require.NoError(t, e.Commit(t.Context(), repoA))
		ids = append(ids, e.Id())
	}

	// one more, with an edit time that isn't after its parent's, as in
	// TestMergeInvalidRemote
	invalid := New(def)
	invalid.Append(newOp1(id1, "invalid"))
	require.NoError(t, invalid.Commit(t.Context(), repoA))
	opp := &operationPack{
		Author:     id1,
		Operations: []Operation{newOp1(id1, "forged")},
		EditTime:   invalid.editTime,
	}
	forged, err := opp.Write(t.Context(), def, repoA, invalid.lastCommit)
	require.NoError(t, err)
	require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, invalid.Id().String(), invalid.lastCommit, forged))

	_, err = Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	require.Error(t, Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id1))

	local, err := ListLocalIds(t.Context(), def, repoB)
	require.NoError(t, err)
	require.ElementsMatch(t, ids, local)
}

// Merging when there is nothing to merge in is the most common case, and must
// not pay for reading the remote entity.
func TestMergeNothingDoesntReadRemote(t *testing.T) {
	repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

	e := New(def)
	e.Append(newOp1(id1, "foo"))
	require.NoError(t, e.Commit(t.Context(), repoA))

	_, err := Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)
	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	// reading an entity resolves the author of its operations
	var resolved int
	counting := entity.Resolvers{
		&identity.Identity{}: entity.ResolverFunc[identity.Interface](func(ctx context.Context, id entity.Id) (identity.Interface, error) {
			resolved++
			return entity.Resolve[identity.Interface](ctx, resolvers, id)
		}),
	}

	results := MergeAll(t.Context(), def, wrapper, repoB, counting, "remote", id1)
	assertMergeResults(t, []entity.MergeResult{
		{Id: e.Id(), Status: entity.MergeStatusNew},
	}, results)
	require.NotZero(t, resolved)

	// same state on both sides
	resolved = 0
	results = MergeAll(t.Context(), def, wrapper, repoB, counting, "remote", id1)
	assertMergeResults(t, []entity.MergeResult{
		{Id: e.Id(), Status: entity.MergeStatusNothing},
	}, results)
	require.Zero(t, resolved)

	// the local entity has new commits
	eB, err := Read(t.Context(), def, wrapper, repoB, resolvers, e.Id())
	require.NoError(t, err)
	eB.Append(newOp1(id1, "bar"))
	require.NoError(t, eB.Commit(t.Context(), repoB))

	resolved = 0
	results = MergeAll(t.Context(), def, wrapper, repoB, counting, "remote", id1)
	assertMergeResults(t, []entity.MergeResult{
		{Id: e.Id(), Status: entity.MergeStatusNothing},
	}, results)
	require.Zero(t, resolved)
}

// A merge cut short is an error, not invalid remote data, and nothing more is
// merged.
func TestMergeCanceled(t *testing.T) {
	repoA, repoB, _, id1, id2, resolvers, def := makeTestContextRemote(t)

	e1 := New(def)
	e1.Append(newOp1(id1, "foo"))
	require.NoError(t, e1.Commit(t.Context(), repoA))
	e2 := New(def)
	e2.Append(newOp2(id2, "bar"))
	require.NoError(t, e2.Commit(t.Context(), repoA))

	_, err := Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)
	_, err = Fetch(t.Context(), def, repoB, "remote")
	require.NoError(t, err)

	// canceled while reading the first remote entity
	ctx, cancel := context.WithCancel(t.Context())
	canceling := entity.Resolvers{
		&identity.Identity{}: entity.ResolverFunc[identity.Interface](func(ctx context.Context, id entity.Id) (identity.Interface, error) {
			cancel()
			return nil, ctx.Err()
		}),
	}

	var results []entity.MergeResult
	for result := range MergeAll(ctx, def, wrapper, repoB, canceling, "remote", id1) {
		results = append(results, result)
	}
	require.Len(t, results, 1)
	require.Equal(t, entity.MergeStatusError, results[0].Status)
	require.ErrorIs(t, results[0].Err, context.Canceled)

	ids, err := ListLocalIds(t.Context(), def, repoB)
	require.NoError(t, err)
	require.Empty(t, ids)

	// a later merge does it all
	results = nil
	for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", id1) {
		results = append(results, result)
	}
	require.Len(t, results, 2)
	for _, result := range results {
		require.Equal(t, entity.MergeStatusNew, result.Status)
	}
}

func TestRemove(t *testing.T) {
	repoA, _, _, id1, _, resolvers, def := makeTestContextRemote(t)

	e := New(def)
	e.Append(newOp1(id1, "foo"))
	require.NoError(t, e.Commit(t.Context(), repoA))

	_, err := Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	// the push created the remote-tracking ref, which makes the check below
	// after the removal meaningful
	_, err = repoA.ResolveTrackingRef(t.Context(), "remote", def.Namespace, e.Id().String())
	require.NoError(t, err)

	err = Remove(t.Context(), def, repoA, e.Id())
	require.NoError(t, err)

	_, err = Read(t.Context(), def, wrapper, repoA, resolvers, e.Id())
	require.Error(t, err)

	_, err = repoA.ResolveTrackingRef(t.Context(), "remote", def.Namespace, e.Id().String())
	require.ErrorIs(t, err, repository.ErrNotFound)

	// Remove is idempotent
	err = Remove(t.Context(), def, repoA, e.Id())
	require.NoError(t, err)

	require.ErrorContains(t, Remove(t.Context(), def, repoA, "not-an-id"), "invalid id")
}

func TestRemoveAll(t *testing.T) {
	repoA, _, _, id1, _, resolvers, def := makeTestContextRemote(t)

	var ids []entity.Id

	for i := 0; i < 10; i++ {
		e := New(def)
		e.Append(newOp1(id1, "foo"))
		require.NoError(t, e.Commit(t.Context(), repoA))
		ids = append(ids, e.Id())
	}

	_, err := Push(t.Context(), def, repoA, "remote")
	require.NoError(t, err)

	err = RemoveAll(t.Context(), def, repoA)
	require.NoError(t, err)

	for _, id := range ids {
		_, err = Read(t.Context(), def, wrapper, repoA, resolvers, id)
		require.Error(t, err)

		_, err = repoA.ResolveTrackingRef(t.Context(), "remote", def.Namespace, id.String())
		require.ErrorIs(t, err, repository.ErrNotFound)
	}

	// Remove is idempotent
	err = RemoveAll(t.Context(), def, repoA)
	require.NoError(t, err)
}

func TestSingleton(t *testing.T) {
	const key = "config"

	// setup returns two repositories sharing a remote, and a singleton definition
	setup := func(t *testing.T) (repository.Repo, repository.Repo, identity.Interface, entity.Resolvers, Definition) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)
		def.Namespace = "single"
		def.SingletonKey = key
		return repoA, repoB, id1, resolvers, def
	}

	create := func(t *testing.T, repo repository.Repo, author identity.Interface, def Definition, field string) *Entity {
		e := New(def)
		e.Append(newOp1(author, field))
		require.NoError(t, e.Commit(t.Context(), repo))
		return e
	}

	pull := func(t *testing.T, repo repository.Repo, author identity.Interface, resolvers entity.Resolvers, def Definition) []entity.MergeResult {
		_, err := Fetch(t.Context(), def, repo, "remote")
		require.NoError(t, err)
		var all []entity.MergeResult
		for result := range MergeAll(t.Context(), def, wrapper, repo, resolvers, "remote", author) {
			require.NoError(t, result.Err)
			all = append(all, result)
		}
		return all
	}

	readSingleton := func(t *testing.T, repo repository.Repo, resolvers entity.Resolvers, def Definition) *Foo {
		e, err := ReadSingleton(t.Context(), def, wrapper, repo, resolvers)
		require.NoError(t, err)
		return e
	}

	t.Run("commit and read", func(t *testing.T) {
		repoA, _, id1, resolvers, def := setup(t)

		_, err := ReadSingleton(t.Context(), def, wrapper, repoA, resolvers)
		require.True(t, entity.IsErrNotFound(err))

		e := create(t, repoA, id1, def, "foo")
		require.Equal(t, e.FirstOp().Id(), e.Id())

		// stored under the key, not the id
		commit, err := repoA.ResolveRef(t.Context(), def.Namespace, key)
		require.NoError(t, err)
		require.Equal(t, e.LastCommit(), commit)
		_, err = repoA.ResolveRef(t.Context(), def.Namespace, e.Id().String())
		require.ErrorIs(t, err, repository.ErrNotFound)

		read := readSingleton(t, repoA, resolvers, def)
		require.Equal(t, e.Id(), read.Id())
		require.Equal(t, e.Operations(), read.Operations())

		read.Append(newOp1(id1, "bar"))
		require.NoError(t, read.Commit(t.Context(), repoA))

		entities := allEntities(t, ReadAll(t.Context(), def, wrapper, repoA, resolvers))
		require.Len(t, entities, 1)
		require.Equal(t, e.Id(), entities[0].Id())
		require.Len(t, entities[0].Operations(), 2)
	})

	t.Run("not addressed by id", func(t *testing.T) {
		repoA, _, id1, resolvers, def := setup(t)
		e := create(t, repoA, id1, def, "foo")

		_, err := Read(t.Context(), def, wrapper, repoA, resolvers, e.Id())
		require.Error(t, err)
		require.Error(t, Remove(t.Context(), def, repoA, e.Id()))
		_, err = ListLocalIds(t.Context(), def, repoA)
		require.Error(t, err)
		_, err = repoA.ResolveRef(t.Context(), def.Namespace, key)
		require.NoError(t, err)

		// a regular Definition doesn't see the singleton reference as an entity
		notSingleton := def
		notSingleton.SingletonKey = ""
		_, err = Read(t.Context(), notSingleton, wrapper, repoA, resolvers, e.Id())
		require.True(t, entity.IsErrNotFound(err))
		ids, err := ListLocalIds(t.Context(), notSingleton, repoA)
		require.NoError(t, err)
		require.Empty(t, ids)
	})

	t.Run("a second creation is refused", func(t *testing.T) {
		repoA, _, id1, resolvers, def := setup(t)
		first := create(t, repoA, id1, def, "foo")

		second := New(def)
		second.Append(newOp1(id1, "bar"))
		require.ErrorIs(t, second.Commit(t.Context(), repoA), repository.ErrRefChanged)

		// the existing singleton is another Entity: repairing doesn't join it
		require.True(t, entity.IsErrNotFound(second.Repair(t.Context(), repoA, resolvers)))
		require.ErrorIs(t, second.Commit(t.Context(), repoA), repository.ErrRefChanged)

		read := readSingleton(t, repoA, resolvers, def)
		require.Equal(t, first.Id(), read.Id())
		require.Equal(t, first.Operations(), read.Operations())
	})

	t.Run("repair after a concurrent commit", func(t *testing.T) {
		repoA, _, id1, resolvers, def := setup(t)
		first := create(t, repoA, id1, def, "foo")

		other := readSingleton(t, repoA, resolvers, def)
		other.Append(newOp1(id1, "other"))
		require.NoError(t, other.Commit(t.Context(), repoA))

		first.Append(newOp1(id1, "pending"))
		require.ErrorIs(t, first.Commit(t.Context(), repoA), repository.ErrRefChanged)
		require.NoError(t, first.Repair(t.Context(), repoA, resolvers))
		require.NoError(t, first.Commit(t.Context(), repoA))

		read := readSingleton(t, repoA, resolvers, def)
		require.Equal(t, first.Id(), read.Id())
		require.Len(t, read.Operations(), 3)
	})

	t.Run("pull with the same root", func(t *testing.T) {
		repoA, repoB, id1, resolvers, def := setup(t)
		eA := create(t, repoA, id1, def, "foo")

		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		require.Equal(t, []entity.MergeResult{{Status: entity.MergeStatusNew}}, pull(t, repoB, id1, resolvers, def))

		// concurrent edition, joined by a merge commit
		eA.Append(newOp1(id1, "remote"))
		require.NoError(t, eA.Commit(t.Context(), repoA))
		eB := readSingleton(t, repoB, resolvers, def)
		eB.Append(newOp1(id1, "local"))
		require.NoError(t, eB.Commit(t.Context(), repoB))

		_, err = Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		require.Equal(t, []entity.MergeResult{{Status: entity.MergeStatusUpdated}}, pull(t, repoB, id1, resolvers, def))

		merged := readSingleton(t, repoB, resolvers, def)
		require.Equal(t, eA.Id(), merged.Id())
		require.Len(t, merged.Operations(), 3)

		// up to date
		require.Equal(t, []entity.MergeResult{{Status: entity.MergeStatusNothing}}, pull(t, repoB, id1, resolvers, def))
	})

	t.Run("pull fast-forward and local ahead", func(t *testing.T) {
		repoA, repoB, id1, resolvers, def := setup(t)
		eA := create(t, repoA, id1, def, "foo")

		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		require.Equal(t, []entity.MergeResult{{Status: entity.MergeStatusNew}}, pull(t, repoB, id1, resolvers, def))

		// the remote is ahead: fast-forward
		eA.Append(newOp1(id1, "remote"))
		require.NoError(t, eA.Commit(t.Context(), repoA))
		_, err = Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		require.Equal(t, []entity.MergeResult{{Status: entity.MergeStatusUpdated}}, pull(t, repoB, id1, resolvers, def))

		local, err := repoB.ResolveRef(t.Context(), def.Namespace, key)
		require.NoError(t, err)
		require.Equal(t, eA.LastCommit(), local)

		// the local is ahead: nothing changes
		eB := readSingleton(t, repoB, resolvers, def)
		eB.Append(newOp1(id1, "local"))
		require.NoError(t, eB.Commit(t.Context(), repoB))
		require.Equal(t, []entity.MergeResult{{Status: entity.MergeStatusNothing}}, pull(t, repoB, id1, resolvers, def))

		local, err = repoB.ResolveRef(t.Context(), def.Namespace, key)
		require.NoError(t, err)
		require.Equal(t, eB.LastCommit(), local)
	})

	t.Run("pull with another root is a conflict", func(t *testing.T) {
		repoA, repoB, id1, resolvers, def := setup(t)
		create(t, repoA, id1, def, "foo")
		eB := create(t, repoB, id1, def, "bar")

		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)

		all := pull(t, repoB, id1, resolvers, def)
		require.Len(t, all, 1)
		require.Equal(t, entity.MergeStatusConflict, all[0].Status)
		require.Empty(t, all[0].Id)

		// nothing changed locally
		local, err := repoB.ResolveRef(t.Context(), def.Namespace, key)
		require.NoError(t, err)
		require.Equal(t, eB.LastCommit(), local)

		// Pull reports it as a failure
		require.Error(t, Pull(t.Context(), def, wrapper, repoB, resolvers, "remote", id1))

		// pushing the other root is refused by the remote
		_, err = Push(t.Context(), def, repoB, "remote")
		require.Error(t, err)
	})

	t.Run("a replaced root is another entity", func(t *testing.T) {
		repoA, repoB, id1, resolvers, def := setup(t)
		eA := create(t, repoA, id1, def, "foo")
		eB := create(t, repoB, id1, def, "bar")

		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		_, err = Fetch(t.Context(), def, repoB, "remote")
		require.NoError(t, err)

		// B drops its own root for the remote one
		remote, err := repoB.ResolveTrackingRef(t.Context(), "remote", def.Namespace, key)
		require.NoError(t, err)
		require.NoError(t, repoB.UpdateRef(t.Context(), def.Namespace, key, eB.LastCommit(), remote))

		// the old one is gone, and can't follow
		eB.Append(newOp1(id1, "pending"))
		require.ErrorIs(t, eB.Commit(t.Context(), repoB), repository.ErrRefChanged)
		require.True(t, entity.IsErrNotFound(eB.Repair(t.Context(), repoB, resolvers)))

		read := readSingleton(t, repoB, resolvers, def)
		require.Equal(t, eA.Id(), read.Id())
		require.Len(t, read.Operations(), 1)
	})

	t.Run("other references in the namespace are ignored", func(t *testing.T) {
		repoA, repoB, id1, resolvers, def := setup(t)
		eA := create(t, repoA, id1, def, "foo")
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, "stray", "", eA.LastCommit()))

		entities := allEntities(t, ReadAll(t.Context(), def, wrapper, repoA, resolvers))
		require.Len(t, entities, 1)
		require.Equal(t, eA.Id(), entities[0].Id())

		// the stray reference is pushed along, and ignored on merge
		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		require.Equal(t, []entity.MergeResult{{Status: entity.MergeStatusNew}}, pull(t, repoB, id1, resolvers, def))
		_, err = repoB.ResolveRef(t.Context(), def.Namespace, "stray")
		require.ErrorIs(t, err, repository.ErrNotFound)

		require.NoError(t, RemoveAll(t.Context(), def, repoA))
		_, err = repoA.ResolveRef(t.Context(), def.Namespace, key)
		require.ErrorIs(t, err, repository.ErrNotFound)
		_, err = repoA.ResolveRef(t.Context(), def.Namespace, "stray")
		require.NoError(t, err)
	})

	t.Run("remove all", func(t *testing.T) {
		repoA, _, id1, resolvers, def := setup(t)
		create(t, repoA, id1, def, "foo")

		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)

		require.NoError(t, RemoveAll(t.Context(), def, repoA))

		_, err = ReadSingleton(t.Context(), def, wrapper, repoA, resolvers)
		require.True(t, entity.IsErrNotFound(err))
		_, err = repoA.ResolveTrackingRef(t.Context(), "remote", def.Namespace, key)
		require.ErrorIs(t, err, repository.ErrNotFound)

		// RemoveAll is idempotent
		require.NoError(t, RemoveAll(t.Context(), def, repoA))
	})

	t.Run("ReadSingleton needs a singleton", func(t *testing.T) {
		repoA, _, _, resolvers, def := setup(t)
		def.SingletonKey = ""
		_, err := ReadSingleton(t.Context(), def, wrapper, repoA, resolvers)
		require.Error(t, err)
	})
}

// A merge takes in a time only within reach of the local clocks, see readSince:
// a root or a merge commit isn't bounded by its parents. It witnesses the times of
// a remote Entity once it accepts it, and only then.
func TestMergeClocks(t *testing.T) {
	writePack := func(t *testing.T, def Definition, repo repository.Repo, author identity.Interface, createTime, editTime lamport.Time, ops []Operation, parents ...repository.Hash) repository.Hash {
		t.Helper()
		opp := &operationPack{Author: author, Operations: ops, CreateTime: createTime, EditTime: editTime}
		hash, err := opp.Write(t.Context(), def, repo, parents...)
		require.NoError(t, err)
		return hash
	}
	// sync pushes the entities of repoA to the remote, and merges them into repoB
	sync := func(t *testing.T, def Definition, repoA, repoB repository.Repo, resolvers entity.Resolvers, author identity.Interface) map[entity.Id]entity.MergeResult {
		t.Helper()
		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		_, err = Fetch(t.Context(), def, repoB, "remote")
		require.NoError(t, err)
		results := make(map[entity.Id]entity.MergeResult)
		for result := range MergeAll(t.Context(), def, wrapper, repoB, resolvers, "remote", author) {
			require.NoError(t, result.Err)
			results[result.Id] = result
		}
		return results
	}
	editTime := func(t *testing.T, def Definition, repo repository.Repo) lamport.Time {
		t.Helper()
		time, err := clockTime(repo, def.editClock())
		require.NoError(t, err)
		return time
	}
	createTime := func(t *testing.T, def Definition, repo repository.Repo) lamport.Time {
		t.Helper()
		time, err := clockTime(repo, def.creationClock())
		require.NoError(t, err)
		return time
	}

	t.Run("a root out of reach is rejected", func(t *testing.T) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		root := newOp1(id1, "foo")
		head := writePack(t, def, repoA, id1, 1, 3*maxClockJump, []Operation{root})
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), "", head))

		results := sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusInvalid, results[root.Id()].Status)
		require.Contains(t, results[root.Id()].Reason, "out of reach")
		_, err := repoB.ResolveRef(t.Context(), def.Namespace, root.Id().String())
		require.ErrorIs(t, err, repository.ErrNotFound)
		require.Less(t, editTime(t, def, repoB), lamport.Time(maxClockJump))
	})

	t.Run("a root within reach of the clock raised by an earlier merge is taken in", func(t *testing.T) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		// a root within reach, and a commit only bounded by its parent
		first := newOp1(id1, "foo")
		firstRoot := writePack(t, def, repoA, id1, 1, maxClockJump*9/10, []Operation{first})
		firstHead := writePack(t, def, repoA, id1, 0, maxClockJump*18/10, []Operation{newOp2(id1, "bar")}, firstRoot)
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, first.Id().String(), "", firstHead))
		results := sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusNew, results[first.Id()].Status, results[first.Id()].Reason)
		require.Equal(t, lamport.Time(maxClockJump*18/10), editTime(t, def, repoB))

		// a root out of reach of the clock B started with, within reach of it now
		second := newOp1(id1, "baz")
		secondRoot := writePack(t, def, repoA, id1, 2, maxClockJump*27/10, []Operation{second})
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, second.Id().String(), "", secondRoot))
		results = sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusNew, results[second.Id()].Status, results[second.Id()].Reason)
		require.Equal(t, lamport.Time(maxClockJump*27/10), editTime(t, def, repoB))
	})

	t.Run("a merge commit out of reach is rejected", func(t *testing.T) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		root := newOp1(id1, "foo")
		rootCommit := writePack(t, def, repoA, id1, 1, 1, []Operation{root})
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), "", rootCommit))
		results := sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusNew, results[root.Id()].Status, results[root.Id()].Reason)

		// two branches, joined by a merge commit far ahead
		left := writePack(t, def, repoA, id1, 0, 2, []Operation{newOp2(id1, "left")}, rootCommit)
		right := writePack(t, def, repoA, id1, 0, 3, []Operation{newOp2(id1, "right")}, rootCommit)
		merged := writePack(t, def, repoA, id1, 0, 3*maxClockJump, nil, left, right)
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), rootCommit, merged))

		results = sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusInvalid, results[root.Id()].Status)
		require.Contains(t, results[root.Id()].Reason, "out of reach")
		head, err := repoB.ResolveRef(t.Context(), def.Namespace, root.Id().String())
		require.NoError(t, err)
		require.Equal(t, rootCommit, head)
		require.Less(t, editTime(t, def, repoB), lamport.Time(maxClockJump))
	})

	t.Run("a creation time on a child commit is rejected", func(t *testing.T) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		// a child bounded by its parent for the edit time, but carrying a creation
		// time far ahead, which only the root records
		root := newOp1(id1, "foo")
		rootCommit := writePack(t, def, repoA, id1, 1, 1, []Operation{root})
		child := writePack(t, def, repoA, id1, 3*maxClockJump, 2, []Operation{newOp2(id1, "bar")}, rootCommit)
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), "", child))

		results := sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusInvalid, results[root.Id()].Status)
		require.Contains(t, results[root.Id()].Reason, "creation lamport time on a non-root commit")
		_, err := repoB.ResolveRef(t.Context(), def.Namespace, root.Id().String())
		require.ErrorIs(t, err, repository.ErrNotFound)
		require.Less(t, createTime(t, def, repoB), lamport.Time(maxClockJump))
	})

	t.Run("a remote taken in is witnessed", func(t *testing.T) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		// new
		root := newOp1(id1, "foo")
		rootCommit := writePack(t, def, repoA, id1, 50, 100, []Operation{root})
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), "", rootCommit))
		results := sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusNew, results[root.Id()].Status, results[root.Id()].Reason)
		require.Equal(t, lamport.Time(50), createTime(t, def, repoB))
		require.Equal(t, lamport.Time(100), editTime(t, def, repoB))

		// fast-forward
		child := writePack(t, def, repoA, id1, 0, 200, []Operation{newOp2(id1, "bar")}, rootCommit)
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), rootCommit, child))
		results = sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusUpdated, results[root.Id()].Status, results[root.Id()].Reason)
		require.Equal(t, lamport.Time(200), editTime(t, def, repoB))

		// merge commit: B edits on its own, behind a further edit of A
		eB, err := Read(t.Context(), def, wrapper, repoB, resolvers, root.Id())
		require.NoError(t, err)
		eB.Append(newOp2(id1, "local"))
		require.NoError(t, eB.Commit(t.Context(), repoB))
		remoteHead := writePack(t, def, repoA, id1, 0, 300, []Operation{newOp2(id1, "remote")}, child)
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), child, remoteHead))
		results = sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusUpdated, results[root.Id()].Status, results[root.Id()].Reason)
		// the merge commit comes after both of its parents
		merged, err := Read(t.Context(), def, wrapper, repoB, resolvers, root.Id())
		require.NoError(t, err)
		require.Equal(t, lamport.Time(301), merged.EditLamportTime())
	})

	// the clocks of a repository without entities start at 1

	t.Run("a remote with an invalid operation leaves the clocks unchanged", func(t *testing.T) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		root := newOp1(id1, "foo")
		rootCommit := writePack(t, def, repoA, id1, 50, 100, []Operation{root})
		head := writePack(t, def, repoA, id1, 0, 200, []Operation{newOp1(id1, invalidField1)}, rootCommit)
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), "", head))

		results := sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusInvalid, results[root.Id()].Status)
		require.Contains(t, results[root.Id()].Reason, "field_1 is invalid")
		require.Equal(t, lamport.Time(1), createTime(t, def, repoB))
		require.Equal(t, lamport.Time(1), editTime(t, def, repoB))
	})

	t.Run("a remote with no common history leaves the clocks unchanged", func(t *testing.T) {
		repoA, repoB, _, id1, _, resolvers, def := makeTestContextRemote(t)

		// the same first operation in two root commits, as their times differ
		root := newOp1(id1, "foo")
		remoteRoot := writePack(t, def, repoA, id1, 50, 100, []Operation{root})
		require.NoError(t, repoA.UpdateRef(t.Context(), def.Namespace, root.Id().String(), "", remoteRoot))
		localRoot := writePack(t, def, repoB, id1, 1, 1, []Operation{root})
		require.NoError(t, repoB.UpdateRef(t.Context(), def.Namespace, root.Id().String(), "", localRoot))

		results := sync(t, def, repoA, repoB, resolvers, id1)
		require.Equal(t, entity.MergeStatusConflict, results[root.Id()].Status, results[root.Id()].Reason)
		require.Equal(t, lamport.Time(1), createTime(t, def, repoB))
		require.Equal(t, lamport.Time(1), editTime(t, def, repoB))
	})
}
