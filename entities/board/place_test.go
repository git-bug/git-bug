package board

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

func TestPlace(t *testing.T) {
	repo := repository.NewMockRepoClock()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)

	unix := time.Now().Unix()
	absent := entity.DeriveId([]byte("absent"))

	order := func(b *Board, column entity.Id) []entity.Id {
		var ids []entity.Id
		for _, item := range b.Compile().ItemsOf(column) {
			ids = append(ids, item.Id)
		}
		return ids
	}

	// newBoard returns a board with a column holding drafts at these positions, the
	// id of the column, and the ids of the drafts in order
	newBoard := func(t *testing.T, positions ...string) (*Board, entity.Id, []entity.Id) {
		b, _, err := Create(rene, unix, "Roadmap", "", nil)
		require.NoError(t, err)
		column := NewAddColumnOp(rene, unix, "To do", "a0", false)
		b.Append(column)
		for _, position := range positions {
			b.Append(NewAddItemDraftOp(rene, unix, "a draft", column.Id(), position))
		}
		return b, column.Id(), order(b, column.Id())
	}

	// add adds a draft, and returns its id
	add := func(t *testing.T, b *Board, column, after, before entity.Id) entity.Id {
		_, op, err := AddItemDraft(b, rene, unix, "new", column, after, before, nil)
		require.NoError(t, err)
		return op.Id()
	}

	t.Run("between two items", func(t *testing.T) {
		b, column, ids := newBoard(t, "a0", "a1", "a2")
		before := len(b.Operations())
		added := add(t, b, column, ids[0], ids[1])
		require.Equal(t, []entity.Id{ids[0], added, ids[1], ids[2]}, order(b, column))
		require.Len(t, b.Operations(), before+1)

		ref := Reference{Namespace: "bugs", Id: entity.DeriveId([]byte("a bug"))}
		_, op, err := AddItemEntity(b, rene, unix, ref, column, ids[1], ids[2], nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{ids[0], added, ids[1], op.Id(), ids[2]}, order(b, column))
	})

	t.Run("without a neighbour", func(t *testing.T) {
		b, column, ids := newBoard(t, "a0", "a1")
		top := add(t, b, column, "", ids[0])
		bottom := add(t, b, column, ids[1], "")
		last := add(t, b, column, "", "")
		require.Equal(t, []entity.Id{top, ids[0], ids[1], bottom, last}, order(b, column))

		b, column, _ = newBoard(t)
		added := add(t, b, column, "", "")
		require.Equal(t, []entity.Id{added}, order(b, column))
	})

	t.Run("right next to a single neighbour", func(t *testing.T) {
		// the position is random: far from the neighbour, it would often be past the
		// next items
		for range 20 {
			b, column, ids := newBoard(t, "a0", "a1", "a2", "a3")
			below := add(t, b, column, ids[0], "")
			above := add(t, b, column, "", ids[3])
			require.Equal(t, []entity.Id{ids[0], below, ids[1], ids[2], above, ids[3]}, order(b, column))
		}

		// the next item has the same position
		b, column, ids := newBoard(t, "a0", "a0")
		below := add(t, b, column, ids[0], "")
		above := add(t, b, column, "", ids[1])
		require.Equal(t, []entity.Id{ids[0], below, above, ids[1]}, order(b, column))
	})

	t.Run("neighbours no longer next to each other", func(t *testing.T) {
		b, column, ids := newBoard(t, "a0", "a1", "a2")
		added := add(t, b, column, ids[0], ids[2])
		got := order(b, column)
		require.Len(t, got, 4)
		require.Equal(t, ids[0], got[0])
		require.ElementsMatch(t, []entity.Id{ids[1], added}, got[1:3])
		require.Equal(t, ids[2], got[3])
	})

	t.Run("neighbours that moved since", func(t *testing.T) {
		for _, tc := range []struct {
			name          string
			after, before int
			expected      int
		}{
			// 0 to 2 are in the column, in order, 3 is in another one, 4 is not on the board
			{"before in another column", 0, 3, 1},
			{"before gone", 0, 4, 1},
			{"after in another column", 3, 2, 2},
			{"after gone", 4, 2, 2},
			{"in the other order", 1, 0, 2},
			{"now the same item", 1, 1, 2},
		} {
			b, column, ids := newBoard(t, "a0", "a1", "a2")
			other := NewAddColumnOp(rene, unix, "Done", "a1", false)
			b.Append(other)
			neighbours := append(slices.Clone(ids), add(t, b, other.Id(), "", ""), absent)

			added := add(t, b, column, neighbours[tc.after], neighbours[tc.before])
			require.Equal(t, slices.Insert(ids, tc.expected, added), order(b, column), tc.name)
		}
	})

	t.Run("between two items with the same position", func(t *testing.T) {
		// the second one, and the next with that position, move first
		b, column, ids := newBoard(t, "a0", "a1", "a1", "a1", "a2")
		before := len(b.Operations())
		metadata := map[string]string{"key": "value"}
		_, added, err := AddItemDraft(b, rene, unix, "new", column, ids[1], ids[2], metadata)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{ids[0], ids[1], added.Id(), ids[2], ids[3], ids[4]}, order(b, column))

		ops := b.Operations()[before:]
		require.Len(t, ops, 3)
		for i, op := range ops[:2] {
			move, ok := op.(*MoveItemOperation)
			require.True(t, ok)
			require.Equal(t, ids[2+i], move.Item)
			require.Nil(t, move.Column)
			require.Empty(t, move.AllMetadata())
		}
		require.Equal(t, added.Id(), ops[2].Id())
		require.Equal(t, metadata, ops[2].AllMetadata())

		// up to the bottom of the column
		b, column, ids = newBoard(t, "a0", "a0")
		added2 := add(t, b, column, ids[0], ids[1])
		require.Equal(t, []entity.Id{ids[0], added2, ids[1]}, order(b, column))
	})

	t.Run("move items", func(t *testing.T) {
		b, column, ids := newBoard(t, "a0", "a1", "a1", "a1", "a2")
		other := NewAddColumnOp(rene, unix, "Done", "a1", false)
		b.Append(other)
		elsewhere := add(t, b, other.Id(), "", "")

		// in the order given, from several columns
		ops, err := MoveItems(b, rene, unix, []entity.Id{ids[4], elsewhere}, column, ids[1], ids[2], nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{ids[0], ids[1], ids[4], elsewhere, ids[2], ids[3]}, order(b, column))
		require.Empty(t, order(b, other.Id()))

		// the column is only set for the item that changes column
		require.Len(t, ops, 2)
		require.Nil(t, ops[0].Column)
		require.Equal(t, column, *ops[1].Column)

		// out of any column
		_, err = MoveItems(b, rene, unix, []entity.Id{ids[0]}, "", "", "", nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{ids[0]}, order(b, ""))
	})

	t.Run("items designated by an alias", func(t *testing.T) {
		b, column, ids := newBoard(t, "a0", "a2")
		ref := Reference{Namespace: "bugs", Id: entity.DeriveId([]byte("a bug"))}
		held := NewAddItemEntityOp(rene, unix, ref, column, "a1")
		alias := NewAddItemEntityOp(rene, unix, ref, column, "a1")
		b.Append(held)
		b.Append(alias)

		added := add(t, b, column, alias.Id(), ids[1])
		require.Equal(t, []entity.Id{ids[0], held.Id(), added, ids[1]}, order(b, column))
		_, err := MoveItems(b, rene, unix, []entity.Id{alias.Id()}, column, ids[1], "", nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{ids[0], added, ids[1], held.Id()}, order(b, column))
		_, err = MoveItems(b, rene, unix, []entity.Id{held.Id(), alias.Id()}, column, "", "", nil)
		require.Error(t, err)
	})

	t.Run("nothing appended", func(t *testing.T) {
		// the first two have the same position: placing between them makes room
		b, column, ids := newBoard(t, "a0", "a0", "a1")
		other := NewAddColumnOp(rene, unix, "Done", "a1", false)
		b.Append(other)
		elsewhere := add(t, b, other.Id(), "", "")
		before := len(b.Operations())

		ops, err := MoveItems(b, rene, unix, nil, column, ids[0], ids[1], nil)
		require.NoError(t, err)
		require.Empty(t, ops)

		for _, tc := range []struct {
			name                  string
			title                 string
			column, after, before entity.Id
		}{
			{"invalid operation", "", column, ids[0], ids[1]},
			{"absent column", "new", absent, "", ""},
			{"absent neighbour", "new", column, absent, ""},
			{"neighbour in another column", "new", column, elsewhere, ""},
			{"neither neighbour there", "new", column, elsewhere, absent},
		} {
			_, _, err := AddItemDraft(b, rene, unix, tc.title, tc.column, tc.after, tc.before, nil)
			require.Error(t, err, tc.name)
		}

		_, err = MoveItems(b, rene, unix, []entity.Id{absent}, column, "", "", nil)
		require.Error(t, err)
		_, err = MoveItems(b, rene, unix, []entity.Id{ids[0], ids[0]}, column, "", "", nil)
		require.Error(t, err)
		// next to itself
		_, err = MoveItems(b, rene, unix, []entity.Id{ids[0]}, column, ids[0], "", nil)
		require.Error(t, err)

		require.Len(t, b.Operations(), before)
	})

	t.Run("columns", func(t *testing.T) {
		b, _, err := Create(rene, unix, "Roadmap", "", nil)
		require.NoError(t, err)
		b.Append(NewAddColumnOp(rene, unix, "a column", "a0", false))
		b.Append(NewAddColumnOp(rene, unix, "a column", "a0", false))
		columns := func() []entity.Id {
			var ids []entity.Id
			for _, column := range b.Compile().Columns {
				ids = append(ids, column.Id)
			}
			return ids
		}
		first, second := columns()[0], columns()[1]

		// between two columns with the same position, then at the end
		_, between, err := AddColumn(b, rene, unix, "between", false, first, second, nil)
		require.NoError(t, err)
		_, last, err := AddColumn(b, rene, unix, "last", false, "", "", nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{first, between.Id(), second, last.Id()}, columns())

		_, err = MoveColumn(b, rene, unix, last.Id(), "", first, nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{last.Id(), first, between.Id(), second}, columns())

		before := len(b.Operations())
		_, _, err = AddColumn(b, rene, unix, "new", false, absent, "", nil)
		require.Error(t, err)
		_, err = MoveColumn(b, rene, unix, absent, "", "", nil)
		require.Error(t, err)
		_, err = MoveColumn(b, rene, unix, first, first, "", nil)
		require.Error(t, err)
		require.Len(t, b.Operations(), before)
	})
}
