package connections

import (
	"encoding/base64"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/api/graphql/models"
)

func TestConnection(t *testing.T) {
	type connection struct {
		nodes   []string
		cursors []string
		info    models.PageInfo
		total   int
	}

	// paginate returns the page of the source for this input
	paginate := func(source []string, input models.ConnectionInput) (*connection, error) {
		edger := func(_ string, offset int) Edge {
			return CursorEdge{Cursor: OffsetToCursor(offset)}
		}
		conMaker := func(edges []*CursorEdge, nodes []string, info *models.PageInfo, total int) (*connection, error) {
			con := &connection{nodes: nodes, info: *info, total: total}
			for _, edge := range edges {
				con.cursors = append(con.cursors, edge.Cursor)
			}
			return con, nil
		}
		return Connection(source, edger, conMaker, input)
	}

	cursor := func(offset int) *string { return new(OffsetToCursor(offset)) }
	source := []string{"a", "b", "c", "d", "e"}

	for _, tc := range []struct {
		name  string
		input models.ConnectionInput
		// the page is source[start:end]
		start, end int
	}{
		{"everything", models.ConnectionInput{}, 0, 5},
		{"first", models.ConnectionInput{First: new(2)}, 0, 2},
		{"first, more than there is", models.ConnectionInput{First: new(9)}, 0, 5},
		{"first, none", models.ConnectionInput{First: new(0)}, 0, 0},
		{"last", models.ConnectionInput{Last: new(2)}, 3, 5},
		{"last, more than there is", models.ConnectionInput{Last: new(9)}, 0, 5},
		{"after", models.ConnectionInput{After: cursor(1)}, 2, 5},
		{"after the last one", models.ConnectionInput{After: cursor(4)}, 5, 5},
		{"after, past the end", models.ConnectionInput{After: cursor(7)}, 5, 5},
		{"after, as far as it goes", models.ConnectionInput{After: cursor(math.MaxInt)}, 5, 5},
		{"before", models.ConnectionInput{Before: cursor(3)}, 0, 3},
		{"before the first one", models.ConnectionInput{Before: cursor(0)}, 0, 0},
		{"before, past the end", models.ConnectionInput{Before: cursor(7)}, 0, 5},
		{"first after", models.ConnectionInput{First: new(2), After: cursor(0)}, 1, 3},
		{"last before", models.ConnectionInput{Last: new(2), Before: cursor(4)}, 2, 4},
		{"after and before", models.ConnectionInput{After: cursor(0), Before: cursor(3)}, 1, 3},
		{"after and before, the other way around", models.ConnectionInput{After: cursor(3), Before: cursor(1)}, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			con, err := paginate(source, tc.input)
			require.NoError(t, err)

			expected := &connection{
				nodes: source[tc.start:tc.end],
				info:  models.PageInfo{HasPreviousPage: tc.start > 0, HasNextPage: tc.end < len(source)},
				total: len(source),
			}
			for i := tc.start; i < tc.end; i++ {
				expected.cursors = append(expected.cursors, OffsetToCursor(i))
			}
			if tc.start < tc.end {
				expected.info.StartCursor = OffsetToCursor(tc.start)
				expected.info.EndCursor = OffsetToCursor(tc.end - 1)
			}
			require.Equal(t, expected, con)
		})
	}

	t.Run("nothing to paginate", func(t *testing.T) {
		for _, input := range []models.ConnectionInput{{}, {First: new(2), After: cursor(3)}, {Last: new(2), Before: cursor(3)}} {
			con, err := paginate(nil, input)
			require.NoError(t, err)
			require.Equal(t, &connection{}, con)
		}
	})

	t.Run("page after page", func(t *testing.T) {
		// the source becomes shorter than what was read
		var got []string
		input := models.ConnectionInput{First: new(2)}
		for _, source := range [][]string{source, source, source[:2]} {
			con, err := paginate(source, input)
			require.NoError(t, err)
			got = append(got, con.nodes...)
			if !con.info.HasNextPage {
				break
			}
			input.After = &con.info.EndCursor
		}
		require.Equal(t, source[:4], got)
	})

	t.Run("invalid", func(t *testing.T) {
		encode := func(s string) *string { return new(base64.StdEncoding.EncodeToString([]byte(s))) }
		for _, input := range []models.ConnectionInput{
			{First: new(-1)},
			{Last: new(-1)},
			{After: new("")},
			{After: new("not base64")},
			{After: encode("3")},
			{After: encode("cursor:")},
			{After: encode("cursor:-1")},
			{After: encode("cursor:99999999999999999999")},
			{Before: encode("cursor:a")},
		} {
			_, err := paginate(source, input)
			require.Error(t, err)
		}
	})
}
