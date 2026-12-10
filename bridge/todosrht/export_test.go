package todosrht

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/bridge/core/auth"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

func TestExporter(t *testing.T) {
	repo := repository.NewMockRepo()
	t.Cleanup(func() { require.NoError(t, repo.Close()) })
	backend, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, backend.Close()) })

	conf := core.Configuration{
		confKeyTrackerName:  "test-tracker",
		confKeyBaseUrl:      "https://todo.sr.ht",
		confKeyDefaultLogin: "test-user",
	}

	// Set the user identity in the backend first
	author, err := backend.Identities().New(t.Context(), "Test User", "test@example.com")
	require.NoError(t, err)

	// Set metadata on identity for cacheAllClient to find it
	author.SetMetadata(auth.MetaKeyLogin, "test-user")
	author.SetMetadata(metaKeyTodoSourceHutLogin, "test-user")
	err = author.Commit(t.Context())
	require.NoError(t, err)

	// Store a token for author so that Init() can find it
	token := auth.NewToken(target, "test-token")
	token.SetMetadata(auth.MetaKeyLogin, "test-user")
	token.SetMetadata(auth.MetaKeyBaseURL, "https://todo.sr.ht")
	err = auth.Store(repo, token)
	require.NoError(t, err)

	// Set the user identity in the backend
	err = backend.SetUserIdentity(t.Context(), author)
	require.NoError(t, err)

	mockClient := &MockClient{
		MockGetTicket: func(ctx context.Context, trackerName string, id int) (*Ticket, error) {
			return &Ticket{Id: id}, nil
		},
		MockGetTracker: func(ctx context.Context, name string) (*Tracker, error) {
			return &Tracker{Id: 1, Name: name}, nil
		},
		MockCreateTicket: func(ctx context.Context, trackerID int, input SubmitTicketInput) (*Ticket, error) {
			return &Ticket{Id: 1, Subject: input.Subject}, nil
		},
		MockCreateComment: func(ctx context.Context, trackerID, ticketID int, input SubmitCommentInput) (*Event, error) {
			return &Event{Id: 1}, nil
		},
		MockUpdateTicketStatus: func(ctx context.Context, trackerID, ticketID int, input UpdateStatusInput) (*Event, error) {
			return &Event{Id: 1}, nil
		},
		MockAddLabel: func(ctx context.Context, trackerID, ticketID, labelID int) (*Event, error) {
			return &Event{Id: 1}, nil
		},
		MockRemoveLabel: func(ctx context.Context, trackerID, ticketID, labelID int) (*Event, error) {
			return &Event{Id: 1}, nil
		},
		MockGetLabels: func(ctx context.Context, trackerName string, cursor *string) (*LabelCursor, error) {
			return &LabelCursor{Results: []Label{{Id: 1, Name: "bug"}}}, nil
		},
		MockCreateLabel: func(ctx context.Context, trackerID int, name, foregroundColor, backgroundColor string) (*Label, error) {
			return &Label{Id: 2, Name: name, ForegroundColor: foregroundColor, BackgroundColor: backgroundColor}, nil
		},
		MockDeleteLabel: func(ctx context.Context, labelID int) (*Label, error) {
			return &Label{Id: labelID, Name: "deleted-label"}, nil
		},
		MockAssignUser: func(ctx context.Context, trackerID, ticketID, userID int) (*Event, error) {
			return &Event{Id: 999}, nil
		},
		MockUnassignUser: func(ctx context.Context, trackerID, ticketID, userID int) (*Event, error) {
			return &Event{Id: 998}, nil
		},
	}

	exporter := &todosrhtExporter{
		conf:               conf,
		identityClient:     map[entity.Id]TodosrhtClient{author.Id(): mockClient},
		tracker:            &Tracker{Id: 1, Name: "test-tracker"},
		cachedOperationIDs: make(map[entity.Id]string),
	}

	t.Run("Create and export a simple bug", func(t *testing.T) {
		_, _, err := backend.Bugs().New(t.Context(), "Simple Bug", "Description of simple bug")
		require.NoError(t, err)

		events, err := exporter.ExportAll(context.Background(), backend, time.Time{})
		require.NoError(t, err)

		for res := range events {
			assert.NoError(t, res.Err)
		}
	})

	t.Run("Export an operation on a bug created before since", func(t *testing.T) {
		bugCache, _, err := backend.Bugs().New(t.Context(), "Older bug", "Description")
		require.NoError(t, err)
		_, _, err = bugCache.AddComment(t.Context(), "New comment")
		require.NoError(t, err)
		require.NoError(t, bugCache.Commit(t.Context()))

		events, err := exporter.ExportAll(context.Background(), backend, time.Now().Add(time.Hour))
		require.NoError(t, err)
		var exported bool
		for res := range events {
			require.NoError(t, res.Err)
			if res.EntityId == bugCache.Id() && res.Event == core.ExportEventComment {
				exported = true
			}
		}
		require.True(t, exported, "comment on older bug was skipped")
	})

	t.Run("Add a comment to an existing bug", func(t *testing.T) {
		bugCache, _, err := backend.Bugs().New(t.Context(), "Bug with comment", "Description")
		require.NoError(t, err)

		_, _, err = bugCache.AddComment(t.Context(), "A first comment")
		require.NoError(t, err)
		require.NoError(t, bugCache.Commit(t.Context()))

		events, err := exporter.ExportAll(context.Background(), backend, time.Time{})
		require.NoError(t, err)

		for res := range events {
			assert.NoError(t, res.Err)
		}
	})

	t.Run("Change bug status", func(t *testing.T) {
		bugCache, _, err := backend.Bugs().New(t.Context(), "Bug to close", "Description")
		require.NoError(t, err)

		_, err = bugCache.Close(t.Context())
		require.NoError(t, err)
		require.NoError(t, bugCache.Commit(t.Context()))

		events, err := exporter.ExportAll(context.Background(), backend, time.Time{})
		require.NoError(t, err)

		for res := range events {
			assert.NoError(t, res.Err)
		}
	})

	t.Run("Add and remove labels", func(t *testing.T) {
		bugCache, _, err := backend.Bugs().New(t.Context(), "Bug with labels", "Description")
		require.NoError(t, err)

		_, _, err = bugCache.ChangeLabels(t.Context(), []string{"bug"}, nil)
		require.NoError(t, err)
		_, _, err = bugCache.ChangeLabels(t.Context(), nil, []string{"bug"})
		require.NoError(t, err)
		require.NoError(t, bugCache.Commit(t.Context()))

		events, err := exporter.ExportAll(context.Background(), backend, time.Time{})
		require.NoError(t, err)

		for res := range events {
			assert.NoError(t, res.Err)
		}
	})

}
