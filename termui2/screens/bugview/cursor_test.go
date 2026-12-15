package bugview

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCursor(t *testing.T) {
	const h = 5
	layouts := map[string]struct {
		spans []span
		lines int
	}{
		"short stops":                      {spans: []span{{0, 2}, {3, 5}, {6, 8}}, lines: 9},
		"a stop taller than the screen":    {spans: []span{{0, 2}, {3, 15}, {16, 18}}, lines: 19},
		"events taller than the screen":    {spans: []span{{0, 2}, {14, 16}}, lines: 17},
		"lines after the last stop":        {spans: []span{{0, 2}, {3, 4}}, lines: 20},
		"the title, with no line, on top":  {spans: []span{{0, 0}, {0, 12}, {13, 14}}, lines: 15},
		"a tall stop after a tall stop":    {spans: []span{{0, 9}, {10, 22}}, lines: 23},
		"stops that fill the screen alone": {spans: []span{{0, 5}, {5, 10}, {10, 15}}, lines: 15},
	}

	// walk presses a key until the cursor is on the last stop in the direction
	// and the screen shows the end of the column in that direction, and
	// returns the lines shown on the way.
	walk := func(t *testing.T, step func([]span, int, int, int) (int, int), spans []span, lines, sel, offset int) map[int]bool {
		seen := map[int]bool{}
		show := func() {
			for l := offset; l < min(offset+h, lines); l++ {
				seen[l] = true
			}
		}
		show()
		for range 100 {
			sel, offset = step(spans, sel, offset, h)
			offset = max(min(offset, lines-h), 0)
			show()
			if len(seen) == lines {
				return seen
			}
		}
		t.Fatalf("the cursor stalls with lines unseen")
		return nil
	}

	for name, l := range layouts {
		t.Run(name, func(t *testing.T) {
			t.Run("shows every line going down", func(t *testing.T) {
				seen := walk(t, down, l.spans, l.lines, 0, 0)
				require.Len(t, seen, l.lines)
			})
			t.Run("shows every line going up", func(t *testing.T) {
				seen := walk(t, up, l.spans, l.lines, len(l.spans)-1, max(l.lines-h, 0))
				require.Len(t, seen, l.lines)
			})
			t.Run("moves down to the next stop, showing its beginning", func(t *testing.T) {
				for sel := range len(l.spans) - 1 {
					// the end of the stop shows at the bottom
					offset := max(l.spans[sel].end-h, 0)
					bottom := offset + h
					next, offset := down(l.spans, sel, offset, h)
					if l.spans[sel+1].start-bottom >= h {
						require.Equal(t, sel, next, "more than a screen of events comes first")
						continue
					}
					require.Equal(t, sel+1, next)
					require.True(t, shows(l.spans[next].start, offset, h), "stop %d", next)
				}
			})
			t.Run("moves up to the previous stop, showing its end", func(t *testing.T) {
				for sel := 1; sel < len(l.spans); sel++ {
					// the beginning of the stop shows at the top
					offset := l.spans[sel].start
					top := offset
					prev, offset := up(l.spans, sel, offset, h)
					if top-l.spans[sel-1].end >= h {
						require.Equal(t, sel, prev, "more than a screen of events comes first")
						continue
					}
					require.Equal(t, sel-1, prev)
					// its last line, or the top for the title, which has none
					end := max(l.spans[prev].end-1, l.spans[prev].start)
					require.True(t, shows(end, offset, h), "stop %d", prev)
				}
			})
		})
	}
}

// shows tells whether a column shown h lines at a time from offset shows the
// line.
func shows(line, offset, h int) bool {
	return line >= offset && line < offset+h
}
