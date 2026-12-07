package graphql

import (
	"fmt"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/api/auth"
	"github.com/git-bug/git-bug/api/graphql/models"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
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

func TestBugOperations(t *testing.T) {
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

	// the operations that dag defines for any entity are listed like the others
	b, _, err := rc.Bugs().New(t.Context(), "title", "body")
	require.NoError(t, err)
	_, err = b.SetMetadata(t.Context(), b.Id(), map[string]string{"key": "value"})
	require.NoError(t, err)
	b.Append(&bug.UnknownOperation{
		OpBase:  dag.NewOpBase(99, rene, time.Now().Unix()),
		RawJSON: []byte(`{"type":99,"timestamp":1,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAA="}`),
	})
	require.NoError(t, b.Commit(t.Context()))

	type operation struct {
		Typename string `json:"__typename"`
		Id       string
		Author   struct{ Name string }
		Target   string
	}
	var data struct {
		Repository struct {
			Bug struct {
				Operations struct{ Nodes []operation }
			}
		}
	}
	c.MustPost(fmt.Sprintf(`query { repository { bug(prefix: %q) { operations { nodes {
		__typename id author { name } ... on BugSetMetadataOperation { target }
	} } } } }`, b.Id()), &data)

	var expected []operation
	for i, typename := range []string{"BugCreateOperation", "BugSetMetadataOperation", "BugUnknownOperation"} {
		op := operation{Typename: typename, Id: b.Snapshot().Operations[i].Id().String()}
		op.Author.Name = "René Descartes"
		expected = append(expected, op)
	}
	expected[1].Target = b.Id().String()
	require.Equal(t, expected, data.Repository.Bug.Operations.Nodes)
}
