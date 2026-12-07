// Package connections implement a generic GraphQL relay connection
package connections

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/git-bug/git-bug/api/graphql/models"
)

const cursorPrefix = "cursor:"

// Edge define the contract for an edge in a relay connection
type Edge interface {
	GetCursor() string
}

// OffsetToCursor create the cursor string from an offset
func OffsetToCursor(offset int) string {
	str := fmt.Sprintf("%v%v", cursorPrefix, offset)
	return base64.StdEncoding.EncodeToString([]byte(str))
}

// CursorToOffset re-derives the offset from the cursor string.
func CursorToOffset(cursor string) (int, error) {
	decoded, err := base64.StdEncoding.DecodeString(cursor)
	if err != nil {
		return 0, fmt.Errorf("invalid cursor %q", cursor)
	}
	str, ok := strings.CutPrefix(string(decoded), cursorPrefix)
	if !ok {
		return 0, fmt.Errorf("invalid cursor %q", cursor)
	}
	offset, err := strconv.Atoi(str)
	if err != nil || offset < 0 {
		return 0, fmt.Errorf("invalid cursor %q", cursor)
	}
	return offset, nil
}

// EdgeMaker defines a function that takes a NodeType and an offset and
// create an Edge. Its cursor must be the one of OffsetToCursor.
type EdgeMaker[NodeType any] func(value NodeType, offset int) Edge

// ConMaker defines a function that creates a ConnectionType
type ConMaker[NodeType any, EdgeType Edge, ConType any] func(
	edges []*EdgeType,
	nodes []NodeType,
	info *models.PageInfo,
	totalCount int) (*ConType, error)

// Connection will paginate a source according to the input of a relay connection.
//
// A cursor can be past the end of the source, which may have become shorter since
// the client got it: nothing comes after it, and everything before.
func Connection[NodeType any, EdgeType Edge, ConType any](
	source []NodeType,
	edgeMaker EdgeMaker[NodeType],
	conMaker ConMaker[NodeType, EdgeType, ConType],
	input models.ConnectionInput) (*ConType, error) {

	emptyCon, _ := conMaker(nil, nil, &models.PageInfo{}, 0)

	// the page is source[start:end]
	start, end := 0, len(source)

	if input.After != nil {
		offset, err := CursorToOffset(*input.After)
		if err != nil {
			return emptyCon, err
		}
		start = min(offset, len(source)-1) + 1
	}

	if input.Before != nil {
		offset, err := CursorToOffset(*input.Before)
		if err != nil {
			return emptyCon, err
		}
		end = min(offset, len(source))
		// nothing is between the two when before comes first
		start = min(start, end)
	}

	if input.First != nil {
		if *input.First < 0 {
			return emptyCon, fmt.Errorf("first less than zero")
		}
		// remove elements from the end
		end = start + min(*input.First, end-start)
	}

	if input.Last != nil {
		if *input.Last < 0 {
			return emptyCon, fmt.Errorf("last less than zero")
		}
		// remove elements from the start
		start = end - min(*input.Last, end-start)
	}

	nodes := source[start:end]
	edges := make([]*EdgeType, len(nodes))
	pageInfo := &models.PageInfo{
		HasPreviousPage: start > 0,
		HasNextPage:     end < len(source),
	}
	for i, value := range nodes {
		edge := edgeMaker(value, start+i).(EdgeType)
		edges[i] = &edge
	}
	if len(edges) > 0 {
		pageInfo.StartCursor = (*edges[0]).GetCursor()
		pageInfo.EndCursor = (*edges[len(edges)-1]).GetCursor()
	}

	return conMaker(edges, nodes, pageInfo, len(source))
}
