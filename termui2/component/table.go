// Table: the widths of the columns of a table, following the width of the
// terminal and what the columns hold.

package component

import (
	"cmp"
	"slices"
)

// TableColumn is a column of a table, for LayoutTable to size.
type TableColumn struct {
	// Min is the narrowest the column gets, and Max the width of its widest
	// content: the column grows from one toward the other when the table has
	// room. A column with neither is hidden.
	Min, Max int
	// Drop orders the hiding of the columns when the table is too narrow for
	// their minimums, the highest first, and their growth when it has room,
	// the lowest first. A column with none is never hidden.
	Drop int
	// First tells whether the column grows before the others, such as the
	// title.
	First bool
}

// LayoutTable returns the width of each column of a table width cells wide,
// the columns a space apart, 0 for a column hidden. Each column gets its
// minimum, hiding columns in their drop order until the minimums fit. Then
// the columns marked First grow toward their maximum, sharing the room. The
// others grow one after the other, the lowest drop first: to their maximum
// when the room left allows it, and then, with what remains, toward it. No
// column grows past its widest content: the room left after that stays at the
// end of the rows.
func LayoutTable(width int, columns []TableColumn) []int {
	shown := make([]bool, len(columns))
	for i, c := range columns {
		shown[i] = c.Min > 0 || c.Max > 0
	}
	// used returns the cells the minimums of the columns shown take, with the
	// spaces between them
	used := func() int {
		total, count := 0, 0
		for i, c := range columns {
			if shown[i] {
				total += c.Min
				count++
			}
		}
		return total + max(count-1, 0)
	}
	for used() > width {
		drop := -1
		for i, c := range columns {
			if shown[i] && c.Drop > 0 && (drop < 0 || c.Drop > columns[drop].Drop) {
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		shown[drop] = false
	}

	widths := make([]int, len(columns))
	for i, c := range columns {
		if shown[i] {
			widths[i] = c.Min
		}
	}
	room := width - used()

	// too narrow even for the columns never hidden: the first ones shrink,
	// keeping a cell
	for i, c := range columns {
		if room < 0 && shown[i] && c.First {
			shrink := min(-room, widths[i]-1)
			widths[i] -= shrink
			room += shrink
		}
	}

	for room > 0 {
		grew := false
		for i, c := range columns {
			if room > 0 && shown[i] && c.First && widths[i] < c.Max {
				widths[i]++
				room--
				grew = true
			}
		}
		if !grew {
			break
		}
	}

	var others []int
	for i, c := range columns {
		if shown[i] && !c.First {
			others = append(others, i)
		}
	}
	slices.SortStableFunc(others, func(a, b int) int { return cmp.Compare(columns[a].Drop, columns[b].Drop) })
	// whole first, for a column to show all it holds rather than several
	// columns falling short of it
	for _, whole := range []bool{true, false} {
		for _, i := range others {
			want := columns[i].Max - widths[i]
			if want <= 0 || (whole && want > room) {
				continue
			}
			grow := min(want, room)
			widths[i] += grow
			room -= grow
		}
	}
	return widths
}
