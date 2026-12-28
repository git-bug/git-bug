// Package termui2 is the terminal UI of git-bug: it browses and changes the bugs
// and the boards of a repository.
//
// The root model, app, holds the screens (see ui.Screen) in a stack per section,
// the bugs and the boards, and gives each screen a unit of work: what a screen
// changes is committed when it is left, as one action.
package termui2

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/git-bug/git-bug/cache"
)

// Run launches the terminal UI on the repository, until the user quits or ctx
// is done. The changes not committed yet are committed on the way out. The
// screen on top follows the changes of the repository, made outside of the
// terminal UI too.
func Run(ctx context.Context, repo *cache.RepoCache) error {
	a := newApp(ctx, repo)
	a.changes = followChanges(repo)
	defer a.changes.close()
	_, err := tea.NewProgram(a, tea.WithContext(ctx)).Run()
	if a.forceQuit {
		return err
	}
	// ctx may be done: the changes are committed all the same
	if commitErr := a.commitTop(context.WithoutCancel(ctx)); commitErr != nil {
		return errors.Join(err, commitErr)
	}
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}
