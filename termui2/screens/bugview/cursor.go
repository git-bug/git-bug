// The cursor of the screen stops on the title, on each comment, and on each
// section of the sidebar that can change or that opens other screens. It moves
// down and up in a column of the screen, and ← and → move it between the
// timeline and the sidebar. It never skips a line: it scrolls through what is
// taller than the screen, or lies between two stops, before moving on.

package bugview

import "slices"

// stop is a place of the screen the cursor stops on.
type stop struct {
	kind stopKind
	// index is the comment or the section of the sidebar, by kind
	index int
}

type stopKind int

const (
	titleStop stopKind = iota
	commentStop
	sectionStop
)

// section is a section of the sidebar the cursor stops on.
type section int

const (
	statusSection section = iota
	labelsSection
	assigneesSection
	dependenciesSection
	dependentsSection
	boardsSection
)

func sectionStopOf(s section) stop {
	return stop{kind: sectionStop, index: int(s)}
}

// firstStop is where the cursor starts: on the description of the bug.
var firstStop = stop{kind: commentStop}

// sections returns the sections of the sidebar the cursor stops on, in order.
// Needed by only shows when other bugs need this one.
func (d *data) sections() []section {
	res := []section{statusSection, labelsSection, assigneesSection, dependenciesSection}
	if len(d.dependents) > 0 {
		res = append(res, dependentsSection)
	}
	return append(res, boardsSection)
}

// has tells whether the screen shows the stop.
func (d *data) has(s stop) bool {
	switch s.kind {
	case commentStop:
		return s.index < len(d.comments)
	case sectionStop:
		return slices.Contains(d.sections(), section(s.index))
	default:
		return true
	}
}

// column is a column of the screen the cursor moves in, rendered in lines.
type column struct {
	lines []string
	// stops are the stops of the column in order, and spans their lines
	stops []stop
	spans []span
}

// span is the lines of a stop, start included and end excluded. The title has
// none: it shows in the header, above the columns.
type span struct{ start, end int }

func (c *column) add(s stop, lines ...string) {
	start := len(c.lines)
	c.lines = append(c.lines, lines...)
	c.stops = append(c.stops, s)
	c.spans = append(c.spans, span{start: start, end: len(c.lines)})
}

// down moves the cursor down a column shown h lines at a time from offset,
// from the stop sel: it scrolls until the end of the stop shows, then moves to
// the next stop, showing all of it if it fits or else its beginning. It
// scrolls a screen at most, for no line to go unseen: when more than a screen
// of events lies before the next stop, the cursor stays until it shows. It
// returns the stop under the cursor and the first line shown, to clamp.
func down(spans []span, sel, offset, h int) (int, int) {
	if spans[sel].end > offset+h || sel == len(spans)-1 {
		// the rest of the stop, or what follows the last one
		return sel, offset + 1
	}
	next := spans[sel+1]
	if next.start >= offset+2*h {
		return sel, offset + h
	}
	target := max(offset, min(next.start, next.end-h))
	return sel + 1, min(target, offset+h)
}

// up is the reverse of down: it scrolls until the beginning of the stop shows,
// then moves to the previous stop, showing all of it if it fits or else its
// end.
func up(spans []span, sel, offset, h int) (int, int) {
	if spans[sel].start < offset || sel == 0 {
		// the rest of the stop, or what precedes the first one
		return sel, offset - 1
	}
	prev := spans[sel-1]
	if prev.end <= offset-h {
		return sel, offset - h
	}
	target := min(offset, max(prev.start, prev.end-h))
	return sel - 1, max(target, offset-h)
}
