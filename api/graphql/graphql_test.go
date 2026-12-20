package graphql

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/api/auth"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/repository/repotest"
)

func TestRepositoryReferences(t *testing.T) {
	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	add := func(name string) *cache.RepoCache {
		rc, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
		require.NoError(t, err)
		mrc.Add(name, rc)
		return rc
	}

	type repo struct{ Name string }
	project := add("project")
	var single struct{ Implicit, NullRef, Local *repo }
	client.New(NewHandler(mrc, nil, false)).MustPost(`{
		implicit: repository { name }
		nullRef: repository(ref: null) { name }
		local: repository(ref: "_") { name }
	}`, &single)
	require.Equal(t, &repo{"project"}, single.Implicit)
	require.Equal(t, single.Implicit, single.NullRef)
	require.Nil(t, single.Local)

	add("_")
	user, err := project.Identities().New(t.Context(), "Test User", "user@example.com")
	require.NoError(t, err)
	c := client.New(auth.Middleware(user.Id())(NewHandler(mrc, nil, false)))
	type identity struct{ ID string }
	var multi struct {
		Repositories    struct{ Nodes []repo }
		Implicit, Empty *repo
		Local, Project  *struct {
			Name         string
			UserIdentity *identity
		}
	}
	c.MustPost(`{
		repositories { nodes { name } }
		implicit: repository { name }
		empty: repository(ref: "") { name }
		local: repository(ref: "_") { name userIdentity { id } }
		project: repository(ref: "project") { name userIdentity { id } }
	}`, &multi)
	require.Equal(t, []repo{{"_"}, {"project"}}, multi.Repositories.Nodes)
	require.Nil(t, multi.Implicit)
	require.Nil(t, multi.Empty)
	require.NotNil(t, multi.Local)
	require.Equal(t, "_", multi.Local.Name)
	require.Nil(t, multi.Local.UserIdentity)
	require.NotNil(t, multi.Project)
	require.Equal(t, "project", multi.Project.Name)
	require.Equal(t, &identity{user.Id().String()}, multi.Project.UserIdentity)
}

func TestSubscriptions(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)

	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	rc, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	mrc.Add("_", rc)

	rene, err := rc.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rc.SetUserIdentity(t.Context(), rene))

	h := NewHandler(mrc, nil, false)
	c := client.New(h)

	// A subscription starts asynchronously, so a change made right after
	// subscribing may come before it: keepDoing repeats the change until the
	// subscription gets one.  The changes run in a goroutine, so they report
	// errors with assert: require can't stop the test from there.
	keepDoing := func(t *testing.T, change func()) (stop func()) {
		done := make(chan struct{})
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			for {
				change()
				select {
				case <-done:
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
		}()
		return func() {
			close(done)
			<-stopped
		}
	}

	b, _, err := rc.Bugs().New(t.Context(), "subscribed", "body")
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context()))
	other, _, err := rc.Bugs().New(t.Context(), "not subscribed", "body")
	require.NoError(t, err)
	require.NoError(t, other.Commit(t.Context()))

	type entityChange struct {
		Event string
		Id    string
	}

	t.Run("given entities", func(t *testing.T) {
		sub := c.Websocket(fmt.Sprintf(`subscription { entitiesChanged(type: BUG, ids: ["%s"]) { event id } }`, b.Id()))
		t.Cleanup(func() { _ = sub.Close() })

		stop := keepDoing(t, func() {
			_, err := other.SetTitle(t.Context(), "other title")
			assert.NoError(t, err)
			assert.NoError(t, other.Commit(t.Context()))
			_, err = b.SetTitle(t.Context(), "new title")
			assert.NoError(t, err)
			assert.NoError(t, b.Commit(t.Context()))
		})
		var resp struct{ EntitiesChanged []entityChange }
		err := sub.Next(&resp)
		stop()
		require.NoError(t, err)
		require.Equal(t, []entityChange{{Event: "UPDATED", Id: b.Id().String()}}, resp.EntitiesChanged)
	})

	t.Run("all entities of a type", func(t *testing.T) {
		sub := c.Websocket(`subscription { entitiesChanged(repoRef: "_", type: BUG) { event id } }`)
		t.Cleanup(func() { _ = sub.Close() })

		created := make(map[string]bool)
		var mu sync.Mutex
		stop := keepDoing(t, func() {
			// committed with its creation, the comment brings no update of its own
			b, _, err := rc.Bugs().New(t.Context(), "new bug", "body")
			assert.NoError(t, err)
			_, _, err = b.AddComment(t.Context(), "comment")
			assert.NoError(t, err)
			assert.NoError(t, b.Commit(t.Context()))
			mu.Lock()
			created[b.Id().String()] = true
			mu.Unlock()
		})
		var resp struct{ EntitiesChanged []entityChange }
		err := sub.Next(&resp)
		stop()
		require.NoError(t, err)
		require.NotEmpty(t, resp.EntitiesChanged)
		for _, change := range resp.EntitiesChanged {
			require.Equal(t, "CREATED", change.Event)
			require.True(t, created[change.Id])
		}
	})

	t.Run("a client leaving doesn't hold the changes", func(t *testing.T) {
		sub := c.Websocket(fmt.Sprintf(`subscription { entitiesChanged(type: BUG, ids: ["%s"]) { id } }`, b.Id()))

		stop := keepDoing(t, func() {
			_, err := b.SetTitle(t.Context(), "title")
			assert.NoError(t, err)
			assert.NoError(t, b.Commit(t.Context()))
		})
		var resp struct{ EntitiesChanged []entityChange }
		err := sub.Next(&resp)
		stop()
		require.NoError(t, err)
		require.NoError(t, sub.Close())

		done := make(chan struct{})
		go func() {
			defer close(done)
			for i := 0; i < 20; i++ {
				_, err := b.SetTitle(t.Context(), fmt.Sprintf("title %d", i))
				assert.NoError(t, err)
				assert.NoError(t, b.Commit(t.Context()))
			}
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("changes blocked by a subscription whose client left")
		}
	})
}

func TestMutations(t *testing.T) {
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

	// requireOnePack checks that the bug has a single new operation pack on top
	// of the commit before, and returns its fresh state
	requireOnePack := func(t *testing.T, rc *cache.RepoCache, repo repository.Repo, id entity.Id, before repository.Hash) *bug.Snapshot {
		t.Helper()
		b, err := rc.Bugs().Resolve(t.Context(), id)
		require.NoError(t, err)
		commit, err := repo.ReadCommit(t.Context(), b.LastCommit())
		require.NoError(t, err)
		require.Equal(t, []repository.Hash{before}, commit.Parents)
		return b.Snapshot()
	}

	t.Run("mutations on the same bug are committed together", func(t *testing.T) {
		b, _, err := rc.Bugs().New(t.Context(), "title", "body")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		before := b.LastCommit()

		var data struct {
			BugSetTitle    struct{ Operation struct{ Id string } }
			BugAddComment  struct{ Operation struct{ Id string } }
			BugStatusClose struct {
				Bug struct {
					Title    string
					Status   string
					Comments struct{ TotalCount int }
				}
			}
		}
		c.MustPost(fmt.Sprintf(`mutation {
			bugSetTitle(input: {prefix: "%[1]s", title: "new title"}) { operation { id } }
			bugAddComment(input: {prefix: "%[1]s", message: "comment"}) { operation { id } }
			bugStatusClose(input: {prefix: "%[1]s"}) { bug { title status comments { totalCount } } }
		}`, b.Id()), &data)

		// a later mutation sees what the earlier ones staged
		require.Equal(t, "new title", data.BugStatusClose.Bug.Title)
		require.Equal(t, "CLOSED", data.BugStatusClose.Bug.Status)
		require.Equal(t, 2, data.BugStatusClose.Bug.Comments.TotalCount)

		snap := requireOnePack(t, rc, repo, b.Id(), before)
		require.Equal(t, "new title", snap.Title)
		require.Len(t, snap.Comments, 2)
	})

	t.Run("a single mutation is committed", func(t *testing.T) {
		b, _, err := rc.Bugs().New(t.Context(), "title", "body")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		before := b.LastCommit()

		mutate(fmt.Sprintf(`mutation {
			bugSetTitle(input: {prefix: "%s", title: "new title"}) { operation { id } }
		}`, b.Id()))

		snap := requireOnePack(t, rc, repo, b.Id(), before)
		require.Equal(t, "new title", snap.Title)
	})

	t.Run("a bug found through a comment shares the view", func(t *testing.T) {
		b, _, err := rc.Bugs().New(t.Context(), "title", "body")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		before := b.LastCommit()
		comment := b.Snapshot().Comments[0].CombinedId()

		mutate(fmt.Sprintf(`mutation {
			bugSetTitle(input: {prefix: "%s", title: "new title"}) { operation { id } }
			bugEditComment(input: {targetPrefix: "%s", message: "edited"}) { operation { id } }
		}`, b.Id(), comment))

		snap := requireOnePack(t, rc, repo, b.Id(), before)
		require.Equal(t, "new title", snap.Title)
		require.Equal(t, "edited", snap.Comments[0].Message)
	})

	t.Run("mutations on several bugs are all committed", func(t *testing.T) {
		b1, _, err := rc.Bugs().New(t.Context(), "title 1", "body")
		require.NoError(t, err)
		require.NoError(t, b1.Commit(t.Context()))
		before1 := b1.LastCommit()
		b2, _, err := rc.Bugs().New(t.Context(), "title 2", "body")
		require.NoError(t, err)
		require.NoError(t, b2.Commit(t.Context()))
		before2 := b2.LastCommit()

		mutate(fmt.Sprintf(`mutation {
			a: bugSetTitle(input: {prefix: "%s", title: "new title 1"}) { operation { id } }
			b: bugSetTitle(input: {prefix: "%s", title: "new title 2"}) { operation { id } }
		}`, b1.Id(), b2.Id()))

		require.Equal(t, "new title 1", requireOnePack(t, rc, repo, b1.Id(), before1).Title)
		require.Equal(t, "new title 2", requireOnePack(t, rc, repo, b2.Id(), before2).Title)
	})

	t.Run("the same bug in two repositories is committed in each", func(t *testing.T) {
		repoA, repoB, _ := repotest.SetupGoGitReposAndRemote(t)

		mrc := cache.NewMultiRepoCache()
		t.Cleanup(func() { require.NoError(t, mrc.Close()) })
		rcA, err := cache.NewRepoCacheNoEvents(repoA, nil)
		require.NoError(t, err)
		mrc.Add("_", rcA)
		rcB, err := cache.NewRepoCacheNoEvents(repoB, nil)
		require.NoError(t, err)
		mrc.Add("b", rcB)

		rene, err := rcA.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
		require.NoError(t, err)
		require.NoError(t, rcA.SetUserIdentity(t.Context(), rene))
		b, _, err := rcA.Bugs().New(t.Context(), "title", "body")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		before := b.LastCommit()

		_, err = rcA.Push(t.Context(), "origin")
		require.NoError(t, err)
		require.NoError(t, rcB.Pull(t.Context(), "origin"))

		c := client.New(auth.Middleware(rene.Id())(NewHandler(mrc, nil, false)))
		var data map[string]any
		c.MustPost(fmt.Sprintf(`mutation {
			a: bugSetTitle(input: {repoRef: "_", prefix: "%[1]s", title: "title a"}) { operation { id } }
			b: bugSetTitle(input: {repoRef: "b", prefix: "%[1]s", title: "title b"}) { operation { id } }
		}`, b.Id()), &data)

		require.Equal(t, "title a", requireOnePack(t, rcA, repoA, b.Id(), before).Title)
		require.Equal(t, "title b", requireOnePack(t, rcB, repoB, b.Id(), before).Title)
	})

	t.Run("a failing mutation commits nothing", func(t *testing.T) {
		b, _, err := rc.Bugs().New(t.Context(), "title", "body")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		before := b.LastCommit()

		resp, err := c.RawPost(fmt.Sprintf(`mutation {
			bugSetTitle(input: {prefix: "%s", title: "new title"}) { operation { id } }
			bugEditComment(input: {targetPrefix: "%s", message: "edit"}) { operation { id } }
		}`, b.Id(), "0000000"))
		require.NoError(t, err)
		require.NotEmpty(t, resp.Errors)
		require.Nil(t, resp.Data)

		b, err = rc.Bugs().Resolve(t.Context(), b.Id())
		require.NoError(t, err)
		require.Equal(t, before, b.LastCommit())
		require.Equal(t, "title", b.Snapshot().Title)
	})

	t.Run("a creation is committed", func(t *testing.T) {
		var data struct {
			BugCreate struct{ Bug struct{ Id string } }
		}
		c.MustPost(`mutation {
			bugCreate(input: {title: "created", message: "body"}) { bug { id } }
		}`, &data)

		b, err := rc.Bugs().Resolve(t.Context(), entity.Id(data.BugCreate.Bug.Id))
		require.NoError(t, err)
		require.Equal(t, "created", b.Snapshot().Title)
		commit, err := repo.ReadCommit(t.Context(), b.LastCommit())
		require.NoError(t, err)
		require.Empty(t, commit.Parents)
	})

	t.Run("a failing mutation discards a creation", func(t *testing.T) {
		before := rc.Bugs().AllIds()

		resp, err := c.RawPost(fmt.Sprintf(`mutation {
			bugCreate(input: {title: "discarded", message: "body"}) { bug { id } }
			bugEditComment(input: {targetPrefix: "%s", message: "edit"}) { operation { id } }
		}`, "0000000"))
		require.NoError(t, err)
		require.NotEmpty(t, resp.Errors)
		require.Nil(t, resp.Data)

		require.ElementsMatch(t, before, rc.Bugs().AllIds())
		refs, err := repo.ListRefs(t.Context(), bug.Namespace)
		require.NoError(t, err)
		require.Len(t, refs, len(before))
	})

	// mutations lists the mutations of the schema
	mutations := func() []string {
		var data struct {
			Schema struct {
				MutationType struct{ Fields []struct{ Name string } }
			} `json:"__schema"`
		}
		c.MustPost(`query { __schema { mutationType { fields { name } } } }`, &data)
		var names []string
		for _, field := range data.Schema.MutationType.Fields {
			names = append(names, field.Name)
		}
		return names
	}

	t.Run("refused without a user", func(t *testing.T) {
		// the bug depends on dependency, and not on other, and has no assignee
		dependency, _, err := rc.Bugs().New(t.Context(), "dependency", "body")
		require.NoError(t, err)
		require.NoError(t, dependency.Commit(t.Context()))
		other, _, err := rc.Bugs().New(t.Context(), "other", "body")
		require.NoError(t, err)
		require.NoError(t, other.Commit(t.Context()))
		b, _, err := rc.Bugs().New(t.Context(), "title", "body")
		require.NoError(t, err)
		_, _, err = b.ChangeDependencies(t.Context(), []entity.Id{dependency.Id()}, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		before := b.LastCommit()
		bugs := rc.Bugs().AllIds()

		board, _, err := rc.Boards().New(t.Context(), "title", "")
		require.NoError(t, err)
		column, _, err := board.AddColumn(t.Context(), "column", false, "", "")
		require.NoError(t, err)
		draft, _, err := board.AddItemDraft(t.Context(), "draft", "", "", "")
		require.NoError(t, err)
		require.NoError(t, board.Commit(t.Context()))
		boardBefore := board.LastCommit()
		boards := rc.Boards().AllIds()

		// a valid input for each mutation, that only the lack of a user can refuse
		inputs := map[string]string{
			"bugCreate":              `title: "title", message: "message"`,
			"bugAddComment":          fmt.Sprintf(`prefix: %q, message: "message"`, b.Id()),
			"bugAddCommentAndClose":  fmt.Sprintf(`prefix: %q, message: "message"`, b.Id()),
			"bugAddCommentAndReopen": fmt.Sprintf(`prefix: %q, message: "message"`, b.Id()),
			"bugEditComment":         fmt.Sprintf(`targetPrefix: %q, message: "message"`, b.Snapshot().Comments[0].CombinedId()),
			"bugChangeLabels":        fmt.Sprintf(`prefix: %q, added: ["label"]`, b.Id()),
			"bugStatusOpen":          fmt.Sprintf(`prefix: %q`, b.Id()),
			"bugStatusClose":         fmt.Sprintf(`prefix: %q`, b.Id()),
			"bugSetTitle":            fmt.Sprintf(`prefix: %q, title: "new title"`, b.Id()),
			"bugChangeAssignees":     fmt.Sprintf(`prefix: %q, added: [%q]`, b.Id(), rene.Id()),
			"bugChangeDependencies":  fmt.Sprintf(`prefix: %q, added: [%q], removed: [%q]`, b.Id(), other.Id(), dependency.Id()),

			"boardCreate":         `title: "title"`,
			"boardSetTitle":       fmt.Sprintf(`prefix: %q, title: "new title"`, board.Id()),
			"boardSetDescription": fmt.Sprintf(`prefix: %q, description: "description"`, board.Id()),
			"boardAddColumn":      fmt.Sprintf(`prefix: %q, name: "new column"`, board.Id()),
			"boardEditColumn":     fmt.Sprintf(`prefix: %q, column: %q, name: "renamed"`, board.Id(), column),
			"boardMoveColumn":     fmt.Sprintf(`prefix: %q, column: %q`, board.Id(), column),
			"boardRemoveColumn":   fmt.Sprintf(`prefix: %q, column: %q`, board.Id(), column),
			"boardAddDraft":       fmt.Sprintf(`prefix: %q, title: "new draft"`, board.Id()),
			"boardAddBug":         fmt.Sprintf(`prefix: %q, bugPrefix: %q`, board.Id(), b.Id()),
			"boardMoveItems":      fmt.Sprintf(`prefix: %q, items: [%q], column: %q`, board.Id(), draft, column),
			"boardRemoveItem":     fmt.Sprintf(`prefix: %q, item: %q`, board.Id(), draft),
			"boardEditDraft":      fmt.Sprintf(`prefix: %q, item: %q, title: "edited"`, board.Id(), draft),
			"boardConvertDraft":   fmt.Sprintf(`prefix: %q, item: %q`, board.Id(), draft),
		}
		// a new mutation has to be added above
		require.ElementsMatch(t, mutations(), slices.Collect(maps.Keys(inputs)))

		withoutUser := client.New(NewHandler(mrc, nil, false))
		for name, input := range inputs {
			var data map[string]any
			err := withoutUser.Post(fmt.Sprintf(`mutation { %s(input: {%s}) { __typename } }`, name, input), &data)
			require.ErrorContains(t, err, auth.ErrNotAuthenticated.Error(), name)
		}

		b, err = rc.Bugs().Resolve(t.Context(), b.Id())
		require.NoError(t, err)
		require.Equal(t, before, b.LastCommit())
		require.ElementsMatch(t, bugs, rc.Bugs().AllIds())

		board, err = rc.Boards().Resolve(t.Context(), board.Id())
		require.NoError(t, err)
		require.Equal(t, boardBefore, board.LastCommit())
		require.ElementsMatch(t, boards, rc.Boards().AllIds())
	})

	t.Run("refused without an input", func(t *testing.T) {
		for _, name := range mutations() {
			var data map[string]any
			err := c.Post(fmt.Sprintf(`mutation { %s { __typename } }`, name), &data)
			require.ErrorContains(t, err, "GRAPHQL_VALIDATION_FAILED", name)
		}
	})
}

func TestRequestErrors(t *testing.T) {
	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	h := NewHandler(mrc, nil, false)

	tests := []struct {
		name     string
		body     string
		status   int
		response string
	}{
		{
			name:     "malformed body",
			body:     `not json`,
			status:   http.StatusBadRequest,
			response: `{"errors":[{"message":"json request body could not be decoded: invalid character 'o' in literal null (expecting 'u') body:not json"}],"data":null}`,
		},
		{
			name:     "parse error",
			body:     `{"query": "mutation {"}`,
			status:   http.StatusUnprocessableEntity,
			response: `{"errors":[{"message":"Expected Name, found <EOF>","locations":[{"line":1,"column":11}],"extensions":{"code":"GRAPHQL_PARSE_FAILED"}}],"data":null}`,
		},
		{
			name:     "unknown operation",
			body:     `{"query": "mutation a { __typename }", "operationName": "b"}`,
			status:   http.StatusUnprocessableEntity,
			response: `{"errors":[{"message":"operation b not found","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}],"data":null}`,
		},
		{
			name:     "validation error",
			body:     `{"query": "mutation { nope }"}`,
			status:   http.StatusUnprocessableEntity,
			response: `{"errors":[{"message":"Cannot query field \"nope\" on type \"Mutation\".","locations":[{"line":1,"column":12}],"extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}],"data":null}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			require.Equal(t, tt.status, rec.Code)
			require.JSONEq(t, tt.response, rec.Body.String())
		})
	}
}

// object is a GraphQL object, as decoded from a response.
type object = map[string]any

// requireNodes checks nodes against the expected ones, which leave out the ids and the
// author, always René Descartes. They must be of all the types of the schema
// implementing the interface with this prefix, so that a new type has to be added to
// the test.
func requireNodes(t *testing.T, c *client.Client, iface string, prefix string, expected []object, nodes []object) {
	t.Helper()

	for _, node := range nodes {
		require.NotEmpty(t, node["id"])
		require.Equal(t, object{"name": "René Descartes"}, node["author"])
		delete(node, "id")
		delete(node, "author")
	}
	require.Equal(t, expected, nodes)

	var data struct {
		Type struct {
			PossibleTypes []struct{ Name string }
		} `json:"__type"`
	}
	c.MustPost(fmt.Sprintf(`query { __type(name: %q) { possibleTypes { name } } }`, iface), &data)
	for _, possible := range data.Type.PossibleTypes {
		if strings.HasPrefix(possible.Name, prefix) {
			require.True(t, slices.ContainsFunc(nodes, func(node object) bool {
				return node["__typename"] == possible.Name
			}), "no %s", possible.Name)
		}
	}
}
