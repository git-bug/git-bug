package cache

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/lamport"
)

// maxCommitRetries bounds how many times a commit rejected because the reference
// moved is written again on the reloaded state. Every retry means another writer
// made progress, so the bound only guards against a misbehaving one.
const maxCommitRetries = 5

// cloneable is a snapshot that can be copied, for operations to be applied to the
// copy without the original noticing.
type cloneable[SnapT any] interface {
	dag.Snapshot
	Clone() SnapT
}

// CachedEntityBase provide the base function of an entity managed by the cache: a
// view of the single loaded copy of the entity, see sharedEntity, with operations
// of its own staged on top of it. It is what creating an operation works on, see
// dag.Mutable.
//
// Each caller gets its own view, see SubCache.Resolve, unless they share a unit of
// work, which holds one view per entity, see UnitOfWork. What a view stages is
// invisible to the others until Commit writes it through the shared copy, in a
// single pass. A failed Commit leaves them staged, to be committed again; dropping
// the view is how they are discarded. Within a unit of work, the views are
// committed by it: Commit and CommitAsNeeded panic when ctx carries one.
//
// A view is safe for concurrent use: its methods can be called from any
// goroutine, and a snapshot it handed out is never modified afterwards. It is
// not a transaction: two operations created concurrently on the same view each
// see the state before the other, as they would on two views.
type CachedEntityBase[SnapT cloneable[SnapT], OpT dag.OperationWithApply[SnapT]] struct {
	repo            repository.Repo
	resolvers       func() entity.Resolvers
	onCommit        func() // called after each commit
	getUserIdentity getUserIdentityFunc

	shared *sharedEntity[SnapT, OpT]

	mu     sync.Mutex
	staged []OpT
	// snap is the shared snapshot of generation base, see sharedEntity.state,
	// with the staged operations applied. It is nil when nothing is staged, or
	// when it has to be rebuilt because an operation was staged or the shared
	// snapshot was rebuilt.
	snap *SnapT
	base uint64
}

// Id returns the id of the entity, the one of its first operation, which for a
// new entity is still staged.
func (e *CachedEntityBase[SnapT, OpT]) Id() entity.Id {
	if id := e.shared.Id(); id != entity.UnsetId {
		return id
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	// a commit may have landed meanwhile: under the lock, the first operation
	// is either still staged or committed
	if id := e.shared.Id(); id != entity.UnsetId {
		return id
	}
	if len(e.staged) == 0 {
		return entity.UnsetId
	}
	return e.staged[0].Id()
}

// Snapshot returns the state of the entity, staged operations included, see Compile.
func (e *CachedEntityBase[SnapT, OpT]) Snapshot() SnapT {
	return e.Compile()
}

// Compile returns the state of the entity, staged operations included. With none,
// it is the shared snapshot of the committed state, which must not be modified.
// Otherwise, it is a copy of it with the staged operations applied on top, see
// dag.Rebase. It is rebuilt when the shared snapshot is.
func (e *CachedEntityBase[SnapT, OpT]) Compile() SnapT {
	e.mu.Lock()
	defer e.mu.Unlock()

	if len(e.staged) == 0 {
		return e.shared.Compile()
	}

	committed, heads, base := e.shared.state()
	if e.snap != nil && e.base == base {
		return *e.snap
	}

	snap := committed.Clone()
	for _, op := range dag.Rebase(e.staged, heads) {
		op.Apply(snap)
		snap.AppendOperation(op)
	}
	e.snap, e.base = &snap, base
	return snap
}

// Append stages an operation, to be committed later, made on top of the operation
// staged last, or of the committed state.
func (e *CachedEntityBase[SnapT, OpT]) Append(op OpT) {
	// an operation's id is computed on first use: fix it while the operation is
	// still the caller's alone
	_ = op.Id()

	e.mu.Lock()
	defer e.mu.Unlock()
	parents := e.shared.Heads()
	if n := len(e.staged); n > 0 {
		parents = []dag.Operation{e.staged[n-1]}
	}
	dag.LinkOperation(op, parents)
	e.staged = append(e.staged, op)
	// snapshots handed out are never modified: the next Compile builds a new one
	e.snap = nil
}

// ResolveOperationWithMetadata will find an operation that has the matching metadata
func (e *CachedEntityBase[SnapT, OpT]) ResolveOperationWithMetadata(key string, value string) (entity.Id, error) {
	// preallocate but empty
	matching := make([]entity.Id, 0, 5)

	// Metadata can be added to an operation by a SetMetadataOperation, which only
	// takes effect when applied. Go through the snapshot to make sure it has been.
	for _, op := range e.Snapshot().AllOperations() {
		opValue, ok := op.GetMetadata(key)
		if ok && value == opValue {
			matching = append(matching, op.Id())
		}
	}

	if len(matching) == 0 {
		return "", ErrNoMatchingOp
	}

	if len(matching) > 1 {
		return "", entity.NewErrMultipleMatch("operation", matching)
	}

	return matching[0], nil
}

// Commit writes the staged operations in the repository, on top of the committed
// state. If the reference moved in the meantime, the shared copy is reloaded and
// the operations written again on top of what moved it: operations commute, so a
// write that raced with another writer only has to be redone, never reconciled.
// On failure, the operations stay staged and Commit can be called again.
func (e *CachedEntityBase[SnapT, OpT]) Commit(ctx context.Context) error {
	return e.commit(ctx, true)
}

// CommitAsNeeded execute a Commit only if necessary. This function is useful to
// avoid getting an error if the view has nothing staged.
func (e *CachedEntityBase[SnapT, OpT]) CommitAsNeeded(ctx context.Context) error {
	return e.commit(ctx, false)
}

// commit is Commit, with nothing staged being an error only if required.
func (e *CachedEntityBase[SnapT, OpT]) commit(ctx context.Context, required bool) error {
	if unitOfWorkOf(ctx) != nil {
		panic("a commit within a unit of work: UnitOfWork.Commit commits its views")
	}

	e.mu.Lock()
	if len(e.staged) == 0 {
		e.mu.Unlock()
		if required {
			return fmt.Errorf("can't commit an entity with no pending operation")
		}
		return nil
	}
	err := e.commitLocked(ctx)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	e.onCommit()
	return nil
}

func (e *CachedEntityBase[SnapT, OpT]) commitLocked(ctx context.Context) error {
	for attempt := 0; ; attempt++ {
		err := e.shared.CommitOperations(ctx, e.repo, e.staged)
		if err == nil {
			e.staged, e.snap = nil, nil
			return nil
		}
		if !errors.Is(err, repository.ErrRefChanged) || attempt == maxCommitRetries {
			return err
		}
		err = e.shared.Repair(ctx, e.repo, e.resolvers())
		if err != nil {
			return err
		}
	}
}

// NeedCommit indicate if the view holds staged operations, that need to be committed
// in the repository.
func (e *CachedEntityBase[SnapT, OpT]) NeedCommit() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.staged) > 0
}

// LastCommit returns the hash of the commit holding the committed state of the entity.
func (e *CachedEntityBase[SnapT, OpT]) LastCommit() repository.Hash {
	return e.shared.LastCommit()
}

func (e *CachedEntityBase[SnapT, OpT]) CreateLamportTime() lamport.Time {
	return e.shared.CreateLamportTime()
}

func (e *CachedEntityBase[SnapT, OpT]) EditLamportTime() lamport.Time {
	return e.shared.EditLamportTime()
}
