package buginput

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/repository/repotest"
)

func TestFileInputPreservesMarkdown(t *testing.T) {
	const body = "# Steps\n\n## Run\n\n```sh\n#!/bin/sh\n# note\n```"
	file := filepath.Join(t.TempDir(), "message.md")
	require.NoError(t, os.WriteFile(file, []byte(body+"\n"), 0644))

	t.Run("comment", func(t *testing.T) {
		message, err := BugCommentFileInput(file)
		require.NoError(t, err)
		require.Equal(t, body, message)
	})

	t.Run("explicit title", func(t *testing.T) {
		title, message, err := BugCreateFileInput(file, "title")
		require.NoError(t, err)
		require.Equal(t, "title", title)
		require.Equal(t, body, message)
	})

	t.Run("title from file", func(t *testing.T) {
		require.NoError(t, os.WriteFile(file, []byte("\n title \n\n"+body+"\n"), 0644))
		title, message, err := BugCreateFileInput(file, "")
		require.NoError(t, err)
		require.Equal(t, "title", title)
		require.Equal(t, body, message)
	})
}

func TestEditorInputPreservesMarkdown(t *testing.T) {
	// Save the pre-filled template unchanged, as when editing an existing comment.
	editor, err := exec.LookPath("true")
	if err != nil {
		t.Skip("no 'true' command available as a no-op editor")
	}
	t.Setenv("GIT_EDITOR", editor)
	repo := repotest.NewGoGitRepo(t, false)

	const body = "# Steps\n\n## Run\n\n# ------------------------ >8 ------------------------\n# Result"
	t.Run("comment", func(t *testing.T) {
		message, err := BugCommentEditorInput(repo, body)
		require.NoError(t, err)
		require.Equal(t, body, message)
	})
	t.Run("new bug", func(t *testing.T) {
		title, message, err := BugCreateEditorInput(repo, "title", body)
		require.NoError(t, err)
		require.Equal(t, "title", title)
		require.Equal(t, body, message)
	})
	t.Run("empty template", func(t *testing.T) {
		_, err := BugCommentEditorInput(repo, "")
		require.ErrorIs(t, err, ErrEmptyMessage)
		_, _, err = BugCreateEditorInput(repo, "", "")
		require.ErrorIs(t, err, ErrEmptyTitle)
	})
}
