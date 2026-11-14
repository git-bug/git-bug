package text

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	t.Run("spec examples", func(t *testing.T) {
		// the examples of testdata/text.json in the spec; the lone surrogate,
		// which a Go string can't hold, is given as the bytes of its encoding
		cases := []struct {
			name      string
			input     string
			text      bool
			multiline bool
			blank     bool
			length    int
		}{
			{"a word", "crash", true, true, false, 5},
			{"empty", "", true, true, true, 0},
			{"spaces only", "   ", true, true, true, 3},
			{"a no-break space and an ideographic space", "\u00a0\u3000", true, true, true, 2},
			{"a zero width space, of category Cf", "\u200b", true, true, true, 1},
			{"a private-use character, of category Co", "\ue000", true, true, true, 1},
			{"the last private-use character", "\U0010fffd", true, true, true, 1},
			{"a Hangul filler, of category Lo, displays as nothing", "\u3164", true, true, true, 1},
			{"a braille pattern blank, of category So, displays as nothing", "\u2800", true, true, true, 1},
			{"a variation selector alone", "\ufe0f", true, true, true, 1},
			{"a combining grapheme joiner, a default ignorable code point", "\u034f", true, true, true, 1},
			{"a zero width no-break space, or byte order mark", "\ufeff", true, true, true, 1},
			{"a soft hyphen", "\u00ad", true, true, true, 1},
			{"reserved, a default ignorable code point: in the list", "\u2065", true, true, true, 1},
			{"a followed by a tag character: a is not blank", "a\U000e0041", true, true, false, 2},
			{"a zero width space between letters", "a\u200bb", true, true, false, 3},
			{"a combining mark alone, of category M", "\u0301", true, true, false, 1},
			{"é as U+00E9", "\u00e9pique", true, true, false, 6},
			{"é as e followed by U+0301", "e\u0301pique", true, true, false, 7},
			{"U+1F41B, 4 bytes in UTF-8", "\U0001f41b", true, true, false, 1},
			{"the replacement character, of category So", "\ufffd", true, true, false, 1},
			{"a code point unassigned in Unicode 17.0.0, outside the list", "\u0378", true, true, false, 1},
			{"unassigned, the last code point of plane 1 before its noncharacters", "\U0001fffd", true, true, false, 1},
			{"a right-to-left mark is allowed", "\u05d0\u200f", true, true, false, 2},
			{"U+00A0, the first code point after the control characters", "\u00a0", true, true, true, 1},
			{"U+202F, the first code point after the overrides", "\u202f", true, true, true, 1},
			{"U+FDCF, the code point before the noncharacters", "\ufdcf", true, true, false, 1},
			{"U+FDF0, the code point after the noncharacters", "\ufdf0", true, true, false, 1},
			{"an isolate that is closed", "a\u2066b\u2069", true, true, false, 4},
			{"nested isolates, each closed", "\u2067a\u2068b\u2069c\u2069", true, true, false, 7},
			{"an isolate left open", "a\u2067b", false, false, false, 3},
			{"U+2069 closes no isolate", "a\u2069b", false, false, false, 3},
			{"U+2069 before the isolate it would close", "\u2069\u2067a", false, false, false, 3},
			{"isolates closed on their own line", "\u2067a\u2069\n\u2068b\u2069", false, true, false, 7},
			{"an isolate left open at the end of its line", "\u2067a\nb\u2069", false, false, false, 5},
			{"U+2028 does not end a line", "\u2067a\u2028b\u2069", false, true, false, 5},
			{"U+2029 ends a line", "\u2067a\u2029b\u2069", false, false, false, 5},
			{"a tab", "a\tb", false, true, false, 3},
			{"a line feed", "a\nb", false, true, false, 3},
			{"a carriage return and a line feed", "a\r\nb", false, true, false, 4},
			{"line breaks, a tab and a space", "\n\t ", false, true, true, 3},
			{"a line separator: multi-line only", "a\u2028b", false, true, false, 3},
			{"a line separator alone", "\u2028", false, true, true, 1},
			{"a paragraph separator: multi-line only", "a\u2029b", false, true, false, 3},
			{"a vertical tab, a control character", "a\vb", false, false, false, 3},
			{"a NUL", "a\x00b", false, false, false, 3},
			{"the last control character of the first range", "a\x1fb", false, false, false, 3},
			{"DEL", "a\x7fb", false, false, false, 3},
			{"the first control character of the second range", "a\u0080b", false, false, false, 3},
			{"a next line, a control character", "a\u0085b", false, false, false, 3},
			{"the last control character", "a\u009fb", false, false, false, 3},
			{"a left-to-right embedding", "a\u202ab", false, false, false, 3},
			{"a right-to-left override", "a\u202eb", false, false, false, 3},
			{"a lone surrogate, U+D800, encoded as UTF-8 encodes a code point", "a\xed\xa0\x80b", false, false, false, 3},
			{"the first noncharacter of the range", "a\ufdd0b", false, false, false, 3},
			{"the last noncharacter of the range", "a\ufdefb", false, false, false, 3},
			{"a noncharacter, the last but one code point of plane 0", "a\ufffeb", false, false, false, 3},
			{"a noncharacter, the last code point of plane 0", "a\uffffb", false, false, false, 3},
			{"U+1FFFE, a noncharacter", "a\U0001fffe", false, false, false, 2},
			{"U+10FFFF, a noncharacter", "a\U0010ffff", false, false, false, 2},
		}

		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				require.Equal(t, c.text, SafeOneLine(c.input), "text")
				require.Equal(t, c.multiline, Safe(c.input), "multi-line text")
				require.Equal(t, c.blank, Empty(c.input), "blank")
				if utf8.ValidString(c.input) {
					// what isn't UTF-8 isn't text either: its length matters to no
					// format
					require.Equal(t, c.length, Length(c.input), "length")
				}
			})
		}
	})

	t.Run("more examples", func(t *testing.T) {
		cases := []struct {
			name      string
			input     string
			text      bool
			multiline bool
		}{
			{"a bell, a control character", "a\x07b", false, false},
			{"invalid UTF-8", "\xA0\xA1", false, false},
			{"truncated UTF-8", "caf\xC3", false, false},
			// format characters are legitimate: emoji ZWJ sequences, ZWNJ in
			// Persian and Indic scripts
			{"an emoji ZWJ sequence", "\U0001F468\u200d\U0001F469\u200d\U0001F467", true, true},
			{"a ZWNJ", "می\u200cخوام", true, true},
			{"isolates closed on each line", "\u2066a\u2069\r\n\u2067b\u2069", false, true},
		}

		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				require.Equal(t, c.text, SafeOneLine(c.input), "text")
				require.Equal(t, c.multiline, Safe(c.input), "multi-line text")
			})
		}
	})

	t.Run("cleanup", func(t *testing.T) {
		cases := []struct {
			name      string
			input     string
			multiline string
			text      string
		}{
			{"forbidden characters", "a\u202eb\ufffe\x07c", "abc", "abc"},
			{"invalid UTF-8", "a\xA0b", "a\ufffdb", "a\ufffdb"},
			{"line breaks and separators", " a\r\nb\u2028c\u2029d\te ", "a\nb\u2028c\u2029d\te", "abcde"},
			{"an isolate left open", "a\u2067b", "ab", "ab"},
			{"a close with no isolate open", "a\u2069b\u2066c\u2069", "ab\u2066c\u2069", "ab\u2066c\u2069"},
			{"nested isolates, the outer one left open", "\u2067a\u2068b\u2069c", "a\u2068b\u2069c", "a\u2068b\u2069c"},
			{"an isolate open across lines", "\u2067a\nb\u2069", "a\nb", "\u2067ab\u2069"},
			{"isolates left open on several lines", "\u2066a\u2067b\u2069\u2068\nc\u2067\u2068d\u2069\re\u2066", "a\u2067b\u2069\nc\u2068d\u2069\re", "a\u2067b\u2069c\u2068d\u2069e"},
		}

		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				multiline := Cleanup(c.input)
				require.Equal(t, c.multiline, multiline, "multi-line text")
				require.True(t, Safe(multiline))
				text := CleanupOneLine(c.input)
				require.Equal(t, c.text, text, "text")
				require.True(t, SafeOneLine(text))
			})
		}
	})
}
