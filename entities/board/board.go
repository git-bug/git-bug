// Package board contains the board data model and low-level related functions.
//
// A board arranges bugs and drafts into columns. Its storage format is specified
// in board.md of https://github.com/git-bug/spec.
//
// Columns, and the items of a column, are in an order that people choose. The
// functions that add or move them take the two neighbours to go between, after and
// before, as last seen: others may have come between them since, or they may have
// moved. With only one of them given or still there, they go right next to it. With
// none given, they go at the end, and with none of those given still there, the
// functions fail. These functions may append more operations than the ones they
// return, to make room: commit them together.
package board

import (
	"context"
	"fmt"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository"
)

var _ dag.Mutable[*Snapshot, Operation] = &Board{}
var _ dag.Tracked[*Snapshot, Operation] = &Board{}
var _ entity.Interface = &Board{}

// 1: original format
const formatVersion = 1

const Typename = "board"
const Namespace = "boards"

var def = dag.Definition{
	Typename:             Typename,
	Namespace:            Namespace,
	OperationUnmarshaler: operationUnmarshaler,
	FormatVersion:        formatVersion,
	ValidatePosition:     validateOpPosition,
}

// Mutable is what the functions creating operations (SetTitle, AddItemDraft, ...)
// need from a board, see dag.Mutable.
type Mutable = dag.Mutable[*Snapshot, Operation]

// Board holds the data of a board, organized in a way close to how it will be
// persisted inside Git. This is the data structure used to merge two different
// versions of the same Board.
type Board struct {
	*dag.Entity
}

// NewBoard create a new Board
func NewBoard() *Board {
	return wrapper(dag.New(def))
}

func wrapper(e *dag.Entity) *Board {
	return &Board{Entity: e}
}

func simpleResolvers(repo repository.Repo) entity.Resolvers {
	return entity.Resolvers{
		&identity.Identity{}: identity.NewSimpleResolver(repo),
	}
}

// Read will read a board from a repository
func Read(ctx context.Context, repo repository.Repo, id entity.Id) (*Board, error) {
	return ReadWithResolver(ctx, repo, simpleResolvers(repo), id)
}

// ReadWithResolver will read a board from its Id, with custom resolvers
func ReadWithResolver(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, id entity.Id) (*Board, error) {
	return dag.Read(ctx, def, wrapper, repo, resolvers, id)
}

// ReadAll read and parse all local boards
func ReadAll(ctx context.Context, repo repository.Repo) <-chan entity.StreamedEntity[*Board] {
	return dag.ReadAll(ctx, def, wrapper, repo, simpleResolvers(repo))
}

// ReadAllWithResolver read and parse all local boards
func ReadAllWithResolver(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers) <-chan entity.StreamedEntity[*Board] {
	return dag.ReadAll(ctx, def, wrapper, repo, resolvers)
}

// ListLocalIds list all the available local board ids
func ListLocalIds(ctx context.Context, repo repository.Repo) ([]entity.Id, error) {
	return dag.ListLocalIds(ctx, def, repo)
}

// validateOpPosition judges an operation by whether it is the root operation of a
// board, see dag.Definition.ValidatePosition: the Create op is the first
// operation, and only it.
func validateOpPosition(op dag.Operation, isRoot bool) error {
	switch {
	case isRoot && op.Type() != CreateOp:
		return fmt.Errorf("a board starts with a Create op")
	case !isRoot && op.Type() == CreateOp:
		return fmt.Errorf("only one Create op allowed")
	}
	return nil
}

// EnsureClocks makes sure that the clocks ordering boards are usable, and
// rebuilds them from the boards if not. See dag.EnsureClocks.
func EnsureClocks(ctx context.Context, repo repository.Repo) error {
	return dag.EnsureClocks(ctx, def, repo)
}

// Append add a new Operation to the Board
func (board *Board) Append(op Operation) {
	board.Entity.Append(op)
}

// CommitOperations writes the given operations, see dag.Entity.CommitOperations
func (board *Board) CommitOperations(ctx context.Context, repo repository.Repo, ops []Operation) error {
	// Sanity check: the Create op comes first, and only once. Operations committed
	// here are built by code, not read from elsewhere: breaking that is a misuse.
	creation := board.Entity.LastCommit() == ""
	converted := make([]dag.Operation, len(ops))
	for i, op := range ops {
		isCreate := op.Type() == CreateOp
		if creation && i == 0 && !isCreate {
			panic("the first operation of a new board should be a Create op")
		}
		if isCreate && (!creation || i > 0) {
			panic("only one Create op allowed in a board")
		}
		converted[i] = op
	}
	return board.Entity.CommitOperations(ctx, repo, converted)
}

// Operations return the ordered operations
func (board *Board) Operations() []Operation {
	source := board.Entity.Operations()
	result := make([]Operation, len(source))
	for i, op := range source {
		result[i] = op.(Operation)
	}
	return result
}

// Compile a board in an easily usable snapshot
func (board *Board) Compile() *Snapshot {
	snap := &Snapshot{
		id: board.Id(),
	}

	for _, op := range board.Operations() {
		// an invalid operation has no effect, see dag.Operation.Invalid
		if op.Invalid() != nil {
			continue
		}
		op.Apply(snap)
		snap.Operations = append(snap.Operations, op)
	}

	return snap
}

// FirstOp lookup for the very first operation of the board.
// For a valid Board, this operation should be a CreateOp
func (board *Board) FirstOp() Operation {
	if fo := board.Entity.FirstOp(); fo != nil {
		return fo.(Operation)
	}
	return nil
}

// LastOp lookup for the very last operation of the board.
// For a valid Board, should never be nil
func (board *Board) LastOp() Operation {
	if lo := board.Entity.LastOp(); lo != nil {
		return lo.(Operation)
	}
	return nil
}
