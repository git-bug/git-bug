package bugview

import (
	"context"
	"regexp"
	"slices"
	"strings"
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

	t.Run("edits a comment", func(t *testing.T) {
		m, ctx := open(t)
		target := m.data.comments[0].CombinedId()
		cmd := m.Update(ctx, ui.EditedMsg{Tag: editTag{target: target}, Message: "a better description"})
		require.Nil(t, cmd)
		require.Equal(t, "a better description", m.data.comments[0].Message)
		require.True(t, m.Pending())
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

func TestSidebar(t *testing.T) {
	ctx := t.Context()

	// open returns the screen, 120 cells wide, of a new bug with labels, opened
	// by the first person and commented by the others.
	open := func(t *testing.T, labels []string, people ...string) *Model {
		repo, err := cache.NewRepoCacheNoEvents(repotest.NewGoGitRepo(t, false), nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = repo.Close() })
		var b *cache.BugCache
		for _, name := range people {
			user, err := repo.Identities().New(ctx, name, "")
			require.NoError(t, err)
			require.NoError(t, repo.SetUserIdentity(ctx, user))
			if b == nil {
				b, _, err = repo.Bugs().New(ctx, "a bug", "its description")
			} else {
				_, _, err = b.AddComment(ctx, "a comment")
			}
			require.NoError(t, err)
		}
		if len(labels) > 0 {
			_, _, err = b.ChangeLabels(ctx, labels, nil)
			require.NoError(t, err)
		}
		require.NoError(t, b.Commit(ctx))

		m := New(&ui.Env{Repo: repo, Theme: style.New(true)}, b.Id())
		m.Update(ctx, m.Init(ctx)())
		m.Update(ctx, tea.WindowSizeMsg{Width: 120, Height: 40})
		return m
	}
	// side returns the lines of the sidebar, without their styles and margins.
	side := func(m *Model) []string {
		var lines []string
		for _, line := range m.rendered().side.lines {
			lines = append(lines, strings.TrimSpace(ansi.Strip(line)))
		}
		return lines
	}
	// participants returns the lines of the participants, the last section.
	participants := func(t *testing.T, m *Model) []string {
		lines := side(m)
		i := slices.Index(lines, "PARTICIPANTS")
		require.GreaterOrEqual(t, i, 0)
		return lines[i+1:]
	}

	t.Run("takes the width of its widest entry, the participants one a line", func(t *testing.T) {
		m := open(t, []string{"lifecycle/rotten"}, "Cláudio Silva", "Jonathan Raphaelson")
		// the widest name, and the margin of the sections
		require.Equal(t, len("Jonathan Raphaelson")+2, m.rendered().sideWidth)
		require.Equal(t, []string{"Cláudio Silva", "Jonathan Raphaelson"}, participants(t, m))

		for line := range strings.SplitSeq(m.View(120, 40), "\n") {
			if strings.Contains(line, "STATUS") {
				require.Equal(t, 120, ansi.StringWidth(line), "the timeline takes the rest")
			}
		}
	})

	t.Run("gets no wider than its maximum, cutting what doesn't fit", func(t *testing.T) {
		m := open(t, []string{"a label whose name is far too long for the sidebar"}, "Ann")
		require.Equal(t, maxSidebarWidth, m.rendered().sideWidth)
		require.Contains(t, side(m), "◼ a label whose name is far too…")
	})

	t.Run("shows the first participants past five, and how many more", func(t *testing.T) {
		people := []string{"Ann", "Bob", "Cid", "Dan", "Eve", "Fay", "Gus"}
		require.Equal(t, people[:5], participants(t, open(t, nil, people[:5]...)))
		require.Equal(t, []string{"Ann", "Bob", "Cid", "Dan", "+3 more"}, participants(t, open(t, nil, people...)))
	})

	t.Run("opens a participant, or picks one among them all", func(t *testing.T) {
		m := open(t, nil, "Ann")
		m.setCursor(sectionStopOf(participantsSection))
		require.Equal(t, ui.OpenIdentityMsg{Id: m.data.participants[0]}, m.open()())

		people := []string{"Ann", "Bob", "Cid", "Dan", "Eve", "Fay", "Gus"}
		m = open(t, nil, people...)
		m.setCursor(sectionStopOf(participantsSection))
		overlay, ok := m.open()().(ui.OverlayMsg)
		require.True(t, ok)
		overlay.Overlay.Init()
		picker := ansi.Strip(overlay.Overlay.View(80, 30))
		for _, name := range people {
			require.Contains(t, picker, name, "the picker holds those past the five shown too")
		}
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

	t.Run("renders the headings without their marks, right above their text", func(t *testing.T) {
		out := render("# Crash\n\nIt crashes.\n\n## Steps\n\nStart it.")
		require.Equal(t, "Crash\nIt crashes.\n\nSteps\nStart it.", ansi.Strip(out))
		require.NotRegexp(t, background, out)
	})

	t.Run("keeps the lines of a quote within the width", func(t *testing.T) {
		out := render("> a quote long enough to wrap over more than one line of the comment")
		for _, line := range strings.Split(ansi.Strip(out), "\n") {
			require.LessOrEqual(t, ansi.StringWidth(line), 40)
			require.True(t, strings.HasPrefix(line, "▏"), "the bar starts %q", line)
		}
	})

	t.Run("marks each line of a code block with a bar, a blank one too", func(t *testing.T) {
		out := render("Before:\n\n```go\nif cfg == nil {\n\n}\n```")
		require.Equal(t, "Before:\n\n▎ if cfg == nil {\n▎\n▎ }", ansi.Strip(out))
		require.NotContains(t, out, codeMark)
	})

	t.Run("renders inline code with no block around it", func(t *testing.T) {
		out := render("run `q` to quit")
		require.Contains(t, ansi.Strip(out), "run q to quit")
		require.NotRegexp(t, background, out)
	})
}
