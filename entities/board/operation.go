package board

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/util/fracindex"
	"github.com/git-bug/git-bug/util/jsondoc"
	"github.com/git-bug/git-bug/util/text"
)

// The operations of a board are in op_*.go for the board itself, column_ops.go
// for its columns and item_ops.go for its items.
//
// Applying an operation never fails: any operation may come after a concurrent one
// that removed what it targets, and each defines what it does then, most often
// nothing.

// Operation types. Numbers never change once released.
const (
	_ dag.OperationType = iota
	CreateOp
	SetTitleOp
	SetDescriptionOp
	AddColumnOp
	EditColumnOp
	RemoveColumnOp
	AddItemDraftOp
	AddItemEntityOp
	MoveItemOp
	RemoveItemOp
	EditDraftOp
	ConvertDraftOp
	SetMetadataOp
)

// Operation define the interface to fulfill for an edit operation of a Board
type Operation = dag.OperationWithApply[*Snapshot]

type SetMetadataOperation = dag.SetMetadataOperation[*Snapshot]
type UnknownOperation = dag.UnknownOperation[*Snapshot]

// make sure that package external operations do conform to our interface
var _ Operation = &dag.SetMetadataOperation[*Snapshot]{}
var _ Operation = &dag.UnknownOperation[*Snapshot]{}
var _ Operation = &dag.InvalidOperation[*Snapshot]{}

func operationUnmarshaler(_ context.Context, raw json.RawMessage, _ entity.Resolvers) (dag.Operation, error) {
	var t struct {
		OperationType dag.OperationType `json:"type"`
	}

	if err := jsondoc.Unmarshal(raw, &t); err != nil {
		return nil, err
	}

	var op dag.Operation
	// the required members whose zero value is valid, which decoding can't tell
	// from absent ones, see jsondoc.Require
	var required []string

	switch t.OperationType {
	case CreateOp:
		op, required = &CreateOperation{}, []string{"description"}
	case SetTitleOp:
		op = &SetTitleOperation{}
	case SetDescriptionOp:
		op, required = &SetDescriptionOperation{}, []string{"description"}
	case AddColumnOp:
		op, required = &AddColumnOperation{}, []string{"priority_ordered"}
	case EditColumnOp:
		op = &EditColumnOperation{}
	case RemoveColumnOp:
		op = &RemoveColumnOperation{}
	case AddItemDraftOp:
		op, required = &AddItemDraftOperation{}, []string{"column"}
	case AddItemEntityOp:
		op, required = &AddItemEntityOperation{}, []string{"column"}
	case MoveItemOp:
		op = &MoveItemOperation{}
	case RemoveItemOp:
		op = &RemoveItemOperation{}
	case EditDraftOp:
		op = &EditDraftOperation{}
	case ConvertDraftOp:
		op = &ConvertDraftOperation{}
	case SetMetadataOp:
		op = &dag.SetMetadataOperation[*Snapshot]{}
	default:
		return dag.NewUnknownOp[*Snapshot](raw)
	}

	// an operation of a known type that can't be decoded or misses a required
	// member is invalid, see dag.InvalidOperation
	if err := jsondoc.Unmarshal(raw, op); err != nil {
		return dag.NewInvalidOp[*Snapshot](raw, err)
	}
	if err := jsondoc.Require(raw, required...); err != nil {
		return dag.NewInvalidOp[*Snapshot](raw, err)
	}

	return op, nil
}

// The longest text that operations hold, see text.Length.
const (
	// maxTitleLength bounds the title of a board, and the title of a draft.
	maxTitleLength = 256
	// maxDescriptionLength bounds the description of a board.
	maxDescriptionLength = 256
	// maxNameLength bounds the name of a column, and the namespace of a reference.
	maxNameLength = 64
)

// validateTitle checks the title of a board or of a draft, the name of a column
// or a namespace, named what in the error: a single line, not blank, of at most
// limit characters.
func validateTitle(what string, title string, limit int) error {
	if text.Empty(title) {
		return fmt.Errorf("%s is empty", what)
	}
	if !text.SafeOneLine(title) {
		return fmt.Errorf("%s has unsafe characters", what)
	}
	if n := text.Length(title); n > limit {
		return fmt.Errorf("%s has %d characters, more than %d", what, n, limit)
	}
	return nil
}

// validatePosition checks the position of a column or of an item.
func validatePosition(position string) error {
	if err := fracindex.Validate(position); err != nil {
		return fmt.Errorf("position: %w", err)
	}
	return nil
}

// validateTarget checks the id of a column or of an item that an operation
// targets, named what in the error.
func validateTarget(what string, id entity.Id) error {
	if err := id.Validate(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
