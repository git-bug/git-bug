package ui

import (
	"errors"
	"io"

	tea "charm.land/bubbletea/v2"

	buginput "github.com/git-bug/git-bug/commands/bug/input"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/text"
)

// EditedMsg carries the text written in the editor. Empty is true when the
// text was left empty, which aborts the edition.
type EditedMsg struct {
	// Tag tells the screen which edition this is the result of.
	Tag     any
	Title   string
	Message string
	Empty   bool
	Err     error
}

// EditNewBug opens the editor of the repository on the template of a new bug.
// The terminal UI pauses meanwhile.
func EditNewBug(repo repository.RepoCommonStorage, tag any) tea.Cmd {
	var title, message string
	return runEditor(func() (err error) {
		title, message, err = buginput.BugCreateEditorInput(repo, "", "")
		return err
	}, func(err error) tea.Msg {
		empty := errors.Is(err, buginput.ErrEmptyTitle)
		if empty {
			err = nil
		}
		return EditedMsg{
			Tag:     tag,
			Title:   text.CleanupOneLine(title),
			Message: text.Cleanup(message),
			Empty:   empty,
			Err:     err,
		}
	})
}

// EditComment opens the editor of the repository on a comment, pre-filled with
// preMessage. The terminal UI pauses meanwhile.
func EditComment(repo repository.RepoCommonStorage, preMessage string, tag any) tea.Cmd {
	var message string
	return runEditor(func() (err error) {
		message, err = buginput.BugCommentEditorInput(repo, preMessage)
		return err
	}, func(err error) tea.Msg {
		empty := errors.Is(err, buginput.ErrEmptyMessage)
		if empty {
			err = nil
		}
		return EditedMsg{
			Tag:     tag,
			Message: text.Cleanup(message),
			Empty:   empty,
			Err:     err,
		}
	})
}

// runEditor runs edit, which opens an editor on the terminal, while the terminal UI
// is paused.
func runEditor(edit func() error, done func(error) tea.Msg) tea.Cmd {
	return tea.Exec(funcExec(edit), done)
}

// funcExec is a function the terminal UI pauses for. The editor works on the
// terminal of the process itself, so the streams it is given don't matter.
type funcExec func() error

func (f funcExec) Run() error        { return f() }
func (funcExec) SetStdin(io.Reader)  {}
func (funcExec) SetStdout(io.Writer) {}
func (funcExec) SetStderr(io.Writer) {}
