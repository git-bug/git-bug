// What tells the terminal UI that the repository changed: the cache reports
// each change, made through the terminal UI or outside of it, and the root model
// has the screen on top refresh.

package termui2

import (
	tea "charm.land/bubbletea/v2"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entity"
)

// changes passes on to the terminal UI the changes the cache reports. A change
// leaves a signal in a slot of one until the terminal UI takes it, the changes
// coming meanwhile merged into it: the cache never waits on the terminal UI,
// which may be the one writing.
type changes struct {
	repo   *cache.RepoCache
	signal chan struct{}
	stop   chan struct{}
}

// changedMsg tells the root model that the repository changed.
type changedMsg struct{}

// followChanges has the cache report its changes of the bugs, the boards, the
// identities and the project config, until stopped.
func followChanges(repo *cache.RepoCache) *changes {
	c := &changes{
		repo:   repo,
		signal: make(chan struct{}, 1),
		stop:   make(chan struct{}),
	}
	repo.Bugs().RegisterObserver("", c)
	repo.Boards().RegisterObserver("", c)
	repo.Identities().RegisterObserver("", c)
	repo.ProjectConfig().RegisterObserver("", c)
	return c
}

// EntityEvent leaves the signal of a change, unless one waits already.
func (c *changes) EntityEvent(cache.EntityEventType, string, string, entity.Id) {
	select {
	case c.signal <- struct{}{}:
	default:
	}
}

// wait returns a command waiting for the next change, reported as a
// changedMsg, or for the end of the following.
func (c *changes) wait() tea.Cmd {
	return func() tea.Msg {
		select {
		case <-c.signal:
			return changedMsg{}
		case <-c.stop:
			return nil
		}
	}
}

// close ends the following, and the command waiting.
func (c *changes) close() {
	c.repo.Bugs().UnregisterObserver(c)
	c.repo.Boards().UnregisterObserver(c)
	c.repo.Identities().UnregisterObserver(c)
	c.repo.ProjectConfig().UnregisterObserver(c)
	close(c.stop)
}
