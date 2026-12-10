package bug

import (
	"fmt"
	"slices"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/util/timestamp"
)

var _ Operation = &AssigneeChangeOperation{}

// AssigneeChangeOperation adds and removes assignees of a bug: the identities in
// charge of it. Only their ids are recorded: the identities are not read, and may
// be absent from the repository.
type AssigneeChangeOperation struct {
	dag.OpBase
	Added   []entity.Id `json:"added,omitempty"`
	Removed []entity.Id `json:"removed,omitempty"`
}

func (op *AssigneeChangeOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

// Apply applies the operation. It adds its assignees, then removes those it
// removes: an identity in both is not assigned after it.
func (op *AssigneeChangeOperation) Apply(snapshot *Snapshot) {
	snapshot.addActor(op.Author())

	for _, id := range op.Added {
		if i, found := slices.BinarySearch(snapshot.Assignees, id); !found {
			snapshot.Assignees = slices.Insert(snapshot.Assignees, i, id)
		}
	}
	for _, id := range op.Removed {
		if i, found := slices.BinarySearch(snapshot.Assignees, id); found {
			snapshot.Assignees = slices.Delete(snapshot.Assignees, i, i+1)
		}
	}

	snapshot.Timeline = append(snapshot.Timeline, &AssigneeChangeTimelineItem{
		combinedId: entity.CombineIds(snapshot.Id(), op.Id()),
		Author:     op.Author(),
		UnixTime:   timestamp.Timestamp(op.UnixTime),
		Added:      op.Added,
		Removed:    op.Removed,
	})
}

func (op *AssigneeChangeOperation) Validate() error {
	if err := op.OpBase.Validate(op, AssigneeChangeOp); err != nil {
		return err
	}

	for _, id := range op.Added {
		if err := id.Validate(); err != nil {
			return fmt.Errorf("added assignee: %w", err)
		}
	}
	for _, id := range op.Removed {
		if err := id.Validate(); err != nil {
			return fmt.Errorf("removed assignee: %w", err)
		}
	}

	if len(op.Added) == 0 && len(op.Removed) == 0 {
		return fmt.Errorf("no assignee change")
	}

	return nil
}

func NewAssigneeChangeOp(author identity.Interface, unixTime int64, added, removed []entity.Id) *AssigneeChangeOperation {
	return &AssigneeChangeOperation{
		OpBase:  dag.NewOpBase(AssigneeChangeOp, author, unixTime),
		Added:   added,
		Removed: removed,
	}
}

// AssigneeChangeTimelineItem is a TimelineItem for assignees added to or removed
// from the bug
type AssigneeChangeTimelineItem struct {
	combinedId entity.CombinedId
	Author     identity.Interface
	UnixTime   timestamp.Timestamp
	Added      []entity.Id
	Removed    []entity.Id
}

func (a *AssigneeChangeTimelineItem) CombinedId() entity.CombinedId {
	return a.combinedId
}

// IsAuthored is a sign post-method for gqlgen, to mark compliance to an interface.
func (a *AssigneeChangeTimelineItem) IsAuthored() {}

// ChangeAssignees is a convenience function to change the assignees of a bug. It
// reports what it does with each identity given, and fails if that changes
// nothing. As with the operation, an identity both added and removed is not
// assigned after the change.
func ChangeAssignees(b Mutable, author identity.Interface, unixTime int64, add, remove []entity.Id, metadata map[string]string) ([]AssigneeChangeResult, *AssigneeChangeOperation, error) {
	var added, removed []entity.Id
	var results []AssigneeChangeResult

	snap := b.Compile()

	for _, id := range add {
		switch {
		case slices.Contains(added, id):
			results = append(results, AssigneeChangeResult{Assignee: id, Status: AssigneeChangeDuplicateInOp})
		case snap.HasAssignee(id):
			results = append(results, AssigneeChangeResult{Assignee: id, Status: AssigneeChangeAlreadyAssigned})
		case slices.Contains(remove, id):
			// removed as well: not assigned, it is left out of both lists
			results = append(results, AssigneeChangeResult{Assignee: id, Status: AssigneeChangeDuplicateInOp})
		default:
			added = append(added, id)
			results = append(results, AssigneeChangeResult{Assignee: id, Status: AssigneeChangeAdded})
		}
	}

	for _, id := range remove {
		switch {
		case slices.Contains(removed, id):
			results = append(results, AssigneeChangeResult{Assignee: id, Status: AssigneeChangeDuplicateInOp})
		case !snap.HasAssignee(id):
			results = append(results, AssigneeChangeResult{Assignee: id, Status: AssigneeChangeNotAssigned})
		default:
			removed = append(removed, id)
			results = append(results, AssigneeChangeResult{Assignee: id, Status: AssigneeChangeRemoved})
		}
	}

	if len(added) == 0 && len(removed) == 0 {
		return results, nil, fmt.Errorf("no assignee added or removed")
	}

	op := NewAssigneeChangeOp(author, unixTime, added, removed)
	for key, value := range metadata {
		op.SetMetadata(key, value)
	}
	if err := op.Validate(); err != nil {
		return nil, nil, err
	}

	b.Append(op)
	return results, op, nil
}

// AssigneeChangeStatus is what ChangeAssignees does with an identity it is given
type AssigneeChangeStatus int

const (
	_ AssigneeChangeStatus = iota
	AssigneeChangeAdded
	AssigneeChangeRemoved
	AssigneeChangeDuplicateInOp
	AssigneeChangeAlreadyAssigned
	AssigneeChangeNotAssigned
)

type AssigneeChangeResult struct {
	Assignee entity.Id
	Status   AssigneeChangeStatus
}
