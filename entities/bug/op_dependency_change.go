package bug

import (
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/util/timestamp"
)

var _ Operation = &DependencyChangeOperation{}

// DependencyChangeOperation adds and removes dependencies of a bug: other bugs
// that must be finished before it can proceed. Only their ids are recorded: the
// bugs are not read, and may be absent from the repository.
type DependencyChangeOperation struct {
	dag.OpBase
	Added   []entity.Id `json:"added,omitempty"`
	Removed []entity.Id `json:"removed,omitempty"`
}

func (op *DependencyChangeOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

// Apply applies the operation. It adds its dependencies, then removes those it
// removes: a bug in both is not a dependency after it. The bug itself is not
// added: it is left out of the snapshot, timeline included, and an operation
// left with nothing to add or remove has no effect.
func (op *DependencyChangeOperation) Apply(snapshot *Snapshot) {
	added := make([]entity.Id, 0, len(op.Added))
	for _, id := range op.Added {
		if id != snapshot.Id() {
			added = append(added, id)
		}
	}
	if len(added) == 0 && len(op.Removed) == 0 {
		return
	}

	snapshot.addActor(op.Author())

	for _, id := range added {
		if i, found := slices.BinarySearch(snapshot.Dependencies, id); !found {
			snapshot.Dependencies = slices.Insert(snapshot.Dependencies, i, id)
		}
	}
	for _, id := range op.Removed {
		if i, found := slices.BinarySearch(snapshot.Dependencies, id); found {
			snapshot.Dependencies = slices.Delete(snapshot.Dependencies, i, i+1)
		}
	}

	snapshot.Timeline = append(snapshot.Timeline, &DependencyChangeTimelineItem{
		combinedId: entity.CombineIds(snapshot.Id(), op.Id()),
		Author:     op.Author(),
		UnixTime:   timestamp.Timestamp(op.UnixTime),
		Added:      added,
		Removed:    op.Removed,
	})
}

func (op *DependencyChangeOperation) Validate() error {
	if err := op.OpBase.Validate(op, DependencyChangeOp); err != nil {
		return err
	}

	for _, id := range op.Added {
		if err := id.Validate(); err != nil {
			return fmt.Errorf("added dependency: %w", err)
		}
	}
	for _, id := range op.Removed {
		if err := id.Validate(); err != nil {
			return fmt.Errorf("removed dependency: %w", err)
		}
	}

	if len(op.Added) == 0 && len(op.Removed) == 0 {
		return fmt.Errorf("no dependency change")
	}

	return nil
}

func NewDependencyChangeOp(author identity.Interface, unixTime int64, added, removed []entity.Id) *DependencyChangeOperation {
	return &DependencyChangeOperation{
		OpBase:  dag.NewOpBase(DependencyChangeOp, author, unixTime),
		Added:   added,
		Removed: removed,
	}
}

// DependencyChangeTimelineItem is a TimelineItem for dependencies added to or
// removed from the bug
type DependencyChangeTimelineItem struct {
	combinedId entity.CombinedId
	Author     identity.Interface
	UnixTime   timestamp.Timestamp
	Added      []entity.Id
	Removed    []entity.Id
}

func (d *DependencyChangeTimelineItem) CombinedId() entity.CombinedId {
	return d.combinedId
}

// IsAuthored is a sign post-method for gqlgen, to mark compliance to an interface.
func (d *DependencyChangeTimelineItem) IsAuthored() {}

// ChangeDependencies is a convenience function to change the dependencies of a
// bug. It reports what it does with each bug given, and makes no operation if
// that changes nothing. It fails if an id is invalid. As with the operation, a
// bug both added and removed is not a dependency after the change.
func ChangeDependencies(b Mutable, author identity.Interface, unixTime int64, add, remove []entity.Id, metadata map[string]string) ([]DependencyChangeResult, *DependencyChangeOperation, error) {
	for _, list := range [][]entity.Id{add, remove} {
		for _, id := range list {
			if err := id.Validate(); err != nil {
				return nil, nil, fmt.Errorf("dependency: %w", err)
			}
		}
	}

	var added, removed []entity.Id
	var results []DependencyChangeResult

	snap := b.Compile()

	for _, id := range add {
		switch {
		case slices.Contains(added, id):
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeDuplicateInOp})
		case id == b.Id():
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeSelf})
		case snap.HasDependency(id):
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeAlreadySet})
		case slices.Contains(remove, id):
			// removed as well: not a dependency, it is left out of both lists
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeDuplicateInOp})
		default:
			added = append(added, id)
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeAdded})
		}
	}

	for _, id := range remove {
		switch {
		case slices.Contains(removed, id):
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeDuplicateInOp})
		case !snap.HasDependency(id):
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeNotSet})
		default:
			removed = append(removed, id)
			results = append(results, DependencyChangeResult{Dependency: id, Status: DependencyChangeRemoved})
		}
	}

	if len(added) == 0 && len(removed) == 0 {
		return results, nil, nil
	}

	op := NewDependencyChangeOp(author, unixTime, added, removed)
	for key, value := range metadata {
		op.SetMetadata(key, value)
	}
	if err := op.Validate(); err != nil {
		return nil, nil, err
	}

	b.Append(op)
	return results, op, nil
}

// DependencyChangeStatus is what ChangeDependencies does with a bug it is given
type DependencyChangeStatus int

const (
	_ DependencyChangeStatus = iota
	DependencyChangeAdded
	DependencyChangeRemoved
	DependencyChangeDuplicateInOp
	DependencyChangeAlreadySet
	DependencyChangeNotSet
	// DependencyChangeSelf is for the bug itself, which it can't depend on
	DependencyChangeSelf
)

func (s DependencyChangeStatus) MarshalGQL(w io.Writer) {
	switch s {
	case DependencyChangeAdded:
		_, _ = w.Write([]byte(strconv.Quote("ADDED")))
	case DependencyChangeRemoved:
		_, _ = w.Write([]byte(strconv.Quote("REMOVED")))
	case DependencyChangeDuplicateInOp:
		_, _ = w.Write([]byte(strconv.Quote("DUPLICATE_IN_OP")))
	case DependencyChangeAlreadySet:
		_, _ = w.Write([]byte(strconv.Quote("ALREADY_SET")))
	case DependencyChangeNotSet:
		_, _ = w.Write([]byte(strconv.Quote("NOT_SET")))
	case DependencyChangeSelf:
		_, _ = w.Write([]byte(strconv.Quote("SELF")))
	default:
		panic("missing case")
	}
}

func (s *DependencyChangeStatus) UnmarshalGQL(v any) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("enums must be strings")
	}
	switch str {
	case "ADDED":
		*s = DependencyChangeAdded
	case "REMOVED":
		*s = DependencyChangeRemoved
	case "DUPLICATE_IN_OP":
		*s = DependencyChangeDuplicateInOp
	case "ALREADY_SET":
		*s = DependencyChangeAlreadySet
	case "NOT_SET":
		*s = DependencyChangeNotSet
	case "SELF":
		*s = DependencyChangeSelf
	default:
		return fmt.Errorf("%s is not a valid DependencyChangeStatus", str)
	}
	return nil
}

type DependencyChangeResult struct {
	Dependency entity.Id
	Status     DependencyChangeStatus
}
