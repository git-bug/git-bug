package graphql

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/api/auth"
	"github.com/git-bug/git-bug/api/graphql/models"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/misc/random_bugs"
	"github.com/git-bug/git-bug/repository/repotest"
)

func TestBugs(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)

	random_bugs.FillRepoWithSeed(t.Context(), repo, 10, 42)

	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	rc, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	mrc.Add("_", rc)

	handler := NewHandler(mrc, nil, false)

	c := client.New(handler)

	query := `
     query {
        repository {
          allBugs(first: 2) {
            pageInfo {
              endCursor
              hasNextPage
              startCursor
              hasPreviousPage
            }
            nodes{
              author {
                name
                email
                avatarUrl
              }

              createdAt
              humanId
              id
              lastEdit
              status
              title

              actors(first: 10) {
                pageInfo {
                  endCursor
                  hasNextPage
                  startCursor
                  hasPreviousPage
                }
                nodes {
                  id
                  humanId
                  name
                  displayName
                }
              }

              participants(first: 10) {
                pageInfo {
                  endCursor
                  hasNextPage
                  startCursor
                  hasPreviousPage
                }
                nodes {
                  id
                  humanId
                  name
                  displayName
                }
              }

              comments(first: 2) {
                pageInfo {
                  endCursor
                  hasNextPage
                  startCursor
                  hasPreviousPage
                }
                nodes {
                  files
                  message
                }
              }

              operations(first: 20) {
                pageInfo {
                  endCursor
                  hasNextPage
                  startCursor
                  hasPreviousPage
                }
                nodes {
                  author {
                    name
                    email
                    avatarUrl
                  }
                  date
                  ... on BugCreateOperation {
                    title
                    message
                    files
                  }
                  ... on BugSetTitleOperation {
                    title
                    was
                  }
                  ... on BugAddCommentOperation {
                    files
                    message
                  }
                  ... on BugSetStatusOperation {
                    status
                  }
                  ... on BugLabelChangeOperation {
                    added {
                      name
                      color {
                        R
                        G
                        B
                      }
                    }
                    removed {
                      name
                      color {
                        R
                        G
                        B
                      }
                    }
                  }
                }
              }
            }
          }
        }
      }`

	type Identity struct {
		Id          string `json:"id"`
		HumanId     string `json:"humanId"`
		Name        string `json:"name"`
		Email       string `json:"email"`
		AvatarUrl   string `json:"avatarUrl"`
		DisplayName string `json:"displayName"`
	}

	type Label struct {
		Name  string
		Color struct {
			R, G, B int
		}
	}

	var resp struct {
		Repository struct {
			AllBugs struct {
				PageInfo models.PageInfo
				Nodes    []struct {
					Author    Identity
					CreatedAt string `json:"createdAt"`
					HumanId   string `json:"humanId"`
					Id        string
					LastEdit  string `json:"lastEdit"`
					Status    string
					Title     string

					Actors struct {
						PageInfo models.PageInfo
						Nodes    []Identity
					}

					Participants struct {
						PageInfo models.PageInfo
						Nodes    []Identity
					}

					Comments struct {
						PageInfo models.PageInfo
						Nodes    []struct {
							Files   []string
							Message string
						}
					}

					Operations struct {
						PageInfo models.PageInfo
						Nodes    []struct {
							Author  Identity
							Date    string
							Title   string
							Files   []string
							Message string
							Was     string
							Status  string
							Added   []Label
							Removed []Label
						}
					}
				}
			}
		}
	}

	err = c.Post(query, &resp)
	assert.NoError(t, err)
}

func TestBugHistory(t *testing.T) {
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

	// a bug created an hour ago, then with every type of operation: those of the
	// mutations first
	hourAgo := time.Now().Add(-time.Hour).Unix()
	b, _, err := rc.Bugs().NewRaw(t.Context(), rene, hourAgo, "title", "message", nil, nil)
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context()))
	bugId := b.Id().String()
	var data map[string]any
	c.MustPost(fmt.Sprintf(`mutation {
		bugSetTitle(input: {prefix: %[1]q, title: "new title"}) { __typename }
		bugAddComment(input: {prefix: %[1]q, message: "comment"}) { __typename }
		bugEditComment(input: {targetPrefix: %[2]q, message: "edited"}) { __typename }
		bugChangeLabels(input: {prefix: %[1]q, added: ["label"]}) { __typename }
		bugAddCommentAndClose(input: {prefix: %[1]q, message: "closing"}) { __typename }
		bugAddCommentAndReopen(input: {prefix: %[1]q, message: "reopening"}) { __typename }
		bugStatusClose(input: {prefix: %[1]q}) { __typename }
		bugStatusOpen(input: {prefix: %[1]q}) { __typename }
	}`, bugId, b.Snapshot().Comments[0].CombinedId()), &data)

	// then the dependencies, on a bug absent from the repository
	b, err = rc.Bugs().ResolvePrefix(t.Context(), bugId)
	require.NoError(t, err)
	absentId := entity.DeriveId([]byte("absent"))
	_, _, err = bug.ChangeDependencies(b, rene, time.Now().Unix(), []entity.Id{absentId}, nil, nil)
	require.NoError(t, err)
	_, _, err = bug.ChangeDependencies(b, rene, time.Now().Unix(), nil, []entity.Id{absentId}, nil)
	require.NoError(t, err)

	// then the assignees, one of them absent from the repository
	_, _, err = bug.ChangeAssignees(b, rene, time.Now().Unix(), []entity.Id{rene.Id(), absentId}, nil, nil)
	require.NoError(t, err)
	_, _, err = bug.ChangeAssignees(b, rene, time.Now().Unix(), nil, []entity.Id{absentId}, nil)
	require.NoError(t, err)

	// and the ones that dag defines for any entity
	_, err = b.SetMetadata(t.Context(), b.Id(), map[string]string{"key": "value"})
	require.NoError(t, err)
	b.Append(&bug.UnknownOperation{
		OpBase:  dag.NewOpBase(99, rene, time.Now().Unix()),
		RawJSON: []byte(`{"type":99,"timestamp":1,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAA="}`),
	})
	require.NoError(t, b.Commit(t.Context()))

	t.Run("operations", func(t *testing.T) {
		var data struct {
			Repository struct {
				Bug struct {
					Operations struct{ Nodes []object }
				}
			}
		}
		c.MustPost(fmt.Sprintf(`query { repository { bug(prefix: %q) { operations { nodes {
			__typename id author { name }
			... on BugCreateOperation { title message }
			... on BugSetTitleOperation { title was }
			... on BugAddCommentOperation { message }
			... on BugEditCommentOperation { comment: target message }
			... on BugLabelChangeOperation { added { name } removed { name } }
			... on BugSetStatusOperation { status }
			... on BugDependencyChangeOperation { addedIds removedIds }
			... on BugAssigneeChangeOperation { addedIds removedIds }
			... on BugSetMetadataOperation { target }
		} } } } }`, bugId), &data)

		requireNodes(t, c, "Operation", "Bug", []object{
			{"__typename": "BugCreateOperation", "title": "title", "message": "message"},
			{"__typename": "BugSetTitleOperation", "title": "new title", "was": "title"},
			{"__typename": "BugAddCommentOperation", "message": "comment"},
			{"__typename": "BugEditCommentOperation", "comment": bugId, "message": "edited"},
			{"__typename": "BugLabelChangeOperation", "added": []any{object{"name": "label"}}, "removed": []any{}},
			{"__typename": "BugAddCommentOperation", "message": "closing"},
			{"__typename": "BugSetStatusOperation", "status": "CLOSED"},
			{"__typename": "BugAddCommentOperation", "message": "reopening"},
			{"__typename": "BugSetStatusOperation", "status": "OPEN"},
			{"__typename": "BugSetStatusOperation", "status": "CLOSED"},
			{"__typename": "BugSetStatusOperation", "status": "OPEN"},
			{"__typename": "BugDependencyChangeOperation", "addedIds": []any{absentId.String()}, "removedIds": []any{}},
			{"__typename": "BugDependencyChangeOperation", "addedIds": []any{}, "removedIds": []any{absentId.String()}},
			{"__typename": "BugAssigneeChangeOperation", "addedIds": []any{rene.Id().String(), absentId.String()}, "removedIds": []any{}},
			{"__typename": "BugAssigneeChangeOperation", "addedIds": []any{}, "removedIds": []any{absentId.String()}},
			{"__typename": "BugSetMetadataOperation", "target": bugId},
			{"__typename": "BugUnknownOperation"},
		}, data.Repository.Bug.Operations.Nodes)
	})

	t.Run("timeline", func(t *testing.T) {
		var data struct {
			Repository struct {
				Bug struct {
					Timeline struct{ Nodes []object }
				}
			}
		}
		c.MustPost(fmt.Sprintf(`query { repository { bug(prefix: %q) { timeline { nodes {
			__typename id ... on Authored { author { name } }
			... on BugCreateTimelineItem { message edited history { message } }
			... on BugAddCommentTimelineItem { message edited history { message } }
			... on BugLabelChangeTimelineItem { added { name } removed { name } }
			... on BugSetStatusTimelineItem { status }
			... on BugSetTitleTimelineItem { title was }
			... on BugDependencyChangeTimelineItem { addedIds removedIds }
			... on BugAssigneeChangeTimelineItem { addedIds removedIds }
		} } } } }`, bugId), &data)

		// an edition is in the history of its comment
		comment := func(typename string, messages ...string) object {
			var history []any
			for _, message := range messages {
				history = append(history, object{"message": message})
			}
			return object{
				"__typename": typename,
				"message":    messages[len(messages)-1],
				"edited":     len(messages) > 1,
				"history":    history,
			}
		}
		requireNodes(t, c, "BugTimelineItem", "Bug", []object{
			comment("BugCreateTimelineItem", "message", "edited"),
			{"__typename": "BugSetTitleTimelineItem", "title": "new title", "was": "title"},
			comment("BugAddCommentTimelineItem", "comment"),
			{"__typename": "BugLabelChangeTimelineItem", "added": []any{object{"name": "label"}}, "removed": []any{}},
			comment("BugAddCommentTimelineItem", "closing"),
			{"__typename": "BugSetStatusTimelineItem", "status": "CLOSED"},
			comment("BugAddCommentTimelineItem", "reopening"),
			{"__typename": "BugSetStatusTimelineItem", "status": "OPEN"},
			{"__typename": "BugSetStatusTimelineItem", "status": "CLOSED"},
			{"__typename": "BugSetStatusTimelineItem", "status": "OPEN"},
			{"__typename": "BugDependencyChangeTimelineItem", "addedIds": []any{absentId.String()}, "removedIds": []any{}},
			{"__typename": "BugDependencyChangeTimelineItem", "addedIds": []any{}, "removedIds": []any{absentId.String()}},
			{"__typename": "BugAssigneeChangeTimelineItem", "addedIds": []any{rene.Id().String(), absentId.String()}, "removedIds": []any{}},
			{"__typename": "BugAssigneeChangeTimelineItem", "addedIds": []any{}, "removedIds": []any{absentId.String()}},
		}, data.Repository.Bug.Timeline.Nodes)
	})

	// the bug of a payload and the one of a query are resolved by two implementations
	// of models.BugWrapper
	t.Run("a payload shows the same bug as a query", func(t *testing.T) {
		// an actor of the bug, not a participant
		blaise, err := rc.Identities().New(t.Context(), "Blaise Pascal", "blaise@pascal.fr")
		require.NoError(t, err)
		b, err := rc.Bugs().ResolvePrefix(t.Context(), bugId)
		require.NoError(t, err)
		_, err = b.CloseRaw(blaise, time.Now().Unix(), nil)
		require.NoError(t, err)
		// a dependency, and a dependent
		dependency, _, err := rc.Bugs().New(t.Context(), "dependency", "")
		require.NoError(t, err)
		require.NoError(t, dependency.Commit(t.Context()))
		_, _, err = b.ChangeDependencies(t.Context(), []entity.Id{dependency.Id()}, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		dependent, _, err := rc.Bugs().New(t.Context(), "dependent", "")
		require.NoError(t, err)
		_, _, err = dependent.ChangeDependencies(t.Context(), []entity.Id{b.Id()}, nil)
		require.NoError(t, err)
		require.NoError(t, dependent.Commit(t.Context()))

		const fields = `
			id humanId status title createdAt lastEdit
			labels { name color { R G B } }
			author { id name }
			actors { totalCount nodes { id name } }
			participants { totalCount nodes { id name } }
			comments { totalCount nodes { id message author { id } } }
			timeline { totalCount nodes { __typename id } }
			operations { totalCount nodes { __typename id date } }
			assignees { id identity { id name } }
			dependencies { id bug { id } }
			dependents { totalCount nodes { id } }
			ready`

		var mutated struct {
			BugSetTitle struct{ Bug object }
		}
		c.MustPost(fmt.Sprintf(`mutation {
			bugSetTitle(input: {prefix: %q, title: "last title"}) { bug { %s } }
		}`, bugId, fields), &mutated)
		var queried struct {
			Repository struct{ Bug object }
		}
		c.MustPost(fmt.Sprintf(`query { repository { bug(prefix: %q) { %s } } }`, bugId, fields), &queried)

		require.Equal(t, "last title", queried.Repository.Bug["title"])
		require.Equal(t, queried.Repository.Bug, mutated.BugSetTitle.Bug)
	})
}

func TestBugDependencies(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)

	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	rc, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	mrc.Add("", rc)

	rene, err := rc.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rc.SetUserIdentity(t.Context(), rene))

	c := client.New(auth.Middleware(rene.Id())(NewHandler(mrc, nil, false)))

	newBug := func(t *testing.T, dependencies ...entity.Id) *cache.BugCache {
		t.Helper()
		b, _, err := rc.Bugs().New(t.Context(), "title", "")
		require.NoError(t, err)
		_, _, err = b.ChangeDependencies(t.Context(), dependencies, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		return b
	}

	// blocked depends on an open bug, a closed one, and one absent from the
	// repository
	open, closed := newBug(t), newBug(t)
	_, err = closed.Close(t.Context())
	require.NoError(t, err)
	require.NoError(t, closed.Commit(t.Context()))
	absent := entity.DeriveId([]byte("absent"))
	blocked := newBug(t, open.Id(), closed.Id(), absent)

	type dependency struct {
		Id  entity.Id
		Bug *struct{ Id entity.Id }
	}
	type bugs struct {
		TotalCount int
		Nodes      []struct{ Id entity.Id }
	}
	query := func(t *testing.T, id entity.Id) (data struct {
		Repository struct {
			Bug struct {
				Ready        bool
				Dependencies []dependency
				Dependents   bugs
			}
		}
	}) {
		t.Helper()
		c.MustPost(fmt.Sprintf(`query { repository { bug(prefix: %q) {
			ready
			dependencies { id bug { id } }
			dependents { totalCount nodes { id } }
		} } }`, id), &data)
		return data
	}

	t.Run("dependencies, one of them absent from the repository", func(t *testing.T) {
		present := func(id entity.Id) dependency {
			return dependency{Id: id, Bug: &struct{ Id entity.Id }{Id: id}}
		}
		expected := []dependency{present(open.Id()), present(closed.Id()), {Id: absent}}
		slices.SortFunc(expected, func(a, b dependency) int { return strings.Compare(a.Id.String(), b.Id.String()) })

		got := query(t, blocked.Id()).Repository.Bug
		require.Equal(t, expected, got.Dependencies)
		require.False(t, got.Ready)
	})

	t.Run("dependents, the most recently created first", func(t *testing.T) {
		later := newBug(t, open.Id())

		got := query(t, open.Id()).Repository.Bug.Dependents
		require.Equal(t, 2, got.TotalCount)
		require.Equal(t, []entity.Id{later.Id(), blocked.Id()}, []entity.Id{got.Nodes[0].Id, got.Nodes[1].Id})
		require.Empty(t, query(t, blocked.Id()).Repository.Bug.Dependents.Nodes)
	})

	t.Run("ready once its dependencies are closed", func(t *testing.T) {
		_, _, err := blocked.ChangeDependencies(t.Context(), nil, []entity.Id{absent})
		require.NoError(t, err)
		require.NoError(t, blocked.Commit(t.Context()))
		require.False(t, query(t, blocked.Id()).Repository.Bug.Ready)

		_, err = open.Close(t.Context())
		require.NoError(t, err)
		require.NoError(t, open.Commit(t.Context()))
		require.True(t, query(t, blocked.Id()).Repository.Bug.Ready)
	})

	type result struct {
		Id     entity.Id
		Status string
	}
	// changeDependencies runs bugChangeDependencies on the bug id, and returns its
	// payload: its operation, nil for none, its results, and the dependencies of the
	// bug, each with its dependents
	type payload struct {
		Operation *struct{ AddedIds, RemovedIds []entity.Id }
		Results   []result
		Bug       struct {
			Dependencies []struct {
				Id  entity.Id
				Bug *struct{ Dependents bugs }
			}
		}
	}
	changeDependencies := func(t *testing.T, id entity.Id, added, removed []string) (payload, error) {
		t.Helper()
		var data struct{ BugChangeDependencies payload }
		err := c.Post(`mutation($input: BugChangeDependenciesInput!) { bugChangeDependencies(input: $input) {
			operation { addedIds removedIds }
			results { id status }
			bug { dependencies { id bug { dependents { totalCount nodes { id } } } } }
		} }`, &data, client.Var("input", map[string]any{"prefix": id, "added": added, "removed": removed}))
		return data.BugChangeDependencies, err
	}

	t.Run("added and removed by mutations", func(t *testing.T) {
		b, dependency := newBug(t), newBug(t)
		dependencyPrefix := []string{dependency.Id().Human()}

		// in the payload, the dependency already has the bug as a dependent
		added, err := changeDependencies(t, b.Id(), dependencyPrefix, nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{dependency.Id()}, added.Operation.AddedIds)
		require.Equal(t, []result{{Id: dependency.Id(), Status: "ADDED"}}, added.Results)
		require.Len(t, added.Bug.Dependencies, 1)
		require.Equal(t, dependency.Id(), added.Bug.Dependencies[0].Id)
		require.Equal(t, 1, added.Bug.Dependencies[0].Bug.Dependents.TotalCount)
		require.Equal(t, b.Id(), added.Bug.Dependencies[0].Bug.Dependents.Nodes[0].Id)

		// added again, nothing changes
		again, err := changeDependencies(t, b.Id(), dependencyPrefix, nil)
		require.NoError(t, err)
		require.Nil(t, again.Operation)
		require.Equal(t, []result{{Id: dependency.Id(), Status: "ALREADY_SET"}}, again.Results)
		require.Equal(t, added.Bug, again.Bug)

		removed, err := changeDependencies(t, b.Id(), nil, dependencyPrefix)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{dependency.Id()}, removed.Operation.RemovedIds)
		require.Equal(t, []result{{Id: dependency.Id(), Status: "REMOVED"}}, removed.Results)
		require.Empty(t, removed.Bug.Dependencies)
		require.Empty(t, query(t, dependency.Id()).Repository.Bug.Dependents.Nodes)

		// removed again, nothing changes
		again, err = changeDependencies(t, b.Id(), nil, dependencyPrefix)
		require.NoError(t, err)
		require.Nil(t, again.Operation)
		require.Equal(t, []result{{Id: dependency.Id(), Status: "NOT_SET"}}, again.Results)
		require.Empty(t, again.Bug.Dependencies)

		// on itself, nothing changes
		again, err = changeDependencies(t, b.Id(), []string{b.Id().Human()}, nil)
		require.NoError(t, err)
		require.Nil(t, again.Operation)
		require.Equal(t, []result{{Id: b.Id(), Status: "SELF"}}, again.Results)
	})

	t.Run("the prefixes of a mutation", func(t *testing.T) {
		b := newBug(t, absent, open.Id())

		// added from the bugs of the repository
		_, err := changeDependencies(t, b.Id(), []string{entity.DeriveId([]byte("elsewhere")).String()}, nil)
		require.ErrorContains(t, err, "bug doesn't exist")

		// removed from the dependencies of the bug first, even one that isn't in the
		// repository, then from the bugs of the repository
		_, err = changeDependencies(t, b.Id(), nil, []string{""})
		require.ErrorContains(t, err, "Multiple matching bug found")
		removed, err := changeDependencies(t, b.Id(), nil, []string{absent.Human(), closed.Id().Human()})
		require.NoError(t, err)
		require.Equal(t, []result{{Id: absent, Status: "REMOVED"}, {Id: closed.Id(), Status: "NOT_SET"}}, removed.Results)
		require.Len(t, removed.Bug.Dependencies, 1)
		require.Equal(t, open.Id(), removed.Bug.Dependencies[0].Id)
	})
}

func TestBugAssignees(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)

	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	rc, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	mrc.Add("", rc)

	rene, err := rc.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rc.SetUserIdentity(t.Context(), rene))
	isaac, err := rc.Identities().New(t.Context(), "Isaac Newton", "isaac@newton.uk")
	require.NoError(t, err)

	c := client.New(auth.Middleware(rene.Id())(NewHandler(mrc, nil, false)))

	newBug := func(t *testing.T, assignees ...entity.Id) *cache.BugCache {
		t.Helper()
		b, _, err := rc.Bugs().New(t.Context(), "title", "")
		require.NoError(t, err)
		_, _, err = b.ChangeAssignees(t.Context(), assignees, nil)
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		return b
	}

	type assignee struct {
		Id       entity.Id
		Identity *struct{ Name string }
	}
	// assigned returns the assignee of the identity, as the API shows it
	assigned := func(i *cache.IdentityCache) assignee {
		return assignee{Id: i.Id(), Identity: &struct{ Name string }{Name: i.Name()}}
	}
	// sorted returns the assignees sorted by id, as the API shows them
	sorted := func(assignees ...assignee) []assignee {
		return slices.SortedFunc(slices.Values(assignees), func(a, b assignee) int { return strings.Compare(a.Id.String(), b.Id.String()) })
	}
	query := func(t *testing.T, id entity.Id) []assignee {
		t.Helper()
		var data struct {
			Repository struct {
				Bug struct{ Assignees []assignee }
			}
		}
		c.MustPost(fmt.Sprintf(`query { repository { bug(prefix: %q) { assignees { id identity { name } } } } }`, id), &data)
		return data.Repository.Bug.Assignees
	}

	type result struct {
		Id     entity.Id
		Status string
	}
	// changeAssignees runs bugChangeAssignees on the bug id, and returns its
	// payload: its operation, nil for none, its results, and the assignees of the
	// bug
	type payload struct {
		Operation *struct{ AddedIds, RemovedIds []entity.Id }
		Results   []result
		Bug       struct{ Assignees []assignee }
	}
	changeAssignees := func(t *testing.T, id entity.Id, added, removed []string) (payload, error) {
		t.Helper()
		var data struct{ BugChangeAssignees payload }
		err := c.Post(`mutation($input: BugChangeAssigneesInput!) { bugChangeAssignees(input: $input) {
			operation { addedIds removedIds }
			results { id status }
			bug { assignees { id identity { name } } }
		} }`, &data, client.Var("input", map[string]any{"prefix": id, "added": added, "removed": removed}))
		return data.BugChangeAssignees, err
	}

	t.Run("assigned and unassigned by mutations", func(t *testing.T) {
		b := newBug(t)
		renePrefix := []string{rene.Id().Human()}

		added, err := changeAssignees(t, b.Id(), []string{rene.Id().Human(), isaac.Id().Human(), rene.Id().Human()}, nil)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{rene.Id(), isaac.Id()}, added.Operation.AddedIds)
		require.Equal(t, []result{
			{Id: rene.Id(), Status: "ADDED"},
			{Id: isaac.Id(), Status: "ADDED"},
			{Id: rene.Id(), Status: "DUPLICATE_IN_OP"},
		}, added.Results)
		require.Equal(t, sorted(assigned(rene), assigned(isaac)), added.Bug.Assignees)
		require.Equal(t, added.Bug.Assignees, query(t, b.Id()))

		// added again, nothing changes
		again, err := changeAssignees(t, b.Id(), renePrefix, nil)
		require.NoError(t, err)
		require.Nil(t, again.Operation)
		require.Equal(t, []result{{Id: rene.Id(), Status: "ALREADY_ASSIGNED"}}, again.Results)
		require.Equal(t, added.Bug, again.Bug)

		removed, err := changeAssignees(t, b.Id(), nil, renePrefix)
		require.NoError(t, err)
		require.Equal(t, []entity.Id{rene.Id()}, removed.Operation.RemovedIds)
		require.Equal(t, []result{{Id: rene.Id(), Status: "REMOVED"}}, removed.Results)
		require.Equal(t, []assignee{assigned(isaac)}, removed.Bug.Assignees)

		// removed again, nothing changes
		again, err = changeAssignees(t, b.Id(), nil, renePrefix)
		require.NoError(t, err)
		require.Nil(t, again.Operation)
		require.Equal(t, []result{{Id: rene.Id(), Status: "NOT_ASSIGNED"}}, again.Results)
		require.Equal(t, removed.Bug, again.Bug)
	})

	t.Run("an assignee absent from the repository", func(t *testing.T) {
		absent := entity.DeriveId([]byte("absent"))
		b := newBug(t, absent, isaac.Id())

		// shown without its identity
		require.Equal(t, sorted(assignee{Id: absent}, assigned(isaac)), query(t, b.Id()))

		// added from the identities of the repository
		_, err := changeAssignees(t, b.Id(), []string{entity.DeriveId([]byte("elsewhere")).String()}, nil)
		require.ErrorContains(t, err, "identity doesn't exist")

		// removed from the assignees of the bug first, even one that isn't in the
		// repository, then from the identities of the repository
		_, err = changeAssignees(t, b.Id(), nil, []string{""})
		require.ErrorContains(t, err, "Multiple matching identity found")
		removed, err := changeAssignees(t, b.Id(), nil, []string{absent.Human(), rene.Id().Human()})
		require.NoError(t, err)
		require.Equal(t, []result{{Id: absent, Status: "REMOVED"}, {Id: rene.Id(), Status: "NOT_ASSIGNED"}}, removed.Results)
		require.Equal(t, []assignee{assigned(isaac)}, removed.Bug.Assignees)
	})
}

func TestBugChangeLabels(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)

	mrc := cache.NewMultiRepoCache()
	t.Cleanup(func() { require.NoError(t, mrc.Close()) })
	rc, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	mrc.Add("", rc)

	rene, err := rc.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rc.SetUserIdentity(t.Context(), rene))

	c := client.New(auth.Middleware(rene.Id())(NewHandler(mrc, nil, false)))

	newBug := func(t *testing.T) *cache.BugCache {
		t.Helper()
		b, _, err := rc.Bugs().New(t.Context(), "title", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		return b
	}

	type result struct {
		Label  struct{ Name string }
		Status string
	}
	// changeLabels runs bugChangeLabels on the bug id, and returns its payload:
	// its operation, nil for none, and its results
	type payload struct {
		Operation *struct{ Id string }
		Results   []result
	}
	changeLabels := func(t *testing.T, id entity.Id, added, removed []string) payload {
		t.Helper()
		var data struct{ BugChangeLabels payload }
		c.MustPost(`mutation($input: BugChangeLabelInput!) { bugChangeLabels(input: $input) {
			operation { id }
			results { label { name } status }
		} }`, &data, client.Var("input", map[string]any{"prefix": id, "added": added, "Removed": removed}))
		return data.BugChangeLabels
	}
	// statuses returns the label and status of each result
	statuses := func(results []result) [][2]string {
		var res [][2]string
		for _, r := range results {
			res = append(res, [2]string{r.Label.Name, r.Status})
		}
		return res
	}

	t.Run("nothing changed, no operation", func(t *testing.T) {
		b := newBug(t)
		before := b.LastCommit()

		changed := changeLabels(t, b.Id(), nil, []string{"unset"})
		require.Nil(t, changed.Operation)
		require.Equal(t, [][2]string{{"unset", "DOESNT_EXIST"}}, statuses(changed.Results))

		b, err := rc.Bugs().Resolve(t.Context(), b.Id())
		require.NoError(t, err)
		require.Equal(t, before, b.LastCommit())
	})

	t.Run("each status as the schema names it", func(t *testing.T) {
		b := newBug(t)

		changed := changeLabels(t, b.Id(), []string{"set", "set"}, nil)
		require.NotNil(t, changed.Operation)
		require.Equal(t, [][2]string{{"set", "ADDED"}, {"set", "DUPLICATE_IN_OP"}}, statuses(changed.Results))

		changed = changeLabels(t, b.Id(), []string{"set"}, []string{"set"})
		require.NotNil(t, changed.Operation)
		require.Equal(t, [][2]string{{"set", "ALREADY_SET"}, {"set", "REMOVED"}}, statuses(changed.Results))
	})
}
