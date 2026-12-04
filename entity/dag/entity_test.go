package dag

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/lamport"
)

func TestWriteRead(t *testing.T) {
	repo, id1, id2, resolver, def := makeTestContext()

	entity := wrapper(New(def))
	require.False(t, entity.NeedCommit())

	entity.Append(newOp1(id1, "foo"))
	entity.Append(newOp2(id1, "bar"))

	require.True(t, entity.NeedCommit())
	require.NoError(t, entity.CommitAsNeeded(t.Context(), repo))
	require.False(t, entity.NeedCommit())

	entity.Append(newOp2(id2, "foobar"))
	require.True(t, entity.NeedCommit())
	require.NoError(t, entity.CommitAsNeeded(t.Context(), repo))
	require.False(t, entity.NeedCommit())

	read, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)

	assertEqualEntities(t, entity.Entity, read.Entity)
}

func TestWriteReadMultipleAuthor(t *testing.T) {
	repo, id1, id2, resolver, def := makeTestContext()

	entity := wrapper(New(def))

	entity.Append(newOp1(id1, "foo"))
	entity.Append(newOp2(id2, "bar"))

	require.NoError(t, entity.CommitAsNeeded(t.Context(), repo))

	entity.Append(newOp2(id1, "foobar"))
	require.NoError(t, entity.CommitAsNeeded(t.Context(), repo))

	read, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)

	assertEqualEntities(t, entity.Entity, read.Entity)
}

// A ref must point to the Entity it is named after.
func TestReadIdMismatch(t *testing.T) {
	repo, id1, _, resolver, def := makeTestContext()

	e1 := wrapper(New(def))
	e1.Append(newOp1(id1, "foo"))
	require.NoError(t, e1.Commit(t.Context(), repo))

	e2 := wrapper(New(def))
	e2.Append(newOp1(id1, "bar"))
	require.NoError(t, e2.Commit(t.Context(), repo))

	// the ref of e1 now points to the data of e2
	require.NoError(t, repo.UpdateRef(t.Context(), def.Namespace, e1.Id().String(), e1.lastCommit, e2.lastCommit))

	_, err := Read(t.Context(), def, wrapper, repo, resolver, e1.Id())
	require.ErrorContains(t, err, "doesn't match its id")

	var readAllErr error
	for streamed := range ReadAll(t.Context(), def, wrapper, repo, resolver) {
		if streamed.Err != nil {
			readAllErr = streamed.Err
		}
	}
	require.ErrorContains(t, readAllErr, "doesn't match its id")
}

func TestReadInvalidOperation(t *testing.T) {
	for _, tc := range []struct {
		name             string
		validatePosition func(op Operation, isRoot bool) error
		field1           string
		reason           string
	}{
		{name: "invalid in itself", field1: invalidField1, reason: "field_1 is invalid"},
		{name: "invalid at its position", validatePosition: rootOp1, field1: "bar", reason: "only one op1 allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, id1, _, resolvers, def := makeTestContext()
			def.ValidatePosition = tc.validatePosition

			e := New(def)
			e.Append(newOp1(id1, "foo"))
			require.NoError(t, e.Commit(t.Context(), repo))
			writeInvalid(t, def, repo, e, newOp1(id1, tc.field1))

			// the invalid operation is kept, flagged
			read, err := Read(t.Context(), def, wrapper, repo, resolvers, e.Id())
			require.NoError(t, err)
			ops := read.Operations()
			require.Len(t, ops, 2)
			require.NoError(t, ops[0].Invalid())
			require.ErrorContains(t, ops[1].Invalid(), tc.reason)
			require.Equal(t, tc.field1, ops[1].(*op1).Field1)

			// it was judged when taken in: an operation is committed after it all the same
			read.Append(newOp2(id1, "baz"))
			require.NoError(t, read.Commit(t.Context(), repo))

			read, err = Read(t.Context(), def, wrapper, repo, resolvers, e.Id())
			require.NoError(t, err)
			ops = read.Operations()
			require.Len(t, ops, 3)
			require.Error(t, ops[1].Invalid())
			require.NoError(t, ops[2].Invalid())
		})
	}

	t.Run("invalid at its position, in the first pack", func(t *testing.T) {
		repo, id1, _, resolvers, def := makeTestContext()
		def.ValidatePosition = rootOp1

		first := newOp1(id1, "foo")
		opp := &operationPack{Author: id1, Operations: []Operation{first, newOp1(id1, "bar")}, CreateTime: 1, EditTime: 1}
		hash, err := opp.Write(t.Context(), def, repo)
		require.NoError(t, err)
		require.NoError(t, repo.UpdateRef(t.Context(), def.Namespace, first.Id().String(), "", hash))

		read, err := Read(t.Context(), def, wrapper, repo, resolvers, first.Id())
		require.NoError(t, err)
		ops := read.Operations()
		require.Len(t, ops, 2)
		require.NoError(t, ops[0].Invalid())
		require.ErrorContains(t, ops[1].Invalid(), "only one op1 allowed")
	})
}

func TestReadInvalidFirstOperation(t *testing.T) {
	// without a valid first operation, the entity has no state to start from
	for _, tc := range []struct {
		name             string
		validatePosition func(op Operation, isRoot bool) error
		first            func(author identity.Interface) Operation
		err              string
	}{
		{
			name:  "invalid in itself",
			first: func(author identity.Interface) Operation { return newOp1(author, invalidField1) },
			err:   "the first operation of the foo is invalid",
		},
		{
			name:             "root invalid at its position",
			validatePosition: rootOp1,
			first:            func(author identity.Interface) Operation { return newOp2(author, "foo") },
			err:              "the first operation of the foo is invalid: a foo starts with an op1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, id1, _, resolvers, def := makeTestContext()
			def.ValidatePosition = tc.validatePosition

			first := tc.first(id1)
			opp := &operationPack{Author: id1, Operations: []Operation{first}, CreateTime: 1, EditTime: 1}
			hash, err := opp.Write(t.Context(), def, repo)
			require.NoError(t, err)
			require.NoError(t, repo.UpdateRef(t.Context(), def.Namespace, first.Id().String(), "", hash))

			_, err = Read(t.Context(), def, wrapper, repo, resolvers, first.Id())
			require.ErrorContains(t, err, tc.err)
		})
	}
}

func TestCommitStaleCopy(t *testing.T) {
	repo, id1, _, resolver, def := makeTestContext()

	entity := wrapper(New(def))
	entity.Append(newOp1(id1, "foo"))
	require.NoError(t, entity.Commit(t.Context(), repo))

	copy1, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)
	copy2, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)
	expected, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)

	copy1.Append(newOp2(id1, "first"))
	require.NoError(t, copy1.Commit(t.Context(), repo))

	op := newOp2(id1, "second")
	copy2.Append(op)
	expected.Append(op)
	require.ErrorIs(t, copy2.Commit(t.Context(), repo), repository.ErrRefChanged)

	// the stale copy is left untouched, with its operation still pending
	require.True(t, copy2.NeedCommit())
	assertEqualEntities(t, expected.Entity, copy2.Entity)

	read, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)
	assertEqualEntities(t, copy1.Entity, read.Entity)
}

// LastCommit follows the reference, and only moves with it.
func TestLastCommit(t *testing.T) {
	repo, id1, _, resolver, def := makeTestContext()

	requireRef := func(t *testing.T, e *Foo) {
		t.Helper()
		ref, err := repo.ResolveRef(t.Context(), def.Namespace, e.Id().String())
		require.NoError(t, err)
		require.Equal(t, ref, e.LastCommit())
	}

	entity := wrapper(New(def))
	require.Empty(t, entity.LastCommit())

	entity.Append(newOp1(id1, "foo"))
	require.Empty(t, entity.LastCommit())
	require.NoError(t, entity.Commit(t.Context(), repo))
	requireRef(t, entity)

	read, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)
	requireRef(t, read)

	// pending operations don't move it
	entity.Append(newOp2(id1, "bar"))
	requireRef(t, entity)
	require.NoError(t, entity.Commit(t.Context(), repo))
	requireRef(t, entity)

	// neither does a failed commit
	read.Append(newOp2(id1, "stale"))
	lastCommit := read.LastCommit()
	require.ErrorIs(t, read.Commit(t.Context(), repo), repository.ErrRefChanged)
	require.Equal(t, lastCommit, read.LastCommit())
}

// failingCommitRepo fails the failAt-th call to StoreCommit
type failingCommitRepo struct {
	repository.Repo
	failAt int
	calls  int
}

func (r *failingCommitRepo) StoreCommit(ctx context.Context, treeHash repository.Hash, parents ...repository.Hash) (repository.Hash, error) {
	r.calls++
	if r.calls == r.failAt {
		return "", errors.New("store commit failed")
	}
	return r.Repo.StoreCommit(ctx, treeHash, parents...)
}

func TestCommitFailureMidway(t *testing.T) {
	repo, id1, id2, resolver, def := makeTestContext()

	entity := wrapper(New(def))
	entity.Append(newOp1(id1, "foo"))
	require.NoError(t, entity.Commit(t.Context(), repo))

	expected, err := Read(t.Context(), def, wrapper, repo, resolver, entity.Id())
	require.NoError(t, err)

	// two authors means two commits, the second one fails
	op1, op2 := newOp2(id1, "bar"), newOp2(id2, "foobar")
	entity.Append(op1)
	entity.Append(op2)
	expected.Append(op1)
	expected.Append(op2)

	failing := &failingCommitRepo{Repo: repo, failAt: 2}
	require.Error(t, entity.Commit(t.Context(), failing))
	require.Equal(t, 2, failing.calls)

	require.True(t, entity.NeedCommit())
	assertEqualEntities(t, expected.Entity, entity.Entity)

	require.NoError(t, entity.Commit(t.Context(), repo))
}

// git-bug never writes a merge commit with a parent that is also an ancestor of its
// other parent, and such a DAG must be rejected. Reading it must never panic, even
// when crafted so that a commit other than the root passes the root checks.
//
//	root <- X <- A <- merge
//	  ^               |
//	  +---------------+
func TestReadMergeWithAncestorParent(t *testing.T) {
	for _, tc := range []struct {
		name string
		// whether X carries the root operation and a creation time
		craftedX bool
		err      string
	}{
		{"plain", false, "merge commit with a parent that is an ancestor of another"},
		// rejected before reaching the merge
		{"crafted", true, "duplicate operation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, id1, _, resolver, def := makeTestContext()

			rootOp := newOp1(id1, "root")
			e := wrapper(New(def))
			e.Append(rootOp)
			require.NoError(t, e.Commit(t.Context(), repo))
			root := e.LastCommit()

			xPack := &operationPack{
				Author:     id1,
				Operations: []Operation{newOp2(id1, "x")},
				EditTime:   e.EditLamportTime() + 1,
			}
			if tc.craftedX {
				xPack.Operations = []Operation{rootOp}
				xPack.CreateTime = e.CreateLamportTime()
			}
			x, err := xPack.Write(t.Context(), def, repo, root)
			require.NoError(t, err)

			a, err := (&operationPack{
				Author:     id1,
				Operations: []Operation{newOp2(id1, "a")},
				EditTime:   e.EditLamportTime() + 2,
			}).Write(t.Context(), def, repo, x)
			require.NoError(t, err)

			merge, err := (&operationPack{
				Author:   id1,
				EditTime: e.EditLamportTime() + 3,
			}).Write(t.Context(), def, repo, a, root)
			require.NoError(t, err)
			require.NoError(t, repo.UpdateRef(t.Context(), def.Namespace, e.Id().String(), root, merge))

			require.NotPanics(t, func() {
				_, err = Read(t.Context(), def, wrapper, repo, resolver, e.Id())
			})

			require.ErrorContains(t, err, tc.err)
		})
	}
}

// countingRepo counts the calls to ReadCommit
type countingRepo struct {
	repository.Repo
	reads int
}

func (r *countingRepo) ReadCommit(ctx context.Context, hash repository.Hash) (repository.Commit, error) {
	r.reads++
	return r.Repo.ReadCommit(ctx, hash)
}

func TestCommitOperations(t *testing.T) {
	t.Run("pending first operation", func(t *testing.T) {
		repo, id1, _, resolver, def := makeTestContext()

		e := wrapper(New(def))
		create := newOp1(id1, "foo")
		e.Append(create)

		require.Error(t, e.CommitOperations(t.Context(), repo, []Operation{newOp2(id1, "bar")}))
		require.Equal(t, []Operation{create}, e.Operations())
		require.Empty(t, e.LastCommit())

		_, err := Read(t.Context(), def, wrapper, repo, resolver, create.Id())
		require.True(t, entity.IsErrNotFound(err))
	})

	t.Run("new entity", func(t *testing.T) {
		repo, id1, id2, resolver, def := makeTestContext()

		e := wrapper(New(def))
		require.Equal(t, entity.UnsetId, e.Id())

		// the id is the one of the first operation, known before it's written
		create := newOp1(id1, "foo")
		id := create.Id()
		ops := []Operation{create, newOp2(id1, "bar"), newOp2(id2, "foobar")}
		require.NoError(t, e.CommitOperations(t.Context(), repo, ops))
		require.Equal(t, id, e.Id())
		require.Equal(t, opIds(ops), opIds(e.Operations()))

		// committed with the edit time of their pack, one per author
		committed := e.Operations()
		require.Equal(t, committed[0].EditTime(), committed[1].EditTime())
		require.Equal(t, committed[1].EditTime()+1, committed[2].EditTime())
		require.Equal(t, e.EditLamportTime(), committed[2].EditTime())
		// the operations given are left untouched
		require.Zero(t, ops[0].EditTime())

		// one operation pack per author
		last, err := repo.ReadCommit(t.Context(), e.LastCommit())
		require.NoError(t, err)
		require.Len(t, last.Parents, 1)
		first, err := repo.ReadCommit(t.Context(), last.Parents[0])
		require.NoError(t, err)
		require.Empty(t, first.Parents)

		read, err := Read(t.Context(), def, wrapper, repo, resolver, id)
		require.NoError(t, err)
		assertEqualEntities(t, e.Entity, read.Entity)
	})
}

func TestCommitRefusesInvalidOperation(t *testing.T) {
	t.Run("invalid in itself", func(t *testing.T) {
		repo, id1, _, _, def := makeTestContext()

		e := New(def)
		e.Append(newOp1(id1, invalidField1))
		require.ErrorContains(t, e.Commit(t.Context(), repo), "field_1 is invalid")
	})

	t.Run("root invalid at its position", func(t *testing.T) {
		repo, id1, _, _, def := makeTestContext()
		def.ValidatePosition = rootOp1

		e := New(def)
		e.Append(newOp2(id1, "foo"))
		require.ErrorContains(t, e.Commit(t.Context(), repo), "a foo starts with an op1")
	})

	t.Run("invalid at its position", func(t *testing.T) {
		repo, id1, _, _, def := makeTestContext()
		def.ValidatePosition = rootOp1

		// in the same commit
		e := New(def)
		e.Append(newOp1(id1, "foo"))
		e.Append(newOp1(id1, "bar"))
		require.ErrorContains(t, e.Commit(t.Context(), repo), "only one op1 allowed")

		// in a later one
		e = New(def)
		e.Append(newOp1(id1, "foo"))
		require.NoError(t, e.Commit(t.Context(), repo))
		e.Append(newOp1(id1, "bar"))
		require.ErrorContains(t, e.Commit(t.Context(), repo), "only one op1 allowed")
	})
}

// Repair reloads the committed state after the ref moved, so that the pending
// or write-through operations can be committed on top of it.
func TestRepair(t *testing.T) {
	// setup returns a stale copy of an entity, and the up-to-date one
	setup := func(t *testing.T) (repository.Repo, entity.Resolvers, Definition, *Foo, *Foo, identity.Interface, identity.Interface) {
		repo, id1, id2, resolver, def := makeTestContext()

		e := wrapper(New(def))
		e.Append(newOp1(id1, "foo"))
		require.NoError(t, e.Commit(t.Context(), repo))

		stale, err := Read(t.Context(), def, wrapper, repo, resolver, e.Id())
		require.NoError(t, err)

		e.Append(newOp2(id1, "moved"))
		require.NoError(t, e.Commit(t.Context(), repo))

		return repo, resolver, def, stale, e, id1, id2
	}

	requireUnchanged := func(t *testing.T, e *Foo, f func()) {
		t.Helper()
		ops, lastCommit := e.Operations(), e.LastCommit()
		createTime, editTime := e.CreateLamportTime(), e.EditLamportTime()
		f()
		require.Equal(t, ops, e.Operations())
		require.Equal(t, lastCommit, e.LastCommit())
		require.Equal(t, createTime, e.CreateLamportTime())
		require.Equal(t, editTime, e.EditLamportTime())
	}

	t.Run("nothing moved", func(t *testing.T) {
		repo, resolver, _, _, moved, _, _ := setup(t)

		counting := &countingRepo{Repo: repo}
		requireUnchanged(t, moved, func() {
			require.NoError(t, moved.Repair(t.Context(), counting, resolver))
		})
		require.Zero(t, counting.reads)
	})

	t.Run("not found", func(t *testing.T) {
		repo, id1, _, resolver, def := makeTestContext()

		e := wrapper(New(def))
		e.Append(newOp1(id1, "foo"))
		require.True(t, entity.IsErrNotFound(e.Repair(t.Context(), repo, resolver)))
		require.True(t, e.NeedCommit())
	})

	t.Run("pending operations", func(t *testing.T) {
		repo, resolver, def, stale, moved, id1, _ := setup(t)

		op := newOp2(id1, "pending")
		stale.Append(op)
		require.ErrorIs(t, stale.Commit(t.Context(), repo), repository.ErrRefChanged)

		require.NoError(t, stale.Repair(t.Context(), repo, resolver))
		require.Equal(t, moved.LastCommit(), stale.LastCommit())
		require.True(t, stale.NeedCommit())
		require.NoError(t, stale.Commit(t.Context(), repo))

		read, err := Read(t.Context(), def, wrapper, repo, resolver, stale.Id())
		require.NoError(t, err)
		require.Equal(t, opIds(append(moved.Operations(), op)), opIds(read.Operations()))
		assertEqualEntities(t, stale.Entity, read.Entity)
	})

	t.Run("write-through operations", func(t *testing.T) {
		repo, resolver, def, stale, moved, id1, _ := setup(t)

		pending := newOp2(id1, "pending")
		stale.Append(pending)

		op := newOp2(id1, "write-through")
		require.ErrorIs(t, stale.CommitOperations(t.Context(), repo, []Operation{op}), repository.ErrRefChanged)

		require.NoError(t, stale.Repair(t.Context(), repo, resolver))
		require.NoError(t, stale.CommitOperations(t.Context(), repo, []Operation{op}))

		// the pending operation is still there
		require.True(t, stale.NeedCommit())
		require.Equal(t, opIds(append(moved.Operations(), op, pending)), opIds(stale.Operations()))

		read, err := Read(t.Context(), def, wrapper, repo, resolver, stale.Id())
		require.NoError(t, err)
		require.Equal(t, opIds(append(moved.Operations(), op)), opIds(read.Operations()))
	})

	// Only the new commits are read when they descend from the last known one.
	t.Run("incremental", func(t *testing.T) {
		repo, resolver, def, stale, moved, id1, id2 := setup(t)

		// two authors means two commits, plus one, plus the one from setup
		moved.Append(newOp2(id2, "a"))
		moved.Append(newOp2(id1, "b"))
		require.NoError(t, moved.Commit(t.Context(), repo))
		moved.Append(newOp2(id2, "c"))
		require.NoError(t, moved.Commit(t.Context(), repo))

		counting := &countingRepo{Repo: repo}
		require.NoError(t, stale.Repair(t.Context(), counting, resolver))
		require.Equal(t, 4, counting.reads)

		read, err := Read(t.Context(), def, wrapper, repo, resolver, stale.Id())
		require.NoError(t, err)
		assertEqualEntities(t, read.Entity, stale.Entity)
		assertEqualEntities(t, moved.Entity, stale.Entity)
	})

	// A merge whose branches both descend from the last known commit can still
	// be read incrementally.
	t.Run("incremental merge", func(t *testing.T) {
		repo, resolver, def, stale, moved, id1, id2 := setup(t)

		// a concurrent branch, forked from the stale state
		branch, err := (&operationPack{
			Author:     id2,
			Operations: []Operation{newOp2(id2, "branch")},
			EditTime:   stale.EditLamportTime() + 1,
		}).Write(t.Context(), def, repo, stale.LastCommit())
		require.NoError(t, err)

		merge, err := (&operationPack{
			Author:   id1,
			EditTime: moved.EditLamportTime() + 1,
		}).Write(t.Context(), def, repo, moved.LastCommit(), branch)
		require.NoError(t, err)
		require.NoError(t, repo.UpdateRef(t.Context(), def.Namespace, moved.Id().String(), moved.LastCommit(), merge))

		// the merge, and both branches
		counting := &countingRepo{Repo: repo}
		require.NoError(t, stale.Repair(t.Context(), counting, resolver))
		require.Equal(t, 3, counting.reads)

		read, err := Read(t.Context(), def, wrapper, repo, resolver, stale.Id())
		require.NoError(t, err)
		require.Len(t, read.Operations(), 3)
		assertEqualEntities(t, read.Entity, stale.Entity)
	})

	// A merge brings operations ordered in the middle of the known ones, which
	// requires to read everything again.
	t.Run("diverged history", func(t *testing.T) {
		repoA, repoB, _, id1, id2, resolver, def := makeTestContextRemote(t)

		eA := wrapper(New(def))
		eA.Append(newOp1(id1, "foo"))
		require.NoError(t, eA.Commit(t.Context(), repoA))
		_, err := Push(t.Context(), def, repoA, "remote")
		require.NoError(t, err)
		require.NoError(t, Pull(t.Context(), def, wrapper, repoB, resolver, "remote", id2))

		eB, err := Read(t.Context(), def, wrapper, repoB, resolver, eA.Id())
		require.NoError(t, err)
		eB.Append(newOp2(id2, "from B"))
		require.NoError(t, eB.Commit(t.Context(), repoB))
		_, err = Push(t.Context(), def, repoB, "remote")
		require.NoError(t, err)

		eA.Append(newOp2(id1, "from A"))
		require.NoError(t, eA.Commit(t.Context(), repoA))

		// merge moves the ref of repoA behind eA's back
		require.NoError(t, Pull(t.Context(), def, wrapper, repoA, resolver, "remote", id1))
		ref, err := repoA.ResolveRef(t.Context(), def.Namespace, eA.Id().String())
		require.NoError(t, err)
		head, err := repoA.ReadCommit(t.Context(), ref)
		require.NoError(t, err)
		require.Len(t, head.Parents, 2)

		require.NoError(t, eA.Repair(t.Context(), repoA, resolver))

		read, err := Read(t.Context(), def, wrapper, repoA, resolver, eA.Id())
		require.NoError(t, err)
		require.Len(t, read.Operations(), 3)
		assertEqualEntities(t, read.Entity, eA.Entity)
	})

	t.Run("invalid new data", func(t *testing.T) {
		// a forged commit is added on top of the moved entity
		type forge struct {
			ops      []Operation
			editTime lamport.Time
			parents  []repository.Hash
		}
		for _, tc := range []struct {
			name  string
			forge func(stale, moved *Foo, id1 identity.Interface) forge
			err   string
		}{
			{"clock not after parent", func(stale, moved *Foo, id1 identity.Interface) forge {
				return forge{[]Operation{newOp1(id1, "forged")}, moved.EditLamportTime(), []repository.Hash{moved.LastCommit()}}
			}, "lamport clock ordering doesn't match the DAG"},
			{"clock too far", func(stale, moved *Foo, id1 identity.Interface) forge {
				return forge{[]Operation{newOp1(id1, "forged")}, moved.EditLamportTime() + 2_000_000, []repository.Hash{moved.LastCommit()}}
			}, "lamport clock jumping too far"},
			// the known root operation, stored again
			{"duplicate operation", func(stale, moved *Foo, id1 identity.Interface) forge {
				return forge{[]Operation{stale.FirstOp()}, moved.EditLamportTime() + 1, []repository.Hash{moved.LastCommit()}}
			}, "duplicate operation"},
			// the last known commit is an ancestor of the moved one
			{"merge with ancestor parent", func(stale, moved *Foo, id1 identity.Interface) forge {
				return forge{nil, moved.EditLamportTime() + 1, []repository.Hash{moved.LastCommit(), stale.LastCommit()}}
			}, "merge commit with a parent that is an ancestor of another"},
			{"merge with the same parent twice", func(stale, moved *Foo, id1 identity.Interface) forge {
				return forge{nil, moved.EditLamportTime() + 1, []repository.Hash{moved.LastCommit(), moved.LastCommit()}}
			}, "merge commit with a parent that is an ancestor of another"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				repo, resolver, _, stale, moved, id1, _ := setup(t)

				f := tc.forge(stale, moved, id1)
				opp := &operationPack{
					Author:     id1,
					Operations: f.ops,
					EditTime:   f.editTime,
				}
				forged, err := opp.Write(t.Context(), stale.Definition, repo, f.parents...)
				require.NoError(t, err)
				require.NoError(t, repo.UpdateRef(t.Context(), stale.Namespace, stale.Id().String(), moved.LastCommit(), forged))

				requireUnchanged(t, stale, func() {
					require.ErrorContains(t, stale.Repair(t.Context(), repo, resolver), tc.err)
				})
			})
		}
	})

	t.Run("concurrent readers", func(t *testing.T) {
		repo, resolver, _, stale, moved, id1, _ := setup(t)

		var wg sync.WaitGroup
		done := make(chan struct{})
		for range 4 {
			wg.Go(func() {
				for {
					select {
					case <-done:
						return
					default:
					}
					_ = stale.Operations()
					_ = stale.Id()
					_ = stale.LastCommit()
					_ = stale.NeedCommit()
					_ = stale.EditLamportTime()
				}
			})
		}

		for i := range 5 {
			moved.Append(newOp2(id1, fmt.Sprintf("moved %d", i)))
			require.NoError(t, moved.Commit(t.Context(), repo))

			stale.Append(newOp2(id1, fmt.Sprintf("stale %d", i)))
			require.ErrorIs(t, stale.Commit(t.Context(), repo), repository.ErrRefChanged)
			require.NoError(t, stale.Repair(t.Context(), repo, resolver))
			require.NoError(t, stale.Commit(t.Context(), repo))
			require.NoError(t, moved.Repair(t.Context(), repo, resolver))
		}

		close(done)
		wg.Wait()

		assertEqualEntities(t, moved.Entity, stale.Entity)
	})
}

func TestAncestors(t *testing.T) {
	ancestors := func(op Operation) []entity.Id {
		return opIds(slices.Collect(op.Ancestors()))
	}
	// the operations of an entity, pending ones included, are indexed 0, 1, 2… in order
	requireIndexes := func(t *testing.T, ops []Operation) {
		t.Helper()
		for i, op := range ops {
			require.Equal(t, i, op.totalOrderIndex(), "index of %s", op.Id())
		}
	}

	// Two packs, root and a by one author, b by another, then c and d pending.
	t.Run("linear", func(t *testing.T) {
		repo, id1, id2, resolvers, def := makeTestContext()
		root, a, b := newOp1(id1, "root"), newOp2(id1, "a"), newOp2(id2, "b")
		e := wrapper(New(def))
		e.Append(root)
		e.Append(a)
		e.Append(b)
		require.NoError(t, e.Commit(t.Context(), repo))
		c, d := newOp2(id1, "c"), newOp2(id1, "d")
		e.Append(c)
		e.Append(d)

		want := [][]Operation{nil, {root}, {a, root}, {b, a, root}, {c, b, a, root}}
		requireAncestors := func(ops []Operation) {
			t.Helper()
			for i, op := range ops {
				require.Equal(t, opIds(want[i]), ancestors(op), "ancestors of %d", i)
			}
		}

		// pending operations are linked when appended
		requireAncestors(e.Operations())
		requireIndexes(t, e.Operations())
		requireAncestors([]Operation{root, a, b, c, d})

		read, err := Read(t.Context(), def, wrapper, repo, resolvers, e.Id())
		require.NoError(t, err)
		requireAncestors(read.Operations())
		requireIndexes(t, read.Operations())

		require.NoError(t, e.Commit(t.Context(), repo))
		requireAncestors(e.Operations())
		requireIndexes(t, e.Operations())
	})

	// The root, then two sides: x then t and b, and y, with an empty merge A of x
	// and y. Both sides are merged in F, then n follows:
	//
	//	root ── x ── t ── b ─────── F ── n
	//	  │     └─────── A ────────┘
	//	  └── y ───────┘
	//
	// A passes on x and y, but b descends from x: n is made on top of b and y only.
	// The ancestors come in reverse total order, whatever their distance: x is
	// further from n than root is, but comes after it.
	t.Run("merge", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			bFirst bool
		}{
			{"b side first", true},
			{"b side last", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				repo, id1, _, resolvers, def := makeTestContext()
				root := newOp1(id1, "root")
				e := wrapper(New(def))
				e.Append(root)
				require.NoError(t, e.Commit(t.Context(), repo))
				base, rootCommit := e.EditLamportTime(), e.LastCommit()

				write := func(editTime lamport.Time, ops []Operation, parents ...repository.Hash) repository.Hash {
					t.Helper()
					pack := &operationPack{Author: id1, Operations: ops, EditTime: editTime}
					hash, err := pack.Write(t.Context(), def, repo, parents...)
					require.NoError(t, err)
					return hash
				}
				x, y, t1, b, n := newOp2(id1, "x"), newOp2(id1, "y"), newOp2(id1, "t"), newOp2(id1, "b"), newOp2(id1, "n")
				xCommit := write(base+1, []Operation{x}, rootCommit)
				yCommit := write(base+2, []Operation{y}, rootCommit)
				aCommit := write(base+3, nil, xCommit, yCommit)
				tCommit := write(base+2, []Operation{t1}, xCommit)
				bCommit := write(base+3, []Operation{b}, tCommit)
				merged := []repository.Hash{aCommit, bCommit}
				if tc.bFirst {
					slices.Reverse(merged)
				}
				fCommit := write(base+4, nil, merged...)
				nCommit := write(base+5, []Operation{n}, fCommit)
				require.NoError(t, repo.UpdateRef(t.Context(), def.Namespace, e.Id().String(), rootCommit, nCommit))

				read, err := Read(t.Context(), def, wrapper, repo, resolvers, e.Id())
				require.NoError(t, err)

				// t and y, at the same edit time, come in the order of their packs
				index := func(op Operation) int {
					return slices.IndexFunc(read.Operations(), func(other Operation) bool { return other.Id() == op.Id() })
				}
				ty := []Operation{t1, y}
				if index(t1) < index(y) {
					ty = []Operation{y, t1}
				}
				want := map[entity.Id][]Operation{
					root.Id(): nil,
					x.Id():    {root},
					y.Id():    {root},
					t1.Id():   {x, root},
					b.Id():    {t1, x, root},
					n.Id():    slices.Concat([]Operation{b}, ty, []Operation{x, root}),
				}
				requireAncestors := func(ops []Operation) {
					t.Helper()
					require.Len(t, ops, len(want))
					for _, op := range ops {
						require.Equal(t, opIds(want[op.Id()]), ancestors(op), "ancestors of %s", op.Id())
					}
				}

				requireAncestors(read.Operations())
				requireIndexes(t, read.Operations())

				// reading only the new commits, the pending operation is moved on
				// top of them
				pending := newOp2(id1, "pending")
				e.Append(pending)
				before := e.Operations()
				require.NoError(t, e.Repair(t.Context(), repo, resolvers))
				ops := e.Operations()
				require.Same(t, before[0], ops[0])
				requireIndexes(t, ops)
				requireAncestors(ops[:len(ops)-1])
				require.Equal(t, opIds(append([]Operation{n}, want[n.Id()]...)), ancestors(ops[len(ops)-1]))

				// reading from t, which y doesn't descend from, everything is read
				// again, and the pending operation moved on top of it
				partial, _, err := readEntity(t.Context(), def, repo, resolvers, e.Id(), tCommit, false)
				require.NoError(t, err)
				partial.Append(newOp2(id1, "pending"))
				before = partial.Operations()
				require.NoError(t, partial.Repair(t.Context(), repo, resolvers))
				ops = partial.Operations()
				require.NotSame(t, before[0], ops[0])
				requireIndexes(t, ops)
				requireAncestors(ops[:len(ops)-1])
				require.Equal(t, opIds(append([]Operation{n}, want[n.Id()]...)), ancestors(ops[len(ops)-1]))
			})
		}
	})
}

// opIds returns the ids of operations, to compare operations as given with the
// same once committed, which carry the edit time of their pack.
func opIds(ops []Operation) []entity.Id {
	ids := make([]entity.Id, len(ops))
	for i, op := range ops {
		ids[i] = op.Id()
	}
	return ids
}

func assertEqualEntities(t *testing.T, a, b *Entity) {
	t.Helper()

	// testify doesn't support comparing functions and systematically fail if they are not nil
	// so we have to set them to nil temporarily

	backOpUnA := a.Definition.OperationUnmarshaler
	backOpUnB := b.Definition.OperationUnmarshaler

	a.Definition.OperationUnmarshaler = nil
	b.Definition.OperationUnmarshaler = nil

	defer func() {
		a.Definition.OperationUnmarshaler = backOpUnA
		b.Definition.OperationUnmarshaler = backOpUnB
	}()

	require.Equal(t, a, b)
}

// BenchmarkRead reads entities with different history shapes, each with about the
// given number of commits.
func BenchmarkRead(b *testing.B) {
	type history struct {
		repo      repository.Repo
		resolvers entity.Resolvers
		def       Definition
		head      repository.Hash
		e         *Foo
	}

	// build creates an entity, and returns a function writing commits with the
	// given clock on top of the given parents. Merge commits have no operation.
	build := func(b *testing.B) (history, func(editTime lamport.Time, parents ...repository.Hash) repository.Hash) {
		repo, id1, _, resolvers, def := makeTestContext()

		e := wrapper(New(def))
		e.Append(newOp1(id1, "root"))
		require.NoError(b, e.Commit(b.Context(), repo))

		var n int
		write := func(editTime lamport.Time, parents ...repository.Hash) repository.Hash {
			opp := &operationPack{Author: id1, EditTime: editTime}
			if len(parents) == 1 {
				n++
				opp.Operations = []Operation{newOp2(id1, fmt.Sprintf("op %d", n))}
			}
			hash, err := opp.Write(b.Context(), def, repo, parents...)
			require.NoError(b, err)
			return hash
		}

		return history{repo: repo, resolvers: resolvers, def: def, head: e.LastCommit(), e: e}, write
	}

	shapes := []struct {
		name  string
		build func(b *testing.B, commits int) history
	}{
		{"linear", func(b *testing.B, commits int) history {
			h, write := build(b)
			clock := h.e.EditLamportTime()
			for range commits {
				clock++
				h.head = write(clock, h.head)
			}
			return h
		}},
		// Short-lived branches, merged back after two commits on each side: the
		// usual shape of concurrent edition.
		{"merges", func(b *testing.B, commits int) history {
			h, write := build(b)
			clock := h.e.EditLamportTime()
			for range commits / 5 {
				fork := h.head
				branch := fork
				for i := range lamport.Time(2) {
					branch = write(clock+1+i, branch)
					h.head = write(clock+1+i, h.head)
				}
				clock += 3
				h.head = write(clock, h.head, branch)
			}
			return h
		}},
		// A long-lived branch whose clocks lag far behind, merged again and again
		// into a busy trunk: the worst case for the merge-parent check, as its
		// ancestry walks can't stop early.
		{"lagging branch", func(b *testing.B, commits int) history {
			h, write := build(b)
			base := h.e.EditLamportTime()
			branch := h.head
			clock := base + lamport.Time(commits)
			for i := range commits / 5 {
				branch = write(base+1+lamport.Time(i), branch)
				for range 3 {
					clock++
					h.head = write(clock, h.head)
				}
				clock++
				h.head = write(clock, h.head, branch)
			}
			return h
		}},
	}

	for _, shape := range shapes {
		for _, commits := range []int{100, 1000} {
			b.Run(fmt.Sprintf("%s/%d", shape.name, commits), func(b *testing.B) {
				h := shape.build(b, commits)
				// make sure the history is valid
				_, _, err := read(b.Context(), h.def, wrapper, h.repo, h.resolvers, h.e.Id(), h.head)
				require.NoError(b, err)

				for b.Loop() {
					_, _, _ = read(b.Context(), h.def, wrapper, h.repo, h.resolvers, h.e.Id(), h.head)
				}
			})
		}
	}
}
