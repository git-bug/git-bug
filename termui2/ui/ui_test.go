package ui

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/repository/repotest"
	"github.com/git-bug/git-bug/termui2/style"
)

func TestLabels(t *testing.T) {
	repo, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = repo.Close() })
	env := &Env{Repo: repo, Theme: style.New(true)}

	labels := []common.Label{"bug", "performance"}
	render := func(w int) string {
		return ansi.Strip(env.Labels(labels, w, lipgloss.NewStyle()))
	}

	t.Run("shows the names when they fit", func(t *testing.T) {
		require.Equal(t, "◼ bug ◼ performance", render(LabelsWidth(labels)))
		require.Equal(t, ansi.StringWidth("◼ bug ◼ performance"), LabelsWidth(labels))
	})

	t.Run("shows the boxes alone when the names don't fit", func(t *testing.T) {
		require.Equal(t, "◼ ◼", render(LabelsWidth(labels)-1))
	})

	t.Run("cuts the boxes when even they don't fit", func(t *testing.T) {
		require.Equal(t, "◼…", render(2))
	})
}
