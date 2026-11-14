package board

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/util/fracindex"
)

// placed is a column or an item, with its position.
type placed struct {
	id       entity.Id
	position string
}

// placeColumn returns the position of a column that goes between the columns after
// and before, and the operations that make room for it, to append first. moved is
// the column when the board already has it, as it is not its own neighbour.
func (snap *Snapshot) placeColumn(author identity.Interface, unixTime int64, after, before entity.Id, moved entity.Id) (string, []Operation, error) {
	var others []placed
	for _, column := range snap.Columns {
		if column.Id != moved {
			others = append(others, placed{id: column.Id, position: column.Position})
		}
	}

	positions, shifted, err := place(others, after, before, 1)
	if err != nil {
		return "", nil, err
	}
	var room []Operation
	for _, other := range shifted {
		room = append(room, NewEditColumnOp(author, unixTime, other.id, nil, &other.position, nil))
	}
	return positions[0], room, nil
}

// placeItems returns the positions of n items that go in the column, empty for
// none, between its items after and before, and the operations that make room for
// them, to append first. moved are the ones of these items that the board already
// has, as they are not their own neighbours.
func (snap *Snapshot) placeItems(author identity.Interface, unixTime int64, column, after, before entity.Id, n int, moved ...entity.Id) ([]string, []Operation, error) {
	if _, ok := snap.columnIndex(column); column != "" && !ok {
		return nil, nil, fmt.Errorf("no column %s", column.Human())
	}
	// an item may be designated by an alias
	for _, neighbour := range []*entity.Id{&after, &before} {
		if i, ok := snap.itemIndex(*neighbour); ok {
			*neighbour = snap.Items[i].Id
		}
	}

	var others []placed
	for _, item := range snap.ItemsOf(column) {
		if !slices.Contains(moved, item.Id) {
			others = append(others, placed{id: item.Id, position: item.Position})
		}
	}

	positions, shifted, err := place(others, after, before, n)
	if err != nil {
		return nil, nil, err
	}
	var room []Operation
	for _, other := range shifted {
		room = append(room, NewMoveItemOp(author, unixTime, other.id, nil, other.position))
	}
	return positions, room, nil
}

// place returns n positions between the elements after and before of others, which
// is in order, or at the end when both are empty.
//
// after and before are as last seen, and others may have changed since. With only
// one of them given or still there, the positions are right next to it. If after no
// longer comes first, they are right after it.
//
// There is no position between two elements with the same one. The elements that
// have it, from before on, then have to move further, and are returned with their
// new position.
func place(others []placed, after, before entity.Id, n int) (positions []string, shifted []placed, err error) {
	// -1 for a neighbour that is not given, or not there
	iAfter := slices.IndexFunc(others, func(other placed) bool { return other.id == after })
	iBefore := slices.IndexFunc(others, func(other placed) bool { return other.id == before })
	switch {
	case after == "" && before == "":
		iAfter, iBefore = len(others)-1, len(others)
	case iAfter < 0 && iBefore < 0:
		return nil, nil, fmt.Errorf("no neighbour %s there", cmp.Or(after, before).Human())
	case iAfter < 0:
		iAfter = iBefore - 1
	case iBefore <= iAfter:
		iBefore = iAfter + 1
	}
	if n == 0 {
		return nil, nil, nil
	}

	// empty at either end of others
	var low, high string
	if iAfter >= 0 {
		low = others[iAfter].position
	}
	if iBefore < len(others) {
		high = others[iBefore].position
	}

	if low != "" && low == high {
		end := iBefore
		for end < len(others) && others[end].position == low {
			end++
		}
		shifted = slices.Clone(others[iBefore:end])
		high = ""
		if end < len(others) {
			high = others[end].position
		}
	}

	positions, err = fracindex.BetweenN(low, high, n+len(shifted))
	if err != nil {
		return nil, nil, err
	}
	for i := range shifted {
		shifted[i].position = positions[n+i]
	}
	return positions[:n], shifted, nil
}

// appendPlaced appends the operations that make room, then ops with the metadata,
// once they are all valid: nothing is appended when one isn't. The metadata is
// about what is asked, not about making room for it.
func appendPlaced(b Mutable, room []Operation, metadata map[string]string, ops ...Operation) error {
	for _, op := range ops {
		for key, val := range metadata {
			op.SetMetadata(key, val)
		}
	}
	all := slices.Concat(room, ops)
	for _, op := range all {
		if err := op.Validate(); err != nil {
			return err
		}
	}
	for _, op := range all {
		b.Append(op)
	}
	return nil
}
