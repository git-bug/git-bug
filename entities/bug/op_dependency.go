package bug

import (
	"fmt"
	"slices"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/util/timestamp"
)

var _ Operation = &AddDependencyOperation{}

// AddDependencyOperation adds a dependency to a bug: another bug that must be
// finished before this one can proceed. Only its id is recorded: the dependency
// is not read, and may be absent from the repository.
type AddDependencyOperation struct {
	dag.OpBase
	Dependency entity.Id `json:"dependency"`
}

func (op *AddDependencyOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

// Apply applies the operation. It has no effect if the dependency is the bug
// itself.
func (op *AddDependencyOperation) Apply(snapshot *Snapshot) {
	if op.Dependency == snapshot.Id() {
		return
	}

	snapshot.addActor(op.Author())

	if i, found := slices.BinarySearch(snapshot.Dependencies, op.Dependency); !found {
		snapshot.Dependencies = slices.Insert(snapshot.Dependencies, i, op.Dependency)
	}

	snapshot.Timeline = append(snapshot.Timeline, &AddDependencyTimelineItem{
		combinedId: entity.CombineIds(snapshot.Id(), op.Id()),
		Author:     op.Author(),
		UnixTime:   timestamp.Timestamp(op.UnixTime),
		Dependency: op.Dependency,
	})
}

func (op *AddDependencyOperation) Validate() error {
	if err := op.OpBase.Validate(op, AddDependencyOp); err != nil {
		return err
	}

	if err := op.Dependency.Validate(); err != nil {
		return fmt.Errorf("dependency: %w", err)
	}

	return nil
}

func NewAddDependencyOp(author identity.Interface, unixTime int64, dependency entity.Id) *AddDependencyOperation {
	return &AddDependencyOperation{
		OpBase:     dag.NewOpBase(AddDependencyOp, author, unixTime),
		Dependency: dependency,
	}
}

// AddDependencyTimelineItem is a TimelineItem for a dependency added to the bug
type AddDependencyTimelineItem struct {
	combinedId entity.CombinedId
	Author     identity.Interface
	UnixTime   timestamp.Timestamp
	Dependency entity.Id
}

func (a *AddDependencyTimelineItem) CombinedId() entity.CombinedId {
	return a.combinedId
}

// IsAuthored is a sign post-method for gqlgen, to mark compliance to an interface.
func (a *AddDependencyTimelineItem) IsAuthored() {}

// AddDependency is a convenience function to add a dependency to a bug. It fails
// if that would change nothing: the dependency is the bug itself, or the bug has
// it already.
func AddDependency(b Mutable, author identity.Interface, unixTime int64, dependency entity.Id, metadata map[string]string) (*AddDependencyOperation, error) {
	op := NewAddDependencyOp(author, unixTime, dependency)
	for key, value := range metadata {
		op.SetMetadata(key, value)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}

	if dependency == b.Id() {
		return nil, fmt.Errorf("a bug can't depend on itself")
	}
	if b.Compile().HasDependency(dependency) {
		return nil, fmt.Errorf("bug %s is already a dependency", dependency.Human())
	}

	b.Append(op)
	return op, nil
}

var _ Operation = &RemoveDependencyOperation{}

// RemoveDependencyOperation removes a dependency from a bug, see
// AddDependencyOperation.
type RemoveDependencyOperation struct {
	dag.OpBase
	Dependency entity.Id `json:"dependency"`
}

func (op *RemoveDependencyOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *RemoveDependencyOperation) Apply(snapshot *Snapshot) {
	snapshot.addActor(op.Author())

	if i, found := slices.BinarySearch(snapshot.Dependencies, op.Dependency); found {
		snapshot.Dependencies = slices.Delete(snapshot.Dependencies, i, i+1)
	}

	snapshot.Timeline = append(snapshot.Timeline, &RemoveDependencyTimelineItem{
		combinedId: entity.CombineIds(snapshot.Id(), op.Id()),
		Author:     op.Author(),
		UnixTime:   timestamp.Timestamp(op.UnixTime),
		Dependency: op.Dependency,
	})
}

func (op *RemoveDependencyOperation) Validate() error {
	if err := op.OpBase.Validate(op, RemoveDependencyOp); err != nil {
		return err
	}

	if err := op.Dependency.Validate(); err != nil {
		return fmt.Errorf("dependency: %w", err)
	}

	return nil
}

func NewRemoveDependencyOp(author identity.Interface, unixTime int64, dependency entity.Id) *RemoveDependencyOperation {
	return &RemoveDependencyOperation{
		OpBase:     dag.NewOpBase(RemoveDependencyOp, author, unixTime),
		Dependency: dependency,
	}
}

// RemoveDependencyTimelineItem is a TimelineItem for a dependency removed from
// the bug
type RemoveDependencyTimelineItem struct {
	combinedId entity.CombinedId
	Author     identity.Interface
	UnixTime   timestamp.Timestamp
	Dependency entity.Id
}

func (r *RemoveDependencyTimelineItem) CombinedId() entity.CombinedId {
	return r.combinedId
}

// IsAuthored is a sign post-method for gqlgen, to mark compliance to an interface.
func (r *RemoveDependencyTimelineItem) IsAuthored() {}

// RemoveDependency is a convenience function to remove a dependency from a bug.
// It fails if the bug doesn't have it.
func RemoveDependency(b Mutable, author identity.Interface, unixTime int64, dependency entity.Id, metadata map[string]string) (*RemoveDependencyOperation, error) {
	op := NewRemoveDependencyOp(author, unixTime, dependency)
	for key, value := range metadata {
		op.SetMetadata(key, value)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}

	if !b.Compile().HasDependency(dependency) {
		return nil, fmt.Errorf("bug %s is not a dependency", dependency.Human())
	}

	b.Append(op)
	return op, nil
}
