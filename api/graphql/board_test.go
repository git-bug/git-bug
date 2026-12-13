package graphql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/api/auth"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/repository/repotest"
)

func TestBoards(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)

	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	rc, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	mrc.Add("_", rc)

	rene, err := rc.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rc.SetUserIdentity(t.Context(), rene))

	c := client.New(auth.Middleware(rene.Id())(NewHandler(mrc, nil, false)))

	// mutate runs the mutations, which must succeed
	mutate := func(query string) {
		var data map[string]any
		c.MustPost(query, &data)
	}

	// arg formats an optional argument of a mutation input: nothing for an empty
	// value, which is then null
	arg := func(name, value string) string {
		if value == "" {
			return ""
		}
		return fmt.Sprintf(", %s: %q", name, value)
	}

	// newBoard creates a board with columns of these names, in order, and returns
	// the id of the board and the ids of the columns
	newBoard := func(columns ...string) (string, []string) {
		var created struct {
			BoardCreate struct{ Board struct{ Id string } }
		}
		c.MustPost(`mutation { boardCreate(input: {title: "Roadmap"}) { board { id } } }`, &created)
		boardId := created.BoardCreate.Board.Id

		var ids []string
		for _, name := range columns {
			var last string
			if len(ids) > 0 {
				last = ids[len(ids)-1]
			}
			var added struct {
				BoardAddColumn struct{ Column struct{ Id string } }
			}
			c.MustPost(fmt.Sprintf(`mutation {
				boardAddColumn(input: {prefix: %q, name: %q%s}) { column { id } }
			}`, boardId, name, arg("after", last)), &added)
			ids = append(ids, added.BoardAddColumn.Column.Id)
		}
		return boardId, ids
	}

	// addDraft adds a draft to a column, after an item, and returns its id
	addDraft := func(boardId, title, column, after string) string {
		var added struct {
			BoardAddDraft struct{ Item struct{ Id string } }
		}
		c.MustPost(fmt.Sprintf(`mutation {
			boardAddDraft(input: {prefix: %q, title: %q%s%s}) { item { id } }
		}`, boardId, title, arg("column", column), arg("after", after)), &added)
		return added.BoardAddDraft.Item.Id
	}

	type item struct {
		Typename  string `json:"__typename"`
		Id        string
		Title     *string
		Column    *struct{ Name string }
		BugId     string
		Bug       *struct{ Title string }
		Namespace string
		EntityId  string
	}
	type items struct{ Nodes []item }
	type column struct {
		Id              string
		Name            string
		PriorityOrdered bool
		Items           items
	}
	type boardState struct {
		Columns            []column
		Items              items
		ItemsWithoutColumn items
	}

	// query returns the columns and the items of a board
	query := func(boardId string) boardState {
		const itemFields = `nodes {
			__typename id title column { name }
			... on BoardBugItem { bugId bug { title } }
			... on BoardUnknownItem { namespace entityId }
		}`
		var data struct {
			Repository struct{ Board boardState }
		}
		c.MustPost(fmt.Sprintf(`query { repository { board(prefix: %[1]q) {
			columns { id name priorityOrdered items { %[2]s } }
			items { %[2]s }
			itemsWithoutColumn { %[2]s }
		} } }`, boardId, itemFields), &data)
		return data.Repository.Board
	}

	// ids lists the ids of items
	ids := func(items items) []string {
		result := []string{}
		for _, item := range items.Nodes {
			result = append(result, item.Id)
		}
		return result
	}

	// names lists the names of columns
	names := func(columns []column) []string {
		var result []string
		for _, column := range columns {
			result = append(result, column.Name)
		}
		return result
	}

	t.Run("create with columns", func(t *testing.T) {
		var created struct {
			BoardCreate struct {
				Board struct {
					Id      string
					Columns []column
				}
			}
		}
		c.MustPost(`mutation {
			boardCreate(input: {title: "Roadmap", columns: [{name: "Backlog", priorityOrdered: true}, {name: "Doing"}, {name: "Done"}]}) {
				board { id columns { id name priorityOrdered } }
			}
		}`, &created)

		state := query(created.BoardCreate.Board.Id)
		require.Equal(t, []string{"Backlog", "Doing", "Done"}, names(state.Columns))
		require.True(t, state.Columns[0].PriorityOrdered)
		require.False(t, state.Columns[1].PriorityOrdered)
		require.Equal(t, names(state.Columns), names(created.BoardCreate.Board.Columns))

		// an invalid column, and there is no board
		before := len(rc.Boards().AllIds())
		var data map[string]any
		err := c.Post(`mutation {
			boardCreate(input: {title: "Roadmap", columns: [{name: "Todo"}, {name: " "}]}) { board { id } }
		}`, &data)
		require.ErrorContains(t, err, "column 2: ")
		require.Len(t, rc.Boards().AllIds(), before)
	})

	t.Run("columns and items, in order", func(t *testing.T) {
		boardId, columns := newBoard("Todo", "Done")
		spec := addDraft(boardId, "write the spec", columns[0], "")
		implement := addDraft(boardId, "implement it", columns[0], spec)

		b, _, err := rc.Bugs().New(t.Context(), "the parser crashes", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))

		type addBug struct {
			BoardAddBug struct {
				Item      struct{ Id string }
				Operation *struct{ Id string }
			}
		}
		addBugMutation := fmt.Sprintf(`mutation {
			boardAddBug(input: {prefix: %q, bugPrefix: %q, column: %q, before: %q}) { item { id } operation { id } }
		}`, boardId, b.Id().Human(), columns[0], spec)
		var added addBug
		c.MustPost(addBugMutation, &added)
		require.NotNil(t, added.BoardAddBug.Operation)
		crash := added.BoardAddBug.Item.Id

		state := query(boardId)
		require.Equal(t, []string{"Todo", "Done"}, names(state.Columns))
		require.Equal(t, []string{crash, spec, implement}, ids(state.Columns[0].Items))
		require.Equal(t, []string{crash, spec, implement}, ids(state.Items))
		require.Empty(t, ids(state.Columns[1].Items))
		require.Empty(t, ids(state.ItemsWithoutColumn))

		todo := state.Columns[0].Items.Nodes
		require.Equal(t, "BoardBugItem", todo[0].Typename)
		require.Equal(t, "the parser crashes", *todo[0].Title)
		require.Equal(t, b.Id().String(), todo[0].BugId)
		require.Equal(t, "the parser crashes", todo[0].Bug.Title)
		require.Equal(t, "BoardDraftItem", todo[1].Typename)
		require.Equal(t, "write the spec", *todo[1].Title)
		for _, item := range todo {
			require.Equal(t, "Todo", item.Column.Name)
		}

		// adding it again changes nothing, and gives the item that holds it
		var again addBug
		c.MustPost(addBugMutation, &again)
		require.Equal(t, crash, again.BoardAddBug.Item.Id)
		require.Nil(t, again.BoardAddBug.Operation)
		require.Equal(t, []string{crash, spec, implement}, ids(query(boardId).Items))
	})

	t.Run("move items", func(t *testing.T) {
		boardId, columns := newBoard("Todo", "Done")
		a := addDraft(boardId, "a", columns[0], "")
		b := addDraft(boardId, "b", columns[0], a)
		last := addDraft(boardId, "c", columns[0], b)

		// b then a to Done, which is empty
		mutate(fmt.Sprintf(`mutation {
			boardMoveItems(input: {prefix: %q, items: [%q, %q], column: %q}) { operations { id } }
		}`, boardId, b, a, columns[1]))
		state := query(boardId)
		require.Equal(t, []string{last}, ids(state.Columns[0].Items))
		require.Equal(t, []string{b, a}, ids(state.Columns[1].Items))

		// a to no column
		mutate(fmt.Sprintf(`mutation {
			boardMoveItems(input: {prefix: %q, items: [%q]}) { operations { id } }
		}`, boardId, a))
		state = query(boardId)
		require.Equal(t, []string{b}, ids(state.Columns[1].Items))
		require.Equal(t, []string{a}, ids(state.ItemsWithoutColumn))
		require.Nil(t, state.ItemsWithoutColumn.Nodes[0].Column)

		// a move within its column leaves the column out, so as not to undo a
		// concurrent move to another column
		mutate(fmt.Sprintf(`mutation {
			boardMoveItems(input: {prefix: %q, items: [%q], column: %q}) { operations { id } }
		}`, boardId, last, columns[0]))
		b2, err := rc.Boards().ResolvePrefix(t.Context(), boardId)
		require.NoError(t, err)
		ops := b2.Snapshot().Operations
		require.IsType(t, &board.MoveItemOperation{}, ops[len(ops)-1])
		require.Nil(t, ops[len(ops)-1].(*board.MoveItemOperation).Column)
	})

	t.Run("neighbours that moved since", func(t *testing.T) {
		boardId, columns := newBoard("Todo", "Done")
		a := addDraft(boardId, "a", columns[0], "")
		b := addDraft(boardId, "b", columns[0], a)
		moved := addDraft(boardId, "moved", columns[1], "")
		removed := addDraft(boardId, "removed", columns[1], "")
		dragged := addDraft(boardId, "dragged", "", "")
		mutate(fmt.Sprintf(`mutation {
			boardRemoveItem(input: {prefix: %q, item: %q}) { operation { id } }
		}`, boardId, removed))

		drop := func(after, before string) error {
			var data map[string]any
			return c.Post(fmt.Sprintf(`mutation {
				boardMoveItems(input: {prefix: %q, items: [%q], column: %q%s%s}) { operations { id } }
			}`, boardId, dragged, columns[0], arg("after", after), arg("before", before)), &data)
		}

		for _, tc := range []struct {
			after, before string
			expected      []string
		}{
			{a, moved, []string{a, dragged, b}},
			{removed, a, []string{dragged, a, b}},
			{a, removed, []string{a, dragged, b}},
			{b, a, []string{a, b, dragged}},
		} {
			require.NoError(t, drop(tc.after, tc.before))
			require.Equal(t, tc.expected, ids(query(boardId).Columns[0].Items))
		}

		// with neither left, the drop has no place
		require.Error(t, drop(removed, ""))
		require.Error(t, drop(removed, moved))
		require.Error(t, drop(moved, removed))
		require.Equal(t, []string{a, b, dragged}, ids(query(boardId).Columns[0].Items))
	})

	t.Run("between items with the same position", func(t *testing.T) {
		boardId, _ := newBoard()
		b, err := rc.Boards().ResolvePrefix(t.Context(), boardId)
		require.NoError(t, err)
		for _, title := range []string{"x", "y"} {
			b.Append(board.NewAddItemDraftOp(rene, time.Now().Unix(), title, "", "a0"))
		}
		require.NoError(t, b.Commit(t.Context()))
		before := b.LastCommit()

		state := query(boardId)
		first, second := state.ItemsWithoutColumn.Nodes[0].Id, state.ItemsWithoutColumn.Nodes[1].Id
		var data struct {
			BoardAddDraft struct{ Item struct{ Id string } }
		}
		c.MustPost(fmt.Sprintf(`mutation {
			boardAddDraft(input: {prefix: %q, title: "between", after: %q, before: %q}) { item { id } }
		}`, boardId, first, second), &data)
		added := data.BoardAddDraft.Item.Id
		state = query(boardId)
		require.Equal(t, []string{first, added, second}, ids(state.ItemsWithoutColumn))

		// the item moved to make room and the one added are in a single pack
		b, err = rc.Boards().ResolvePrefix(t.Context(), boardId)
		require.NoError(t, err)
		commit, err := repo.ReadCommit(t.Context(), b.LastCommit())
		require.NoError(t, err)
		require.Equal(t, []repository.Hash{before}, commit.Parents)
	})

	t.Run("convert a draft", func(t *testing.T) {
		boardId, columns := newBoard("Todo")
		draft := addDraft(boardId, "write the spec", columns[0], "")

		var converted struct {
			BoardConvertDraft struct {
				Bug struct{ Id, Title string }
			}
		}
		c.MustPost(fmt.Sprintf(`mutation {
			boardConvertDraft(input: {prefix: %q, item: %q, message: "with details"}) { bug { id title } }
		}`, boardId, draft), &converted)
		require.Equal(t, "write the spec", converted.BoardConvertDraft.Bug.Title)

		// the item keeps its id and its place, and refers to the bug
		state := query(boardId)
		require.Equal(t, []string{draft}, ids(state.Columns[0].Items))
		item := state.Columns[0].Items.Nodes[0]
		require.Equal(t, "BoardBugItem", item.Typename)
		require.Equal(t, converted.BoardConvertDraft.Bug.Id, item.BugId)
		require.Equal(t, "write the spec", item.Bug.Title)

		b, err := rc.Bugs().Resolve(t.Context(), entity.Id(converted.BoardConvertDraft.Bug.Id))
		require.NoError(t, err)
		require.Equal(t, "with details", b.Snapshot().Comments[0].Message)
	})

	t.Run("a payload shows the bugs as staged", func(t *testing.T) {
		type payload struct{ Board struct{ Items items } }
		const boardFields = `board { items { nodes { title ... on BoardBugItem { bug { title } } } } }`

		// a bug created by the mutation
		boardId, _ := newBoard()
		draft := addDraft(boardId, "write the spec", "", "")
		var converted struct{ BoardConvertDraft payload }
		c.MustPost(fmt.Sprintf(`mutation {
			boardConvertDraft(input: {prefix: %q, item: %q}) { %s }
		}`, boardId, draft, boardFields), &converted)
		nodes := converted.BoardConvertDraft.Board.Items.Nodes
		require.Len(t, nodes, 1)
		require.NotNil(t, nodes[0].Title)
		require.Equal(t, "write the spec", *nodes[0].Title)
		require.NotNil(t, nodes[0].Bug)
		require.Equal(t, "write the spec", nodes[0].Bug.Title)

		// a bug changed by an earlier mutation of the request
		b, _, err := rc.Bugs().New(t.Context(), "old title", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		boardId, _ = newBoard()
		mutate(fmt.Sprintf(`mutation {
			boardAddBug(input: {prefix: %q, bugPrefix: %q}) { item { id } }
		}`, boardId, b.Id()))
		var renamed struct {
			BugSetTitle   struct{ Bug struct{ Title string } }
			BoardSetTitle payload
		}
		c.MustPost(fmt.Sprintf(`mutation {
			bugSetTitle(input: {prefix: %q, title: "new title"}) { bug { title } }
			boardSetTitle(input: {prefix: %q, title: "Renamed"}) { %s }
		}`, b.Id(), boardId, boardFields), &renamed)
		nodes = renamed.BoardSetTitle.Board.Items.Nodes
		require.Len(t, nodes, 1)
		require.Equal(t, "new title", *nodes[0].Title)
		require.Equal(t, "new title", nodes[0].Bug.Title)
	})

	t.Run("a deferred field and the next mutations", func(t *testing.T) {
		boardId, _ := newBoard()
		b, err := rc.Boards().ResolvePrefix(t.Context(), boardId)
		require.NoError(t, err)
		for i := range 20 {
			ref := board.Reference{Namespace: bug.Namespace, Id: entity.DeriveId(fmt.Append(nil, "missing", i))}
			_, _, err := b.AddItemEntity(t.Context(), ref, "", "", "")
			require.NoError(t, err)
		}
		require.NoError(t, b.Commit(t.Context()))

		// the items are resolved, looking for their bugs, while the next mutations
		// create some
		var query strings.Builder
		query.WriteString("mutation {")
		for i := range 30 {
			fmt.Fprintf(&query, `
				board%[1]d: boardSetTitle(input: {prefix: %[2]q, title: "title %[1]d"}) {
					board { ... @defer { items { nodes { title } } } }
				}
				bug%[1]d: bugCreate(input: {title: "bug", message: ""}) { bug { id } }`, i, boardId)
		}
		query.WriteString("}")
		mutate(query.String())
	})

	t.Run("edit and remove", func(t *testing.T) {
		boardId, columns := newBoard("Todo", "Done")
		draft := addDraft(boardId, "draft", columns[1], "")

		mutate(fmt.Sprintf(`mutation {
			boardEditDraft(input: {prefix: %[1]q, item: %[2]q, title: "edited"}) { operation { id } }
			boardEditColumn(input: {prefix: %[1]q, column: %[3]q, name: "Backlog", priorityOrdered: true}) { operation { id } }
			boardMoveColumn(input: {prefix: %[1]q, column: %[4]q, before: %[3]q}) { operation { id } }
		}`, boardId, draft, columns[0], columns[1]))
		state := query(boardId)
		require.Equal(t, []string{"Done", "Backlog"}, names(state.Columns))
		require.True(t, state.Columns[1].PriorityOrdered)
		require.Equal(t, "edited", *state.Columns[0].Items.Nodes[0].Title)

		// the items of a removed column stay, without a column
		mutate(fmt.Sprintf(`mutation {
			boardRemoveColumn(input: {prefix: %q, column: %q}) { operation { id } }
		}`, boardId, columns[1]))
		state = query(boardId)
		require.Equal(t, []string{"Backlog"}, names(state.Columns))
		require.Equal(t, []string{draft}, ids(state.ItemsWithoutColumn))

		mutate(fmt.Sprintf(`mutation {
			boardRemoveItem(input: {prefix: %q, item: %q}) { operation { id } }
		}`, boardId, draft))
		require.Empty(t, ids(query(boardId).Items))
	})

	t.Run("items whose entity is not here", func(t *testing.T) {
		boardId, _ := newBoard()
		b, err := rc.Boards().ResolvePrefix(t.Context(), boardId)
		require.NoError(t, err)
		missing := entity.DeriveId([]byte("missing"))
		_, first, err := b.AddItemEntity(t.Context(), board.Reference{Namespace: bug.Namespace, Id: missing}, "", "", "")
		require.NoError(t, err)
		_, _, err = b.AddItemEntity(t.Context(), board.Reference{Namespace: "pulls", Id: missing}, "", first.Id(), "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))

		nodes := query(boardId).ItemsWithoutColumn.Nodes
		require.Len(t, nodes, 2)
		require.Equal(t, "BoardBugItem", nodes[0].Typename)
		require.Nil(t, nodes[0].Title)
		require.Equal(t, missing.String(), nodes[0].BugId)
		require.Nil(t, nodes[0].Bug)
		require.Equal(t, "BoardUnknownItem", nodes[1].Typename)
		require.Nil(t, nodes[1].Title)
		require.Equal(t, "pulls", nodes[1].Namespace)
		require.Equal(t, missing.String(), nodes[1].EntityId)
	})

	t.Run("operations", func(t *testing.T) {
		b, _, err := rc.Bugs().New(t.Context(), "bug", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))

		// every type of operation: those of the mutations first
		boardId, columns := newBoard("Todo", "Done")
		draft := addDraft(boardId, "draft", columns[0], "")
		var mutated map[string]object
		c.MustPost(fmt.Sprintf(`mutation {
			boardSetTitle(input: {prefix: %[1]q, title: "new title"}) { __typename }
			boardSetDescription(input: {prefix: %[1]q, description: "description"}) { __typename }
			boardEditColumn(input: {prefix: %[1]q, column: %[2]q, name: "Backlog", priorityOrdered: true}) { __typename }
			boardMoveColumn(input: {prefix: %[1]q, column: %[3]q, before: %[2]q}) { __typename }
			boardEditDraft(input: {prefix: %[1]q, item: %[4]q, title: "edited"}) { __typename }
			boardMoveItems(input: {prefix: %[1]q, items: [%[4]q], column: %[3]q}) { __typename }
			boardConvertDraft(input: {prefix: %[1]q, item: %[4]q}) { bug { id } }
			boardAddBug(input: {prefix: %[1]q, bugPrefix: %[5]q}) { __typename }
			boardRemoveItem(input: {prefix: %[1]q, item: %[4]q}) { __typename }
			boardRemoveColumn(input: {prefix: %[1]q, column: %[2]q}) { __typename }
		}`, boardId, columns[0], columns[1], draft, b.Id()), &mutated)

		// then the ones that dag defines for any entity
		cached, err := rc.Boards().ResolvePrefix(t.Context(), boardId)
		require.NoError(t, err)
		_, err = cached.SetMetadata(t.Context(), cached.Id(), map[string]string{"key": "value"})
		require.NoError(t, err)
		cached.Append(&board.UnknownOperation{
			OpBase:  dag.NewOpBase(99, rene, time.Now().Unix()),
			RawJSON: []byte(`{"type":99,"timestamp":1,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAA="}`),
		})
		require.NoError(t, cached.Commit(t.Context()))

		var data struct {
			Repository struct {
				Board struct {
					Operations struct{ Nodes []object }
				}
			}
		}
		c.MustPost(fmt.Sprintf(`query { repository { board(prefix: %q) { operations { nodes {
			__typename id author { name }
			... on BoardCreateOperation { title description }
			... on BoardSetTitleOperation { title }
			... on BoardSetDescriptionOperation { description }
			... on BoardAddColumnOperation { name priorityOrdered }
			... on BoardEditColumnOperation { column newName: name newPriorityOrdered: priorityOrdered }
			... on BoardRemoveColumnOperation { column }
			... on BoardAddItemDraftOperation { title }
			... on BoardAddItemEntityOperation { namespace entityId }
			... on BoardMoveItemOperation { item }
			... on BoardRemoveItemOperation { item }
			... on BoardEditDraftOperation { item title }
			... on BoardConvertDraftOperation { item namespace entityId }
			... on BoardSetMetadataOperation { target }
		} } } } }`, boardId), &data)

		converted := mutated["boardConvertDraft"]["bug"].(object)
		// columns and items are designated by the operation that added them
		ops := cached.Snapshot().Operations
		todoId, doneId, draftId := ops[1].Id().String(), ops[2].Id().String(), ops[3].Id().String()
		requireNodes(t, c, "Operation", "Board", []object{
			{"__typename": "BoardCreateOperation", "title": "Roadmap", "description": ""},
			{"__typename": "BoardAddColumnOperation", "name": "Todo", "priorityOrdered": false},
			{"__typename": "BoardAddColumnOperation", "name": "Done", "priorityOrdered": false},
			{"__typename": "BoardAddItemDraftOperation", "title": "draft"},
			{"__typename": "BoardSetTitleOperation", "title": "new title"},
			{"__typename": "BoardSetDescriptionOperation", "description": "description"},
			{"__typename": "BoardEditColumnOperation", "column": todoId, "newName": "Backlog", "newPriorityOrdered": true},
			{"__typename": "BoardEditColumnOperation", "column": doneId, "newName": nil, "newPriorityOrdered": nil},
			{"__typename": "BoardEditDraftOperation", "item": draftId, "title": "edited"},
			{"__typename": "BoardMoveItemOperation", "item": draftId},
			{"__typename": "BoardConvertDraftOperation", "item": draftId, "namespace": "bugs", "entityId": converted["id"]},
			{"__typename": "BoardAddItemEntityOperation", "namespace": "bugs", "entityId": b.Id().String()},
			{"__typename": "BoardRemoveItemOperation", "item": draftId},
			{"__typename": "BoardRemoveColumnOperation", "column": todoId},
			{"__typename": "BoardSetMetadataOperation", "target": boardId},
			{"__typename": "BoardUnknownOperation"},
		}, data.Repository.Board.Operations.Nodes)
	})

	// the board of a payload and the one of a query are resolved by two implementations
	// of models.BoardWrapper
	t.Run("a payload shows the same board as a query", func(t *testing.T) {
		b, _, err := rc.Bugs().New(t.Context(), "bug", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		blaise, err := rc.Identities().New(t.Context(), "Blaise Pascal", "blaise@pascal.fr")
		require.NoError(t, err)

		// created an hour ago, with two actors and every type of item, in a column or not
		hourAgo := time.Now().Add(-time.Hour).Unix()
		cached, _, err := rc.Boards().NewRaw(t.Context(), blaise, hourAgo, "title", "description", nil)
		require.NoError(t, err)
		_, column, err := cached.AddColumnRaw(rene, hourAgo, "Todo", true, "", "", nil)
		require.NoError(t, err)
		_, _, err = cached.AddItemDraftRaw(rene, hourAgo, "draft", column.Id(), "", "", nil)
		require.NoError(t, err)
		_, _, err = cached.AddItemEntityRaw(blaise, hourAgo, board.Reference{Namespace: bug.Namespace, Id: b.Id()}, column.Id(), "", "", nil)
		require.NoError(t, err)
		_, _, err = cached.AddItemEntityRaw(rene, hourAgo, board.Reference{Namespace: "pulls", Id: b.Id()}, "", "", "", nil)
		require.NoError(t, err)
		require.NoError(t, cached.Commit(t.Context()))

		const itemFields = `totalCount nodes {
			__typename id title column { id } author { id name } addedAt
			... on BoardBugItem { bugId bug { id title status } }
			... on BoardUnknownItem { namespace entityId }
		}`
		const fields = `
			id humanId title description createdAt lastEdit
			actors { totalCount nodes { id name } }
			columns { id name priorityOrdered items { ` + itemFields + ` } }
			items { ` + itemFields + ` }
			itemsWithoutColumn { ` + itemFields + ` }
			operations { totalCount nodes { __typename id date } }`

		var mutated struct {
			BoardSetTitle struct{ Board object }
		}
		c.MustPost(fmt.Sprintf(`mutation {
			boardSetTitle(input: {prefix: %q, title: "last title"}) { board { %s } }
		}`, cached.Id(), fields), &mutated)
		var queried struct {
			Repository struct{ Board object }
		}
		c.MustPost(fmt.Sprintf(`query { repository { board(prefix: %q) { %s } } }`, cached.Id(), fields), &queried)

		require.Equal(t, "last title", queried.Repository.Board["title"])
		require.Equal(t, queried.Repository.Board, mutated.BoardSetTitle.Board)
	})

	t.Run("the boards holding a bug", func(t *testing.T) {
		b, _, err := rc.Bugs().New(t.Context(), "title", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		first, _ := newBoard()
		second, _ := newBoard()
		newBoard() // a board without the bug
		// addBug is the mutation adding the bug to a board
		addBug := func(boardId string) string {
			return fmt.Sprintf(`boardAddBug(input: {prefix: %q, bugPrefix: %q}) { item { id } }`, boardId, b.Id())
		}

		type boards struct {
			TotalCount int
			Nodes      []struct{ Id string }
		}
		boardIds := func(boards boards) []string {
			result := []string{}
			for _, node := range boards.Nodes {
				result = append(result, node.Id)
			}
			return result
		}

		mutate(fmt.Sprintf(`mutation { %s }`, addBug(first)))
		// in the payload of a mutation, as the request left it
		var mutated struct {
			BoardAddBug any
			BugSetTitle struct{ Bug struct{ Boards boards } }
		}
		c.MustPost(fmt.Sprintf(`mutation {
			%s
			bugSetTitle(input: {prefix: %q, title: "new title"}) { bug { boards { totalCount nodes { id } } } }
		}`, addBug(second), b.Id()), &mutated)
		require.Equal(t, []string{second, first}, boardIds(mutated.BugSetTitle.Bug.Boards))

		// the most recently created first
		var queried struct {
			Repository struct{ Bug struct{ Boards boards } }
		}
		c.MustPost(fmt.Sprintf(`query { repository { bug(prefix: %q) {
			boards { totalCount nodes { id } }
		} } }`, b.Id()), &queried)
		require.Equal(t, 2, queried.Repository.Bug.Boards.TotalCount)
		require.Equal(t, []string{second, first}, boardIds(queried.Repository.Bug.Boards))
	})

	t.Run("all boards", func(t *testing.T) {
		boardId, _ := newBoard()

		var data struct {
			Repository struct {
				AllBoards struct {
					TotalCount int
					Nodes      []struct {
						Id    string
						Title string
					}
				}
			}
		}
		c.MustPost(`query { repository { allBoards {
			totalCount nodes { id title }
		} } }`, &data)
		boards := data.Repository.AllBoards
		require.Equal(t, len(rc.Boards().AllIds()), boards.TotalCount)
		// the most recently created first
		require.Equal(t, boardId, boards.Nodes[0].Id)
		require.Equal(t, "Roadmap", boards.Nodes[0].Title)
	})
}
