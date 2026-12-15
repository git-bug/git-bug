package buglist

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCells(t *testing.T) {
	t.Run("shows every assignee that fits", func(t *testing.T) {
		require.Equal(t, "Ann, Bob  ", assigneesCell([]string{"Ann", "Bob"}, 10))
	})

	t.Run("shows the first assignee and how many others when they don't fit", func(t *testing.T) {
		require.Equal(t, "Annabe… +2", assigneesCell([]string{"Annabelle", "Bob", "Carol"}, 10))
	})

	t.Run("cuts a single assignee", func(t *testing.T) {
		require.Equal(t, "Annabelle…", assigneesCell([]string{"Annabelle Lee"}, 10))
	})

	t.Run("shows nothing for no comment", func(t *testing.T) {
		require.Equal(t, "   ", commentsCell(0, 3))
	})

	t.Run("shows ∞ for more comments than the cell holds", func(t *testing.T) {
		require.Equal(t, " 12", commentsCell(12, 3))
		require.Equal(t, "  ∞", commentsCell(1000, 3))
	})
}
