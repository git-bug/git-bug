package bug

import (
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/util/timestamp"
)

var _ Operation = &LabelChangeOperation{}

// LabelChangeOperation define a Bug operation to add or remove labels
type LabelChangeOperation struct {
	dag.OpBase
	Added   []common.Label `json:"added,omitempty"`
	Removed []common.Label `json:"removed,omitempty"`
}

func (op *LabelChangeOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

// Apply applies the operation. A label it adds that the config of its era
// doesn't allow is not added, see config.LabelsSection.Allowed: it is left out of
// the snapshot, timeline included. Its other added labels, and the labels it
// removes, apply: it adds them, then removes, so that a label in both is not set
// after it.
func (op *LabelChangeOperation) Apply(snapshot *Snapshot) {
	labels := snapshot.configFor(op).Labels
	added := make([]common.Label, 0, len(op.Added))
	for _, label := range op.Added {
		if labels.Allowed(label) {
			added = append(added, label)
		}
	}
	if len(added) == 0 && len(op.Removed) == 0 {
		// refused as a whole
		return
	}

	snapshot.addActor(op.Author())

	for _, label := range added {
		if i, found := slices.BinarySearch(snapshot.Labels, label); !found {
			snapshot.Labels = slices.Insert(snapshot.Labels, i, label)
		}
	}
	for _, label := range op.Removed {
		if i, found := slices.BinarySearch(snapshot.Labels, label); found {
			snapshot.Labels = slices.Delete(snapshot.Labels, i, i+1)
		}
	}

	id := op.Id()
	item := &LabelChangeTimelineItem{
		// id:         id,
		combinedId: entity.CombineIds(snapshot.Id(), id),
		Author:     op.Author(),
		UnixTime:   timestamp.Timestamp(op.UnixTime),
		Added:      added,
		Removed:    op.Removed,
	}

	snapshot.Timeline = append(snapshot.Timeline, item)
}

func (op *LabelChangeOperation) Validate() error {
	if err := op.OpBase.Validate(op, LabelChangeOp); err != nil {
		return err
	}

	for _, l := range op.Added {
		if err := l.Validate(); err != nil {
			return fmt.Errorf("added label: %w", err)
		}
	}

	for _, l := range op.Removed {
		if err := l.Validate(); err != nil {
			return fmt.Errorf("removed label: %w", err)
		}
	}

	if len(op.Added)+len(op.Removed) <= 0 {
		return fmt.Errorf("no label change")
	}

	return nil
}

func NewLabelChangeOperation(author identity.Interface, unixTime int64, added, removed []common.Label) *LabelChangeOperation {
	return &LabelChangeOperation{
		OpBase:  dag.NewOpBase(LabelChangeOp, author, unixTime),
		Added:   added,
		Removed: removed,
	}
}

type LabelChangeTimelineItem struct {
	combinedId entity.CombinedId
	Author     identity.Interface
	UnixTime   timestamp.Timestamp
	Added      []common.Label
	Removed    []common.Label
}

func (l LabelChangeTimelineItem) CombinedId() entity.CombinedId {
	return l.combinedId
}

// IsAuthored is a sign post-method for gqlgen, to mark compliance to an interface.
func (l *LabelChangeTimelineItem) IsAuthored() {}

// ChangeLabels is a convenience function to change labels on a bug. It reports
// what it does with each label given, and makes no operation if that changes
// nothing. It fails if a label is invalid. A label to add that the config
// doesn't allow is refused, as the operation would be judged by it, see
// LabelChangeOperation.Apply. As with the operation, a label both added and
// removed is not set after the change.
func ChangeLabels(b Mutable, author identity.Interface, unixTime int64, add, remove []string, metadata map[string]string) ([]LabelChangeResult, *LabelChangeOperation, error) {
	for _, list := range [][]string{add, remove} {
		for _, str := range list {
			if err := common.Label(str).Validate(); err != nil {
				return nil, nil, fmt.Errorf("label: %w", err)
			}
		}
	}

	var added, removed []common.Label
	var results []LabelChangeResult

	snap := b.Compile()
	// the operation is not committed yet: judged by the latest config
	allowed := snap.Config().Labels

	for _, str := range add {
		label := common.Label(str)
		switch {
		case slices.Contains(added, label):
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeDuplicateInOp})
		case slices.Contains(snap.Labels, label):
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeAlreadySet})
		case !allowed.Allowed(label):
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeNotAllowed})
		case slices.Contains(remove, str):
			// removed as well: not set, it is left out of both lists
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeDuplicateInOp})
		default:
			added = append(added, label)
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeAdded})
		}
	}

	for _, str := range remove {
		label := common.Label(str)
		switch {
		case slices.Contains(removed, label):
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeDuplicateInOp})
		case !slices.Contains(snap.Labels, label):
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeDoesntExist})
		default:
			removed = append(removed, label)
			results = append(results, LabelChangeResult{Label: label, Status: LabelChangeRemoved})
		}
	}

	if len(added) == 0 && len(removed) == 0 {
		return results, nil, nil
	}

	op := NewLabelChangeOperation(author, unixTime, added, removed)
	for key, value := range metadata {
		op.SetMetadata(key, value)
	}
	if err := op.Validate(); err != nil {
		return nil, nil, err
	}

	b.Append(op)
	return results, op, nil
}

// ForceChangeLabels is a convenience function to apply the operation
// The difference with ChangeLabels is that no checks for deduplication are done. You are entirely
// responsible for what you are doing. In the general case, you want to use ChangeLabels instead.
// The intended use of this function is to allow importers to create legal but unexpected label changes,
// like removing a label with no information of when it was added before.
func ForceChangeLabels(b Mutable, author identity.Interface, unixTime int64, add, remove []string, metadata map[string]string) (*LabelChangeOperation, error) {
	added := make([]common.Label, len(add))
	for i, str := range add {
		added[i] = common.Label(str)
	}

	removed := make([]common.Label, len(remove))
	for i, str := range remove {
		removed[i] = common.Label(str)
	}

	op := NewLabelChangeOperation(author, unixTime, added, removed)

	for key, val := range metadata {
		op.SetMetadata(key, val)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}

	b.Append(op)

	return op, nil
}

type LabelChangeStatus int

const (
	_ LabelChangeStatus = iota
	LabelChangeAdded
	LabelChangeRemoved
	LabelChangeDuplicateInOp
	LabelChangeAlreadySet
	LabelChangeDoesntExist
	LabelChangeNotAllowed
)

func (l LabelChangeStatus) MarshalGQL(w io.Writer) {
	switch l {
	case LabelChangeAdded:
		_, _ = w.Write([]byte(strconv.Quote("ADDED")))
	case LabelChangeRemoved:
		_, _ = w.Write([]byte(strconv.Quote("REMOVED")))
	case LabelChangeDuplicateInOp:
		_, _ = w.Write([]byte(strconv.Quote("DUPLICATE_IN_OP")))
	case LabelChangeAlreadySet:
		_, _ = w.Write([]byte(strconv.Quote("ALREADY_SET")))
	case LabelChangeDoesntExist:
		_, _ = w.Write([]byte(strconv.Quote("DOESNT_EXIST")))
	case LabelChangeNotAllowed:
		_, _ = w.Write([]byte(strconv.Quote("NOT_ALLOWED")))
	default:
		panic("missing case")
	}
}

func (l *LabelChangeStatus) UnmarshalGQL(v any) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("enums must be strings")
	}
	switch str {
	case "ADDED":
		*l = LabelChangeAdded
	case "REMOVED":
		*l = LabelChangeRemoved
	case "DUPLICATE_IN_OP":
		*l = LabelChangeDuplicateInOp
	case "ALREADY_SET":
		*l = LabelChangeAlreadySet
	case "DOESNT_EXIST":
		*l = LabelChangeDoesntExist
	case "NOT_ALLOWED":
		*l = LabelChangeNotAllowed
	default:
		return fmt.Errorf("%s is not a valid LabelChangeStatus", str)
	}
	return nil
}

type LabelChangeResult struct {
	Label  common.Label
	Status LabelChangeStatus
}

func (l LabelChangeResult) String() string {
	switch l.Status {
	case LabelChangeAdded:
		return fmt.Sprintf("label %s added", l.Label)
	case LabelChangeRemoved:
		return fmt.Sprintf("label %s removed", l.Label)
	case LabelChangeDuplicateInOp:
		return fmt.Sprintf("label %s is a duplicate", l.Label)
	case LabelChangeAlreadySet:
		return fmt.Sprintf("label %s was already set", l.Label)
	case LabelChangeDoesntExist:
		return fmt.Sprintf("label %s doesn't exist on this bug", l.Label)
	case LabelChangeNotAllowed:
		return fmt.Sprintf("label %s is not allowed", l.Label)
	default:
		panic(fmt.Sprintf("unknown label change status %v", l.Status))
	}
}
