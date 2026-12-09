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
	mrc.Add("", rc)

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
	mrc.Add("", rc)

	rene, err := rc.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rc.SetUserIdentity(t.Context(), rene))

	c := client.New(auth.Middleware(rene.Id())(NewHandler(mrc, nil, false)))

	// a bug created an hour ago, then with every type of operation: those of the
	// mutations first
	hourAgo := time.Now().Add(-time.Hour).Unix()
	b, _, err := rc.Bugs().NewRaw(rene, hourAgo, "title", "message", nil, nil)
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
	_, err = bug.AddDependency(b, rene, time.Now().Unix(), absentId, nil)
	require.NoError(t, err)
	_, err = bug.RemoveDependency(b, rene, time.Now().Unix(), absentId, nil)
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

	type object = map[string]any

	// requireNodes checks nodes against the expected ones, which leave out the ids and
	// the author. They must be of all the types of the schema implementing the interface
	// for a bug, so that a new type has to be added here.
	requireNodes := func(t *testing.T, iface string, expected []object, nodes []object) {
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
			if strings.HasPrefix(possible.Name, "Bug") {
				require.True(t, slices.ContainsFunc(nodes, func(node object) bool {
					return node["__typename"] == possible.Name
				}), "no %s", possible.Name)
			}
		}
	}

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
			... on BugAddDependencyOperation { dependencyId }
			... on BugRemoveDependencyOperation { dependencyId }
			... on BugAssigneeChangeOperation { addedIds removedIds }
			... on BugSetMetadataOperation { target }
		} } } } }`, bugId), &data)

		requireNodes(t, "Operation", []object{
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
			{"__typename": "BugAddDependencyOperation", "dependencyId": absentId.String()},
			{"__typename": "BugRemoveDependencyOperation", "dependencyId": absentId.String()},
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
			... on BugAddDependencyTimelineItem { dependencyId }
			... on BugRemoveDependencyTimelineItem { dependencyId }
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
		requireNodes(t, "BugTimelineItem", []object{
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
			{"__typename": "BugAddDependencyTimelineItem", "dependencyId": absentId.String()},
			{"__typename": "BugRemoveDependencyTimelineItem", "dependencyId": absentId.String()},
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
		require.NoError(t, b.Commit(t.Context()))

		const fields = `
			id humanId status title createdAt lastEdit
			labels { name color { R G B } }
			author { id name }
			actors { totalCount nodes { id name } }
			participants { totalCount nodes { id name } }
			comments { totalCount nodes { id message author { id } } }
			timeline { totalCount nodes { __typename id } }
			operations { totalCount nodes { __typename id date } }`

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
