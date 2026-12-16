package bug

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entities/config"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag/dagtest"
	"github.com/git-bug/git-bug/repository"
)

func TestLabelChangeSerialize(t *testing.T) {
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*LabelChangeOperation, entity.Resolvers) {
		return NewLabelChangeOperation(author, unixTime, []common.Label{"added"}, []common.Label{"removed"}), nil
	})
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*LabelChangeOperation, entity.Resolvers) {
		return NewLabelChangeOperation(author, unixTime, []common.Label{"added"}, nil), nil
	})
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*LabelChangeOperation, entity.Resolvers) {
		return NewLabelChangeOperation(author, unixTime, nil, []common.Label{"removed"}), nil
	})
}

func TestLabelChangeApply(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	unix := time.Now().Unix()

	// apply returns the bug after the given operations, applied in this order
	apply := func(ops ...Operation) *Snapshot {
		snap := &Snapshot{}
		NewCreateOp(rene, unix, "title", "message", nil).Apply(snap)
		for _, op := range ops {
			op.Apply(snap)
		}
		return snap
	}

	t.Run("sorted", func(t *testing.T) {
		snap := apply(NewLabelChangeOperation(rene, unix, []common.Label{"c", "a", "b"}, nil))
		require.Equal(t, []common.Label{"a", "b", "c"}, snap.Labels)

		NewLabelChangeOperation(rene, unix, []common.Label{"d"}, []common.Label{"b"}).Apply(snap)
		require.Equal(t, []common.Label{"a", "c", "d"}, snap.Labels)
	})

	t.Run("in both lists, removed", func(t *testing.T) {
		both := NewLabelChangeOperation(rene, unix, []common.Label{"a"}, []common.Label{"a"})
		require.Empty(t, apply(both).Labels)
		require.Empty(t, apply(NewLabelChangeOperation(rene, unix, []common.Label{"a"}, nil), both).Labels)
	})
}

func TestChangeLabels(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	unix := time.Now().Unix()

	t.Run("in both lists, not set after", func(t *testing.T) {
		b, _, err := Create(rene, unix, "title", "message", nil, nil)
		require.NoError(t, err)
		b.Append(NewLabelChangeOperation(rene, unix, []common.Label{"set"}, nil))

		both := []string{"set", "unset"}
		results, op, err := ChangeLabels(b, rene, unix, both, both, nil)
		require.NoError(t, err)
		require.Equal(t, []LabelChangeResult{
			{Label: "set", Status: LabelChangeAlreadySet},
			{Label: "unset", Status: LabelChangeDuplicateInOp},
			{Label: "set", Status: LabelChangeRemoved},
			{Label: "unset", Status: LabelChangeDoesntExist},
		}, results)
		require.Empty(t, op.Added)
		require.Equal(t, []common.Label{"set"}, op.Removed)
		require.Empty(t, b.Compile().Labels)

		// nothing else changing, no operation
		before := len(b.Operations())
		results, op, err = ChangeLabels(b, rene, unix, []string{"unset"}, []string{"unset"}, nil)
		require.NoError(t, err)
		require.Equal(t, []LabelChangeResult{
			{Label: "unset", Status: LabelChangeDuplicateInOp},
			{Label: "unset", Status: LabelChangeDoesntExist},
		}, results)
		require.Nil(t, op)
		require.Len(t, b.Operations(), before)
	})

	t.Run("an invalid label, refused", func(t *testing.T) {
		b, _, err := Create(rene, unix, "title", "message", nil, nil)
		require.NoError(t, err)

		for _, change := range []struct{ add, remove []string }{
			{add: []string{"ok", " "}},
			{add: []string{"ok"}, remove: []string{" "}},
		} {
			_, op, err := ChangeLabels(b, rene, unix, change.add, change.remove, nil)
			require.Error(t, err)
			require.Nil(t, op)
		}
		require.Len(t, b.Operations(), 1)
	})
}

// A label change is judged by the allowed labels of its era, see config.md §9.3
// in the spec.
func TestLabelChangeAllowed(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rene.Commit(t.Context(), repo))
	isaac, err := identity.NewIdentity(repo, "Isaac Newton", "isaac@newton.uk")
	require.NoError(t, err)
	require.NoError(t, isaac.Commit(t.Context(), repo))
	unix := time.Now().Unix()

	commit := func(b *Bug, op Operation) {
		t.Helper()
		b.Append(op)
		require.NoError(t, b.Commit(t.Context(), repo))
	}

	// labels added before the restriction
	b, _, err := Create(rene, unix, "title", "message", nil, nil)
	require.NoError(t, err)
	require.NoError(t, b.Commit(t.Context(), repo))
	commit(b, NewLabelChangeOperation(rene, unix, []common.Label{"kept", "removed"}, nil))

	// the restriction applies to the bug operations made after it
	c, _, err := config.Create(repo, rene, unix)
	require.NoError(t, err)
	_, err = config.LabelsAllow(c, repo, rene, unix, "bug")
	require.NoError(t, err)
	cfg := c.Compile()

	// in part
	partial := NewLabelChangeOperation(isaac, unix, []common.Label{"bug", "wontfix"}, []common.Label{"removed"})
	commit(b, partial)
	// as a whole
	refused := NewLabelChangeOperation(isaac, unix, []common.Label{"wontfix"}, nil)
	commit(b, refused)

	t.Run("judged by its era", func(t *testing.T) {
		snap := b.CompileWith(cfg)
		require.Same(t, cfg, snap.Config())

		// granted before the restriction, a label stays
		require.Equal(t, []common.Label{"bug", "kept"}, snap.Labels)

		// what is refused is left out, timeline included
		require.Len(t, snap.Timeline, 3)
		item := snap.Timeline[2].(*LabelChangeTimelineItem)
		require.Equal(t, entity.CombineIds(b.Id(), partial.Id()), item.CombinedId())
		require.Equal(t, []common.Label{"bug"}, item.Added)
		require.Equal(t, []common.Label{"removed"}, item.Removed)
		require.Len(t, snap.Actors, 2)

		// the operations stay, as valid as any
		require.Len(t, snap.Operations, 4)
		require.Equal(t, refused.Id(), snap.Operations[3].Id())
	})

	t.Run("not committed yet", func(t *testing.T) {
		// judged by the latest config
		read, err := Read(t.Context(), repo, b.Id())
		require.NoError(t, err)
		read.Append(NewLabelChangeOperation(isaac, unix, []common.Label{"staged"}, nil))

		snap := read.CompileWith(cfg)
		require.Equal(t, []common.Label{"bug", "kept"}, snap.Labels)
		require.Len(t, snap.Timeline, 3)
	})

	t.Run("without config", func(t *testing.T) {
		snap := b.Compile()
		require.Equal(t, []common.Label{"bug", "kept", "wontfix"}, snap.Labels)
		require.Len(t, snap.Timeline, 4)
	})
}
