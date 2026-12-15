package resolvers

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository/repotest"
)

func TestBoardConnection(t *testing.T) {
	t.Run("a board gone since its id was listed is left out", func(t *testing.T) {
		repo := repotest.NewGoGitRepo(t, false)
		rc, err := cache.NewRepoCacheNoEvents(repo, nil)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, rc.Close()) })
		rene, err := rc.Identities().New(t.Context(), "René Descartes", "rene@descartes.fr")
		require.NoError(t, err)
		require.NoError(t, rc.SetUserIdentity(t.Context(), rene))

		b, _, err := rc.Boards().New(t.Context(), "Roadmap", "")
		require.NoError(t, err)
		require.NoError(t, b.Commit(t.Context()))
		gone := entity.DeriveId([]byte(t.Name()))

		conn, err := boardConnection(t.Context(), rc, []entity.Id{gone, b.Id()}, nil, nil, nil, nil)
		require.NoError(t, err)
		require.Equal(t, 1, conn.TotalCount)
		require.Equal(t, b.Id(), conn.Nodes[0].Id())
	})
}
