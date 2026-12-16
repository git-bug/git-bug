package commands

import (
	"github.com/spf13/cobra"

	"github.com/git-bug/git-bug/commands/execenv"
	"github.com/git-bug/git-bug/termui2"
)

// newTermUI2Command launches the terminal UI being rewritten, hidden until it
// replaces the termui command.
func newTermUI2Command(env *execenv.Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "termui2",
		Short:   "Launch the new terminal UI",
		Hidden:  true,
		PreRunE: execenv.LoadBackend(env, execenv.EnsureUser(), execenv.FollowChanges()),
		RunE: execenv.CloseBackend(env, func(cmd *cobra.Command, args []string) error {
			return termui2.Run(cmd.Context(), env.Backend)
		}),
	}

	return cmd
}
