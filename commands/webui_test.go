package commands

import (
	"testing"

	"github.com/99designs/gqlgen/client"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/commands/bug/testenv"
)

func TestWebUIRepositoryName(t *testing.T) {
	env, bugID, commentID := testenv.NewTestEnvAndBugWithComment(t)
	router, err := setupRoutes(env, webUIOptions{})
	require.NoError(t, err)
	c := client.New(router, client.Path("/graphql"))

	var data struct{ Repository struct{ Name string } }
	c.MustPost(`{ repository { name } }`, &data)
	require.Equal(t, "_", data.Repository.Name)

	// The name returned by the local server is also the route and mutation name.
	var result struct {
		BugEditComment struct{ Bug struct{ ID string } }
	}
	c.MustPost(`mutation($repo: String!, $target: String!) {
		bugEditComment(input: {repoRef: $repo, targetPrefix: $target, message: "edited"}) {
			bug { id }
		}
	}`, &result, client.Var("repo", data.Repository.Name), client.Var("target", commentID.String()))
	require.Equal(t, bugID.String(), result.BugEditComment.Bug.ID)
	b, err := env.Backend.Bugs().Resolve(t.Context(), bugID)
	require.NoError(t, err)
	require.Equal(t, "edited", b.Snapshot().Comments[1].Message)
}
