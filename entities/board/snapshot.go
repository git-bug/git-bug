package board

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ dag.Snapshot = &Snapshot{}

// Snapshot is a compiled form of the Board data structure
type Snapshot struct {
	id entity.Id

	Title       string
	Description string
	CreateTime  time.Time

	// Columns are the columns of the board, in their order: by position, then by
	// id.
	Columns []Column
	// Items are the items of the board, in the order of the board: by position,
	// then by id, whatever their column. The items of a column are in that same
	// order, see ItemsOf.
	Items []Item

	// Actors are the identities that made an operation on the board
	Actors []identity.Interface

	Operations []dag.Operation

	// aliases maps the ids that designate an item without being its id to the id
	// of that item: the id of an AddItemEntityOperation that added no item, as the
	// board held its entity already, and the id of a draft removed as it was
	// converted into an entity that the board held. See itemIndex.
	aliases map[entity.Id]entity.Id
}

// Id returns the Board identifier
func (snap *Snapshot) Id() entity.Id {
	if snap.id == "" {
		// simply panic as it would be a coding error (no id provided at construction)
		panic("no id")
	}
	return snap.id
}

func (snap *Snapshot) AllOperations() []dag.Operation {
	return snap.Operations
}

func (snap *Snapshot) AppendOperation(op dag.Operation) {
	snap.Operations = append(snap.Operations, op)
}

// Clone returns a copy of the snapshot that operations can be applied to without
// the original noticing, and conversely. Operations and identities are shared, as
// they don't change once created.
func (snap *Snapshot) Clone() *Snapshot {
	clone := *snap
	clone.Columns = slices.Clone(snap.Columns)
	clone.Items = slices.Clone(snap.Items)
	clone.Actors = slices.Clone(snap.Actors)
	clone.Operations = slices.Clone(snap.Operations)
	clone.aliases = maps.Clone(snap.aliases)
	return &clone
}

// EditTime returns the last time the board was modified
func (snap *Snapshot) EditTime() time.Time {
	if len(snap.Operations) == 0 {
		return time.Unix(0, 0)
	}

	return snap.Operations[len(snap.Operations)-1].Time()
}

// SearchColumn will search for a column matching the given id
func (snap *Snapshot) SearchColumn(id entity.CombinedId) (*Column, error) {
	for _, column := range snap.Columns {
		if column.CombinedId == id {
			return &column, nil
		}
	}

	return nil, fmt.Errorf("column not found")
}

// SearchItem returns the item that the given id designates, as operations do:
// its own id, or the id of another addition of its entity, or of a draft
// converted into its entity, see itemIndex.
func (snap *Snapshot) SearchItem(id entity.CombinedId) (*Item, error) {
	for _, item := range snap.Items {
		if item.CombinedId == id {
			return &item, nil
		}
	}
	for alias := range snap.aliases {
		if entity.CombineIds(snap.Id(), alias) != id {
			continue
		}
		if i, ok := snap.itemIndex(alias); ok {
			item := snap.Items[i]
			return &item, nil
		}
	}

	return nil, fmt.Errorf("item not found")
}

// ItemsOf returns the items of a column, in order. An empty id gives the items
// without a column.
func (snap *Snapshot) ItemsOf(column entity.Id) []Item {
	var result []Item
	for _, item := range snap.Items {
		if item.Column == column {
			result = append(result, item)
		}
	}
	return result
}

// append the operation author to the actors list
func (snap *Snapshot) addActor(actor identity.Interface) {
	for _, a := range snap.Actors {
		if actor.Id() == a.Id() {
			return
		}
	}

	snap.Actors = append(snap.Actors, actor)
}

// compareOrder orders columns, and items, by position then by id.
func compareOrder(positionA string, idA entity.Id, positionB string, idB entity.Id) int {
	return cmp.Or(
		strings.Compare(positionA, positionB),
		strings.Compare(idA.String(), idB.String()),
	)
}

// columnIndex returns the index of the column with this id, false if it is not
// present.
func (snap *Snapshot) columnIndex(id entity.Id) (int, bool) {
	i := slices.IndexFunc(snap.Columns, func(column Column) bool { return column.Id == id })
	return i, i >= 0
}

// insertColumn adds a column at its place in the order.
func (snap *Snapshot) insertColumn(column Column) {
	i, _ := slices.BinarySearchFunc(snap.Columns, column, func(a, b Column) int {
		return compareOrder(a.Position, a.Id, b.Position, b.Id)
	})
	snap.Columns = slices.Insert(snap.Columns, i, column)
}

// itemIndex returns the index of the item that an operation designates by this
// id, false if no such item is present. An id designates the item that its
// operation added, or the one it is an alias of, see Snapshot.aliases. Two
// people adding the same bug at the same time then designate the same item in
// what they do next, whichever of their two operations added it.
//
// Once its item is removed, an id designates nothing, even when the entity of
// the item is added again, as a new item.
func (snap *Snapshot) itemIndex(id entity.Id) (int, bool) {
	if target, ok := snap.aliases[id]; ok {
		id = target
	}
	i := slices.IndexFunc(snap.Items, func(item Item) bool { return item.Id == id })
	return i, i >= 0
}

// alias makes id designate the item with the id target, see Snapshot.aliases.
func (snap *Snapshot) alias(id entity.Id, target entity.Id) {
	if snap.aliases == nil {
		snap.aliases = make(map[entity.Id]entity.Id)
	}
	snap.aliases[id] = target
}

// holder returns the id of the item referring to this entity, false if the board
// doesn't hold it. A board holds an entity once, by its namespace and its id.
func (snap *Snapshot) holder(ref Reference) (entity.Id, bool) {
	i := slices.IndexFunc(snap.Items, func(item Item) bool { return item.Entity == ref })
	if i < 0 {
		return "", false
	}
	return snap.Items[i].Id, true
}

// insertItem adds an item at its place in the order.
func (snap *Snapshot) insertItem(item Item) {
	i, _ := slices.BinarySearchFunc(snap.Items, item, func(a, b Item) int {
		return compareOrder(a.Position, a.Id, b.Position, b.Id)
	})
	snap.Items = slices.Insert(snap.Items, i, item)
}

// placement returns the column that an operation gives to an item: the one it
// names if it is present, otherwise none.
func (snap *Snapshot) placement(column entity.Id) entity.Id {
	if _, ok := snap.columnIndex(column); ok {
		return column
	}
	return ""
}
