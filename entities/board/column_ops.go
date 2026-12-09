package board

import (
	"fmt"
	"slices"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/util/jsondoc"
)

var _ Operation = &AddColumnOperation{}

// AddColumnOperation adds a column to a board. The column is identified by the id
// of the operation.
type AddColumnOperation struct {
	dag.OpBase
	Name            string `json:"name"`
	Position        string `json:"position"`
	PriorityOrdered bool   `json:"priority_ordered"`
}

func (op *AddColumnOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *AddColumnOperation) Apply(snapshot *Snapshot) {
	snapshot.addActor(op.Author())

	snapshot.insertColumn(Column{
		Id:              op.Id(),
		CombinedId:      entity.CombineIds(snapshot.Id(), op.Id()),
		Name:            op.Name,
		Position:        op.Position,
		PriorityOrdered: op.PriorityOrdered,
	})
}

func (op *AddColumnOperation) Validate() error {
	if err := op.OpBase.Validate(op, AddColumnOp); err != nil {
		return err
	}

	if err := validateTitle("name", op.Name, maxNameLength); err != nil {
		return err
	}
	return validatePosition(op.Position)
}

func NewAddColumnOp(author identity.Interface, unixTime int64, name string, position string, priorityOrdered bool) *AddColumnOperation {
	return &AddColumnOperation{
		OpBase:          dag.NewOpBase(AddColumnOp, author, unixTime),
		Name:            name,
		Position:        position,
		PriorityOrdered: priorityOrdered,
	}
}

// AddColumn is a convenience function to add a column to a board, between the
// columns after and before, see the package documentation.
func AddColumn(b Mutable, author identity.Interface, unixTime int64, name string, priorityOrdered bool, after, before entity.Id, metadata map[string]string) (entity.CombinedId, *AddColumnOperation, error) {
	position, room, err := b.Compile().placeColumn(author, unixTime, after, before, "")
	if err != nil {
		return entity.UnsetCombinedId, nil, err
	}
	op := NewAddColumnOp(author, unixTime, name, position, priorityOrdered)
	if err := appendPlaced(b, room, metadata, op); err != nil {
		return entity.UnsetCombinedId, nil, err
	}
	return entity.CombineIds(b.Id(), op.Id()), op, nil
}

var _ Operation = &EditColumnOperation{}

// EditColumnOperation changes a column: its name, its position, whether it is
// priority-ordered, or several of these.
type EditColumnOperation struct {
	dag.OpBase
	Column entity.Id `json:"column"`
	// Name, Position and PriorityOrdered are the new values of the column, nil for
	// the ones that the operation leaves as they are. At least one is set, unless
	// the operation changes a property that this client doesn't know.
	Name            *string `json:"name,omitempty"`
	Position        *string `json:"position,omitempty"`
	PriorityOrdered *bool   `json:"priority_ordered,omitempty"`

	// hasUnknownMember tells whether the operation, as read, has a member that
	// this client doesn't know: it may change only a property that a later
	// version adds to columns, which this client then leaves as it is.
	hasUnknownMember bool
}

// editColumnMembers are the members of an EditColumnOperation that this client
// knows: those of every operation, then its own.
var editColumnMembers = []string{"type", "timestamp", "nonce", "metadata", "column", "name", "position", "priority_ordered"}

func (op *EditColumnOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *EditColumnOperation) UnmarshalJSON(data []byte) error {
	// the same type without this method
	type plain EditColumnOperation
	if err := jsondoc.Unmarshal(data, (*plain)(op)); err != nil {
		return err
	}

	members, err := jsondoc.Members(data)
	if err != nil {
		return err
	}
	op.hasUnknownMember = slices.ContainsFunc(members, func(member string) bool {
		return !slices.Contains(editColumnMembers, member)
	})
	return nil
}

func (op *EditColumnOperation) Apply(snapshot *Snapshot) {
	snapshot.addActor(op.Author())

	i, ok := snapshot.columnIndex(op.Column)
	if !ok {
		// the column is not present, nothing to change
		return
	}

	// each value is replaced on its own: of two concurrent operations renaming and
	// moving the column, both take effect
	column := snapshot.Columns[i]
	if op.Name != nil {
		column.Name = *op.Name
	}
	if op.Position != nil {
		column.Position = *op.Position
	}
	if op.PriorityOrdered != nil {
		column.PriorityOrdered = *op.PriorityOrdered
	}

	// back at its place in the order, which its position may have changed
	snapshot.Columns = slices.Delete(snapshot.Columns, i, i+1)
	snapshot.insertColumn(column)
}

func (op *EditColumnOperation) Validate() error {
	if err := op.OpBase.Validate(op, EditColumnOp); err != nil {
		return err
	}

	if err := validateTarget("column", op.Column); err != nil {
		return err
	}
	if op.Name == nil && op.Position == nil && op.PriorityOrdered == nil && !op.hasUnknownMember {
		return fmt.Errorf("nothing to change")
	}
	if op.Name != nil {
		if err := validateTitle("name", *op.Name, maxNameLength); err != nil {
			return err
		}
	}
	if op.Position != nil {
		if err := validatePosition(*op.Position); err != nil {
			return err
		}
	}

	return nil
}

// NewEditColumnOp makes an operation changing a column. name, position and
// priorityOrdered are the new values, nil for the ones to leave as they are.
func NewEditColumnOp(author identity.Interface, unixTime int64, column entity.Id, name *string, position *string, priorityOrdered *bool) *EditColumnOperation {
	return &EditColumnOperation{
		OpBase:          dag.NewOpBase(EditColumnOp, author, unixTime),
		Column:          column,
		Name:            name,
		Position:        position,
		PriorityOrdered: priorityOrdered,
	}
}

// EditColumn is a convenience function to change the name of a column of a board,
// or whether it is priority-ordered, nil to leave it as it is. See MoveColumn to
// move it.
func EditColumn(b Mutable, author identity.Interface, unixTime int64, column entity.Id, name *string, priorityOrdered *bool, metadata map[string]string) (*EditColumnOperation, error) {
	op := NewEditColumnOp(author, unixTime, column, name, nil, priorityOrdered)
	for key, val := range metadata {
		op.SetMetadata(key, val)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}
	b.Append(op)
	return op, nil
}

// MoveColumn is a convenience function to move a column of a board between the
// columns after and before, see the package documentation.
func MoveColumn(b Mutable, author identity.Interface, unixTime int64, column, after, before entity.Id, metadata map[string]string) (*EditColumnOperation, error) {
	snap := b.Compile()
	if _, ok := snap.columnIndex(column); !ok {
		return nil, fmt.Errorf("no column %s", column.Human())
	}
	position, room, err := snap.placeColumn(author, unixTime, after, before, column)
	if err != nil {
		return nil, err
	}
	op := NewEditColumnOp(author, unixTime, column, nil, &position, nil)
	if err := appendPlaced(b, room, metadata, op); err != nil {
		return nil, err
	}
	return op, nil
}

var _ Operation = &RemoveColumnOperation{}

// RemoveColumnOperation removes a column from a board. Its items stay on the
// board, without a column.
type RemoveColumnOperation struct {
	dag.OpBase
	Column entity.Id `json:"column"`
}

func (op *RemoveColumnOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *RemoveColumnOperation) Apply(snapshot *Snapshot) {
	snapshot.addActor(op.Author())

	i, ok := snapshot.columnIndex(op.Column)
	if !ok {
		// the column is not present, nothing to remove
		return
	}

	snapshot.Columns = slices.Delete(snapshot.Columns, i, i+1)

	// its items keep their position, which doesn't depend on the column
	for i := range snapshot.Items {
		if snapshot.Items[i].Column == op.Column {
			snapshot.Items[i].Column = ""
		}
	}
}

func (op *RemoveColumnOperation) Validate() error {
	if err := op.OpBase.Validate(op, RemoveColumnOp); err != nil {
		return err
	}

	return validateTarget("column", op.Column)
}

func NewRemoveColumnOp(author identity.Interface, unixTime int64, column entity.Id) *RemoveColumnOperation {
	return &RemoveColumnOperation{
		OpBase: dag.NewOpBase(RemoveColumnOp, author, unixTime),
		Column: column,
	}
}

// RemoveColumn is a convenience function to remove a column from a board
func RemoveColumn(b Mutable, author identity.Interface, unixTime int64, column entity.Id, metadata map[string]string) (*RemoveColumnOperation, error) {
	op := NewRemoveColumnOp(author, unixTime, column)
	for key, val := range metadata {
		op.SetMetadata(key, val)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}
	b.Append(op)
	return op, nil
}
