package gitlab

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"testing"
	"time"

	gitlab "gitlab.com/gitlab-org/api/client-go"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository/repotest"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/bridge/core/auth"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
)

const (
	testRepoBaseName = "git-bug-test-gitlab-exporter"
)

type testCase struct {
	name     string
	bug      *cache.BugCache
	numOp    int // number of original operations
	numOpExp int // number of operations after export
	numOpImp int // number of operations after import
}

func testCases(t *testing.T, repo *cache.RepoCache) []*testCase {
	// simple bug
	simpleBug, _, err := repo.Bugs().New(t.Context(), "simple bug", "new bug")
	require.NoError(t, err)
	require.NoError(t, simpleBug.Commit(t.Context()))

	// bug with comments
	bugWithComments, _, err := repo.Bugs().New(t.Context(), "bug with comments", "new bug")
	require.NoError(t, err)
	require.NoError(t, bugWithComments.Commit(t.Context()))

	_, _, err = bugWithComments.AddComment(t.Context(), "new comment")
	require.NoError(t, err)
	require.NoError(t, bugWithComments.Commit(t.Context()))

	// bug with label changes
	bugLabelChange, _, err := repo.Bugs().New(t.Context(), "bug label change", "new bug")
	require.NoError(t, err)
	require.NoError(t, bugLabelChange.Commit(t.Context()))

	_, _, err = bugLabelChange.ChangeLabels(t.Context(), []string{"bug"}, nil)
	require.NoError(t, err)

	_, _, err = bugLabelChange.ChangeLabels(t.Context(), []string{"core"}, nil)
	require.NoError(t, err)

	_, _, err = bugLabelChange.ChangeLabels(t.Context(), nil, []string{"bug"})
	require.NoError(t, err)
	require.NoError(t, bugLabelChange.Commit(t.Context()))

	// bug with comments editions
	bugWithCommentEditions, createOp, err := repo.Bugs().New(t.Context(), "bug with comments editions", "new bug")
	require.NoError(t, err)
	require.NoError(t, bugWithCommentEditions.Commit(t.Context()))

	_, err = bugWithCommentEditions.EditComment(
		t.Context(), entity.CombineIds(bugWithCommentEditions.Id(), createOp.Id()), "first comment edited")
	require.NoError(t, err)

	commentId, _, err := bugWithCommentEditions.AddComment(t.Context(), "first comment")
	require.NoError(t, err)

	_, err = bugWithCommentEditions.EditComment(t.Context(), commentId, "first comment edited")
	require.NoError(t, err)
	require.NoError(t, bugWithCommentEditions.Commit(t.Context()))

	// bug status changed
	bugStatusChanged, _, err := repo.Bugs().New(t.Context(), "bug status changed", "new bug")
	require.NoError(t, err)
	require.NoError(t, bugStatusChanged.Commit(t.Context()))

	_, err = bugStatusChanged.Close(t.Context())
	require.NoError(t, err)

	_, err = bugStatusChanged.Open(t.Context())
	require.NoError(t, err)
	require.NoError(t, bugStatusChanged.Commit(t.Context()))

	// bug title changed
	bugTitleEdited, _, err := repo.Bugs().New(t.Context(), "bug title edited", "new bug")
	require.NoError(t, err)
	require.NoError(t, bugTitleEdited.Commit(t.Context()))

	_, err = bugTitleEdited.SetTitle(t.Context(), "bug title edited again")
	require.NoError(t, err)
	require.NoError(t, bugTitleEdited.Commit(t.Context()))

	return []*testCase{
		{
			name:     "simple bug",
			bug:      simpleBug,
			numOp:    1,
			numOpExp: 2,
			numOpImp: 1,
		},
		{
			name:     "bug with comments",
			bug:      bugWithComments,
			numOp:    2,
			numOpExp: 4,
			numOpImp: 2,
		},
		{
			name:     "bug label change",
			bug:      bugLabelChange,
			numOp:    4,
			numOpExp: 8,
			numOpImp: 4,
		},
		{
			name:     "bug with comment editions",
			bug:      bugWithCommentEditions,
			numOp:    4,
			numOpExp: 8,
			numOpImp: 2,
		},
		{
			name:     "bug changed status",
			bug:      bugStatusChanged,
			numOp:    3,
			numOpExp: 6,
			numOpImp: 3,
		},
		{
			name:     "bug title edited",
			bug:      bugTitleEdited,
			numOp:    2,
			numOpExp: 4,
			numOpImp: 2,
		},
	}
}

// The dependencies and the assignees of a bug are not exported, nor marked as such.
func TestExportUnsupported(t *testing.T) {
	backend, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, backend.Close()) })
	author, err := backend.Identities().New(t.Context(), "test identity", "test@test.org")
	require.NoError(t, err)

	// a bug already exported, changed since
	unix := time.Now().Unix()
	b, _, err := backend.Bugs().NewRaw(t.Context(), author, unix, "title", "message", nil, map[string]string{
		metaKeyGitlabId:      "1",
		metaKeyGitlabProject: "project",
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

	exporter := &gitlabExporter{
		conf: core.Configuration{confKeyProjectID: "project"},
		// nothing is sent: no client is needed
		identityClient:     map[entity.Id]*gitlab.Client{author.Id(): nil},
		cachedOperationIDs: make(map[string]string),
	}
	out := make(chan core.ExportResult, 10)
	exporter.exportBug(t.Context(), b, out)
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
		_, exported := op.GetMetadata(metaKeyGitlabId)
		require.False(t, exported)
	}
}

func TestGitlabPushPull(t *testing.T) {
	// token must have 'repo' and 'delete_repo' scopes
	envToken := os.Getenv("GITLAB_API_TOKEN")
	if envToken == "" {
		t.Skip("Env var GITLAB_API_TOKEN missing")
	}

	// create repo backend
	repo := repotest.NewGoGitRepo(t, false)

	backend, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	defer backend.Close()

	// set author identity
	login := "test-identity"
	author, err := backend.Identities().New(t.Context(), "test identity", "test@test.org")
	require.NoError(t, err)
	author.SetMetadata(metaKeyGitlabLogin, login)
	err = author.Commit(t.Context())
	require.NoError(t, err)

	err = backend.SetUserIdentity(t.Context(), author)
	require.NoError(t, err)

	token := auth.NewToken(target, envToken)
	token.SetMetadata(auth.MetaKeyLogin, login)
	token.SetMetadata(auth.MetaKeyBaseURL, defaultBaseURL)
	err = auth.Store(repo, token)
	require.NoError(t, err)

	tests := testCases(t, backend)

	// On interrupt, cancel ctx instead of killing the process, so that the test
	// fails normally and the cleanups below (removing the Gitlab repository) run.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	t.Cleanup(stop)

	// generate project name
	projectName := generateRepoName()

	// create target Gitlab repository
	projectID, err := createRepository(ctx, projectName, token)
	require.NoError(t, err)

	fmt.Printf("created project: %s (%d)\n", projectName, projectID)

	// Make sure to remove the Gitlab repository when the test end.
	// ctx is not used, as it's already canceled after an interrupt.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
		defer cancel()
		if err := deleteRepository(ctx, projectID, token); err != nil {
			t.Error(err)
			return
		}
		fmt.Printf("deleted repository: %s (%d)\n", projectName, projectID)
	})

	// initialize exporter
	exporter := &gitlabExporter{}
	err = exporter.Init(ctx, backend, core.Configuration{
		confKeyProjectID:     strconv.FormatInt(projectID, 10),
		confKeyGitlabBaseUrl: defaultBaseURL,
		confKeyDefaultLogin:  login,
	})
	require.NoError(t, err)

	start := time.Now()

	// export all bugs
	exportEvents, err := exporter.ExportAll(ctx, backend, time.Time{})
	require.NoError(t, err)

	for result := range exportEvents {
		require.NoError(t, result.Err)
	}
	require.NoError(t, err)

	fmt.Printf("repository exported in %f seconds\n", time.Since(start).Seconds())

	repoTwo := repotest.NewGoGitRepo(t, false)

	// create a second backend
	backendTwo, err := cache.NewRepoCacheNoEvents(repoTwo, nil)
	require.NoError(t, err)
	defer backendTwo.Close()

	importer := &gitlabImporter{}
	err = importer.Init(ctx, backend, core.Configuration{
		confKeyProjectID:     strconv.FormatInt(projectID, 10),
		confKeyGitlabBaseUrl: defaultBaseURL,
		confKeyDefaultLogin:  login,
	})
	require.NoError(t, err)

	// import all exported bugs to the second backend
	importEvents, err := importer.ImportAll(ctx, backendTwo, time.Time{})
	require.NoError(t, err)

	for result := range importEvents {
		require.NoError(t, result.Err)
	}

	require.Len(t, backendTwo.Bugs().AllIds(), len(tests))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// for each operation a SetMetadataOperation will be added
			// so number of operations should double
			require.Len(t, tt.bug.Snapshot().Operations, tt.numOpExp)

			// verify operation have correct metadata
			for _, op := range tt.bug.Snapshot().Operations {
				// Check if the originals operations (*not* SetMetadata) are tagged properly
				if _, ok := op.(dag.OperationDoesntChangeSnapshot); !ok {
					_, haveIDMetadata := op.GetMetadata(metaKeyGitlabId)
					require.True(t, haveIDMetadata)

					_, haveURLMetada := op.GetMetadata(metaKeyGitlabUrl)
					require.True(t, haveURLMetada)
				}
			}

			// get bug gitlab ID
			bugGitlabID, ok := tt.bug.Snapshot().GetCreateMetadata(metaKeyGitlabId)
			require.True(t, ok)

			// retrieve bug from backendTwo
			importedBug, err := backendTwo.Bugs().ResolveBugCreateMetadata(t.Context(), metaKeyGitlabId, bugGitlabID)
			require.NoError(t, err)

			// verify bug have same number of original operations
			require.Len(t, importedBug.Snapshot().Operations, tt.numOpImp)

			// verify bugs are tagged with origin=gitlab
			issueOrigin, ok := importedBug.Snapshot().GetCreateMetadata(core.MetaKeyOrigin)
			require.True(t, ok)
			require.Equal(t, issueOrigin, target)

			// TODO: maybe more tests to ensure bug final state
		})
	}
}

func generateRepoName() string {
	var letterRunes = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	b := make([]rune, 8)
	for i := range b {
		b[i] = letterRunes[rand.Intn(len(letterRunes))]
	}
	return fmt.Sprintf("%s-%s", testRepoBaseName, string(b))
}

// create repository need a token with scope 'repo'
func createRepository(ctx context.Context, name string, token *auth.Token) (int64, error) {
	client, err := buildClient(defaultBaseURL, token)
	if err != nil {
		return 0, err
	}

	project, _, err := client.Projects.CreateProject(
		&gitlab.CreateProjectOptions{
			Name: gitlab.Ptr(name),
		},
		gitlab.WithContext(ctx),
	)
	if err != nil {
		return 0, err
	}

	// fmt.Println("Project URL:", project.WebURL)

	return project.ID, nil
}

// delete repository need a token with scope 'delete_repo'
func deleteRepository(ctx context.Context, project int64, token *auth.Token) error {
	client, err := buildClient(defaultBaseURL, token)
	if err != nil {
		return err
	}

	_, err = client.Projects.DeleteProject(project, nil, gitlab.WithContext(ctx))
	return err
}

func TestGitlabCacheAllClient_MultipleLogins(t *testing.T) {
	repo := repotest.NewGoGitRepo(t, false)
	backend, err := cache.NewRepoCacheNoEvents(repo, nil)
	require.NoError(t, err)
	defer backend.Close()

	alice, err := backend.Identities().New(t.Context(), "Alice", "alice@example.com")
	require.NoError(t, err)
	alice.SetMetadata(metaKeyGitlabLogin, "alice")
	require.NoError(t, alice.Commit(t.Context()))

	bob, err := backend.Identities().New(t.Context(), "Bob", "bob@example.com")
	require.NoError(t, err)
	bob.SetMetadata(metaKeyGitlabLogin, "bob")
	require.NoError(t, bob.Commit(t.Context()))

	var lastToken string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastToken = r.Header.Get("PRIVATE-TOKEN")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer ts.Close()

	tokenAlice := auth.NewToken(target, "glpat-alice-secret-token")
	tokenAlice.SetMetadata(auth.MetaKeyLogin, "alice")
	tokenAlice.SetMetadata(auth.MetaKeyBaseURL, ts.URL)
	require.NoError(t, auth.Store(repo, tokenAlice))

	time.Sleep(10 * time.Millisecond)

	tokenBob := auth.NewToken(target, "glpat-bob-secret-token0")
	tokenBob.SetMetadata(auth.MetaKeyLogin, "bob")
	tokenBob.SetMetadata(auth.MetaKeyBaseURL, ts.URL)
	require.NoError(t, auth.Store(repo, tokenBob))

	ge := &gitlabExporter{
		conf: core.Configuration{
			confKeyGitlabBaseUrl: ts.URL,
		},
		identityClient: make(map[entity.Id]*gitlab.Client),
	}

	require.NoError(t, ge.cacheAllClient(context.Background(), backend, ts.URL))

	aliceClient, err := ge.getIdentityClient(alice.Id())
	require.NoError(t, err)
	_, _, _ = aliceClient.Projects.ListProjects(nil)
	require.Equal(t, "glpat-alice-secret-token", lastToken)

	bobClient, err := ge.getIdentityClient(bob.Id())
	require.NoError(t, err)
	_, _, _ = bobClient.Projects.ListProjects(nil)
	require.Equal(t, "glpat-bob-secret-token0", lastToken)
}
