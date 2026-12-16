package jira

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository/repotest"
)

// The dependencies and the assignees of a bug are not exported, nor marked as
// such, and their author needs no credentials.
func TestExportUnsupported(t *testing.T) {
	backend, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, backend.Close()) })
	author, err := backend.Identities().New(t.Context(), "test identity", "test@test.org")
	require.NoError(t, err)

	// a bug already exported, changed since
	unix := time.Now().Unix()
	b, _, err := backend.Bugs().NewRaw(t.Context(), author, unix, "title", "message", nil, map[string]string{
		metaKeyJiraId: "1",
	})
	require.NoError(t, err)
	dependency := entity.DeriveId([]byte("dependency"))
	_, added, err := bug.ChangeDependencies(b, author, unix, []entity.Id{dependency}, nil, nil)
	require.NoError(t, err)
	_, removed, err := bug.ChangeDependencies(b, author, unix, nil, []entity.Id{dependency}, nil)
	require.NoError(t, err)
	_, assigned, err := bug.ChangeAssignees(b, author, unix, []entity.Id{author.Id()}, nil, nil)
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context()))

	exporter := &jiraExporter{
		// no credentials for the author
		identityClient:     make(map[entity.Id]*Client),
		cachedOperationIDs: make(map[entity.Id]string),
	}
	out := make(chan core.ExportResult, 10)
	require.NoError(t, exporter.exportBug(t.Context(), b, out))
	close(out)
	for result := range out {
		require.Equal(t, core.ExportEventNothing, result.Event, result)
	}

	ops := b.Snapshot().Operations
	require.Len(t, ops, 4)
	require.Equal(t, added.Id(), ops[1].Id())
	require.Equal(t, removed.Id(), ops[2].Id())
	require.Equal(t, assigned.Id(), ops[3].Id())
	for _, op := range ops[1:] {
		_, exported := op.GetMetadata(metaKeyJiraId)
		require.False(t, exported)
	}
}
