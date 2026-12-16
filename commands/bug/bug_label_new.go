package bugcmd

import (
	"github.com/spf13/cobra"

	"github.com/git-bug/git-bug/commands/execenv"
	"github.com/git-bug/git-bug/util/text"
)

func newBugLabelNewCommand(env *execenv.Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "new [BUG_ID] LABEL...",
		Short:   "Add a label to a bug",
		PreRunE: execenv.LoadBackend(env, execenv.EnsureUser()),
		RunE: execenv.CloseBackend(env, func(cmd *cobra.Command, args []string) error {
			return runBugLabelNew(env, args)
		}),
		ValidArgsFunction: BugAndLabelsCompletion(env, true),
	}

	return cmd
}

func runBugLabelNew(env *execenv.Env, args []string) error {
	b, cleanArgs, err := ResolveSelected(env.Ctx, env.Backend, args)
	if err != nil {
		return err
	}

	added := cleanArgs

	changes, _, err := b.ChangeLabels(env.Ctx, text.CleanupOneLineArray(added), nil)

	for _, change := range changes {
		env.Out.Println(change)
	}

	if err != nil {
		return err
	}

	return b.CommitAsNeeded(env.Ctx)
}
