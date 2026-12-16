package bugcmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/commands/bug/testenv"
	"github.com/git-bug/git-bug/commands/execenv"
)

func TestBugLabel(t *testing.T) {
	// run runs a label command on the bug, and returns what it printed
	run := func(t *testing.T, env *execenv.Env, cmd func(*execenv.Env, []string) error, args ...string) string {
		t.Helper()
		env.Out.Reset()
		require.NoError(t, cmd(env, args))
		return env.Out.String()
	}

	t.Run("added, then already set", func(t *testing.T) {
		env, bugID := testenv.NewTestEnvAndBug(t)
		require.Equal(t, "label bug added\n", run(t, env, runBugLabelNew, bugID.Human(), "bug"))
		require.Equal(t, "label bug was already set\n", run(t, env, runBugLabelNew, bugID.Human(), "bug"))
	})

	t.Run("removed, then not set", func(t *testing.T) {
		env, bugID := testenv.NewTestEnvAndBug(t)
		run(t, env, runBugLabelNew, bugID.Human(), "bug")
		require.Equal(t, "label bug removed\n", run(t, env, runBugLabelRm, bugID.Human(), "bug"))
		require.Equal(t, "label bug doesn't exist on this bug\n", run(t, env, runBugLabelRm, bugID.Human(), "bug"))
	})
}
