package bugview

import (
	"context"
	"regexp"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/repository/repotest"
	"github.com/git-bug/git-bug/termui2/style"
	"github.com/git-bug/git-bug/termui2/ui"
)

func TestComments(t *testing.T) {
	ctx := t.Context()

	// open returns the screen of a new bug, loaded, and the context of its unit
	// of work.
	open := func(t *testing.T) (*Model, context.Context) {
		repo, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = repo.Close() })
		user, err := repo.Identities().New(ctx, "Ann", "ann@example.com")
		require.NoError(t, err)
		require.NoError(t, repo.SetUserIdentity(ctx, user))
		b, _, err := repo.Bugs().New(ctx, "a bug", "its description")
		require.NoError(t, err)
		require.NoError(t, b.Commit(ctx))

		m := New(&ui.Env{Repo: repo, Theme: style.New(true)}, b.Id())
		uowCtx, uow := cache.StartUnitOfWork(ctx)
		m.Update(uowCtx, m.Init(uowCtx)())
		m.Update(uowCtx, tea.WindowSizeMsg{Width: 100, Height: 10})
		t.Cleanup(func() { require.NoError(t, uow.Commit(ctx)) })
		return m, uowCtx
	}
	// statusOf returns the text of the status a command reports, empty for
	// none.
	statusOf := func(cmd tea.Cmd) string {
		if cmd == nil {
			return ""
		}
		msg, _ := cmd().(ui.StatusMsg)
		return msg.Text
	}

	t.Run("adds a comment and shows it", func(t *testing.T) {
		m, ctx := open(t)
		cmd := m.Update(ctx, ui.EditedMsg{Tag: commentTag{}, Message: "a new comment"})
		require.Nil(t, cmd)
		require.Len(t, m.data.comments, 2)
		require.Equal(t, stop{kind: commentStop, index: 1}, m.cursor)
		require.True(t, m.Pending())

		c, i, _ := m.rendered().locate(m.cursor)
		require.LessOrEqual(t, m.offset, c.spans[i].start, "the new comment shows")
		require.Contains(t, ansi.Strip(m.View(100, 10)), "a new comment")
	})

	t.Run("tells when an edition changes nothing", func(t *testing.T) {
		m, ctx := open(t)
		target := m.data.comments[0].CombinedId()
		cmd := m.Update(ctx, ui.EditedMsg{Tag: editTag{target: target}, Message: "its description"})
		require.Equal(t, "Nothing changed", statusOf(cmd))
		require.False(t, m.Pending())
	})

	t.Run("aborts on an empty message", func(t *testing.T) {
		m, ctx := open(t)
		cmd := m.Update(ctx, ui.EditedMsg{Tag: commentTag{}, Empty: true})
		require.Equal(t, "Empty message, nothing changed", statusOf(cmd))
		require.Len(t, m.data.comments, 1)
	})
}

func TestMarkdown(t *testing.T) {
	// background matches a background color, in the styles of a text
	background := regexp.MustCompile(`\x1b\[[0-9;]*;48;`)
	render := func(text string) string {
		var md markdown
		return md.render(text, 40, style.New(true))
	}

	t.Run("leaves the text in the color of the terminal", func(t *testing.T) {
		out := render("It crashes **every** time.")
		require.Equal(t, "It crashes every time.", ansi.Strip(out))
		require.NotContains(t, out, "\x1b[38;")
	})

	t.Run("renders the top heading as the others, with no background", func(t *testing.T) {
		out := render("# Crash\n\n## Steps")
		require.Contains(t, ansi.Strip(out), "# Crash")
		require.NotRegexp(t, background, out)
	})

	t.Run("renders inline code with no block around it", func(t *testing.T) {
		out := render("run `q` to quit")
		require.Contains(t, ansi.Strip(out), "run q to quit")
		require.NotRegexp(t, background, out)
	})
}
