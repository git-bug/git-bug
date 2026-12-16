package bug

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag/dagtest"
	"github.com/git-bug/git-bug/repository"
)

func TestAssigneeChangeSerialize(t *testing.T) {
	added, removed := entity.DeriveId([]byte("added")), entity.DeriveId([]byte("removed"))

	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*AssigneeChangeOperation, entity.Resolvers) {
		return NewAssigneeChangeOp(author, unixTime, []entity.Id{added}, []entity.Id{removed}), nil
	})
}

// The stored form of the operation, as in the examples of bug.md and
// testdata/bug.json in the spec: it can't change once bugs hold them.
func TestAssigneeChangeFormat(t *testing.T) {
	const (
		first  = entity.Id("b29b7b2e0acb0a91dcf3c6c9d8e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c9d8e7")
		second = entity.Id("63f11b2fffac2a312850b87431cb37e1f2f423b61ef64df49ac46524cbc512b3")
	)

	cases := []struct {
		name           string
		raw            string
		added, removed []entity.Id
	}{
		{
			"added",
			`{"type":11,"timestamp":1609495200,"nonce":"MMMMMMMMMMMMMMMMMMMMMMMMMMMM","added":["63f11b2fffac2a312850b87431cb37e1f2f423b61ef64df49ac46524cbc512b3"]}`,
			[]entity.Id{second}, nil,
		},
		{
			"removed",
			`{"type":11,"timestamp":1609498800,"nonce":"PPPPPPPPPPPPPPPPPPPPPPPPPPPP","removed":["63f11b2fffac2a312850b87431cb37e1f2f423b61ef64df49ac46524cbc512b3"]}`,
			nil, []entity.Id{second},
		},
		{
			"both",
			`{"type":11,"timestamp":1609488000,"nonce":"jVz9uB2sQ8rPeAcX6YfJdOAAAAA=","added":["b29b7b2e0acb0a91dcf3c6c9d8e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c9d8e7"],"removed":["63f11b2fffac2a312850b87431cb37e1f2f423b61ef64df49ac46524cbc512b3"]}`,
			[]entity.Id{first}, []entity.Id{second},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			op, err := operationUnmarshaler(t.Context(), []byte(c.raw), nil)
			require.NoError(t, err)
			require.IsType(t, &AssigneeChangeOperation{}, op)
			require.Equal(t, c.added, op.(*AssigneeChangeOperation).Added)
			require.Equal(t, c.removed, op.(*AssigneeChangeOperation).Removed)

			written, err := json.Marshal(op)
			require.NoError(t, err)
			require.JSONEq(t, c.raw, string(written))
		})
	}
}

func TestAssigneeChangeApply(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	isaac, err := identity.NewIdentity(repo, "Isaac Newton", "isaac@newton.uk")
	require.NoError(t, err)
	unix := time.Now().Unix()

	const (
		a = entity.Id("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		b = entity.Id("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
		c = entity.Id("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")
	)
	create := NewCreateOp(rene, unix, "title", "message", nil)

	// apply returns the bug after the given operations, applied in this order
	apply := func(ops ...Operation) *Snapshot {
		snap := &Snapshot{}
		create.Apply(snap)
		for _, op := range ops {
			op.Apply(snap)
		}
		return snap
	}
	assign := func(author identity.Interface, ids ...entity.Id) Operation {
		return NewAssigneeChangeOp(author, unix, ids, nil)
	}
	unassign := func(author identity.Interface, ids ...entity.Id) Operation {
		return NewAssigneeChangeOp(author, unix, nil, ids)
	}

	t.Run("sorted", func(t *testing.T) {
		snap := apply(assign(isaac, c, a, b))
		require.Equal(t, []entity.Id{a, b, c}, snap.Assignees)
		require.True(t, snap.HasAssignee(b))

		unassign(isaac, b).Apply(snap)
		require.Equal(t, []entity.Id{a, c}, snap.Assignees)
		require.False(t, snap.HasAssignee(b))
	})

	t.Run("handed over", func(t *testing.T) {
		snap := apply(assign(isaac, a), NewAssigneeChangeOp(isaac, unix, []entity.Id{b}, []entity.Id{a}))
		require.Equal(t, []entity.Id{b}, snap.Assignees)
	})

	// two people may make the same change at once
	t.Run("repeated", func(t *testing.T) {
		snap := apply(assign(rene, a), assign(isaac, a, a))
		require.Equal(t, []entity.Id{a}, snap.Assignees)

		unassign(rene, a).Apply(snap)
		unassign(isaac, a).Apply(snap)
		require.Empty(t, snap.Assignees)
	})

	t.Run("the last operation wins", func(t *testing.T) {
		add, remove := assign(rene, a), unassign(isaac, a)
		require.Empty(t, apply(add, remove).Assignees)
		require.Equal(t, []entity.Id{a}, apply(remove, add).Assignees)
	})

	t.Run("in both lists, removed", func(t *testing.T) {
		require.Empty(t, apply(NewAssigneeChangeOp(isaac, unix, []entity.Id{a}, []entity.Id{a})).Assignees)
		require.Empty(t, apply(assign(isaac, a), NewAssigneeChangeOp(isaac, unix, []entity.Id{a}, []entity.Id{a})).Assignees)
	})

	t.Run("timeline and actors", func(t *testing.T) {
		op := NewAssigneeChangeOp(isaac, unix, []entity.Id{a, b}, []entity.Id{c})
		snap := apply(op)

		require.Len(t, snap.Timeline, 2)
		item := snap.Timeline[1].(*AssigneeChangeTimelineItem)
		require.Equal(t, entity.CombineIds(snap.Id(), op.Id()), item.CombinedId())
		require.Equal(t, []entity.Id{a, b}, item.Added)
		require.Equal(t, []entity.Id{c}, item.Removed)

		require.True(t, snap.HasActor(isaac.Id()))
		require.False(t, snap.HasParticipant(isaac.Id()))
	})
}

func TestChangeAssignees(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	unix := time.Now().Unix()

	// not an identity of the repository
	absent := entity.DeriveId([]byte("absent"))

	// newBug returns a bug with the given assignees
	newBug := func(t *testing.T, assignees ...entity.Id) *Bug {
		t.Helper()
		b, _, err := Create(rene, unix, "title", "message", nil, nil)
		require.NoError(t, err)
		if len(assignees) > 0 {
			b.Append(NewAssigneeChangeOp(rene, unix, assignees, nil))
		}
		return b
	}

	// requireRefused checks that a change failed, without an operation
	requireRefused := func(t *testing.T, b *Bug, add, remove []entity.Id) {
		t.Helper()
		before := len(b.Operations())
		_, op, err := ChangeAssignees(b, rene, unix, add, remove, nil)
		require.Error(t, err)
		require.Nil(t, op)
		require.Len(t, b.Operations(), before)
	}

	// requireUnchanged checks that a change succeeded with the given results,
	// without an operation
	requireUnchanged := func(t *testing.T, b *Bug, add, remove []entity.Id, want []AssigneeChangeResult) {
		t.Helper()
		before := len(b.Operations())
		results, op, err := ChangeAssignees(b, rene, unix, add, remove, nil)
		require.NoError(t, err)
		require.Equal(t, want, results)
		require.Nil(t, op)
		require.Len(t, b.Operations(), before)
	}

	t.Run("an invalid id, refused", func(t *testing.T) {
		b := newBug(t)
		requireRefused(t, b, []entity.Id{absent, "invalid"}, nil)
		requireRefused(t, b, []entity.Id{absent}, []entity.Id{"invalid"})
	})

	t.Run("nothing to change", func(t *testing.T) {
		b := newBug(t)
		requireUnchanged(t, b, nil, nil, nil)
		requireUnchanged(t, b, nil, []entity.Id{absent}, []AssigneeChangeResult{
			{Assignee: absent, Status: AssigneeChangeNotAssigned},
		})
	})

	t.Run("added", func(t *testing.T) {
		b := newBug(t)
		results, op, err := ChangeAssignees(b, rene, unix, []entity.Id{rene.Id(), absent, rene.Id()}, nil, map[string]string{"key": "value"})
		require.NoError(t, err)
		require.Equal(t, []AssigneeChangeResult{
			{Assignee: rene.Id(), Status: AssigneeChangeAdded},
			{Assignee: absent, Status: AssigneeChangeAdded},
			{Assignee: rene.Id(), Status: AssigneeChangeDuplicateInOp},
		}, results)
		require.Equal(t, []entity.Id{rene.Id(), absent}, op.Added)
		value, ok := op.GetMetadata("key")
		require.True(t, ok)
		require.Equal(t, "value", value)
		require.True(t, b.Compile().HasAssignee(rene.Id()))
		require.True(t, b.Compile().HasAssignee(absent))

		requireUnchanged(t, b, []entity.Id{absent}, nil, []AssigneeChangeResult{
			{Assignee: absent, Status: AssigneeChangeAlreadyAssigned},
		})
	})

	t.Run("only what changes", func(t *testing.T) {
		b := newBug(t, rene.Id(), absent)
		results, op, err := ChangeAssignees(b, rene, unix, []entity.Id{absent}, []entity.Id{rene.Id(), rene.Id()}, nil)
		require.NoError(t, err)
		require.Equal(t, []AssigneeChangeResult{
			{Assignee: absent, Status: AssigneeChangeAlreadyAssigned},
			{Assignee: rene.Id(), Status: AssigneeChangeRemoved},
			{Assignee: rene.Id(), Status: AssigneeChangeDuplicateInOp},
		}, results)
		require.Empty(t, op.Added)
		require.Equal(t, []entity.Id{rene.Id()}, op.Removed)
		require.Equal(t, []entity.Id{absent}, b.Compile().Assignees)

		requireUnchanged(t, b, nil, []entity.Id{rene.Id()}, []AssigneeChangeResult{
			{Assignee: rene.Id(), Status: AssigneeChangeNotAssigned},
		})
	})

	t.Run("in both lists, not assigned after", func(t *testing.T) {
		b := newBug(t, rene.Id())
		both := []entity.Id{rene.Id(), absent}
		results, op, err := ChangeAssignees(b, rene, unix, both, both, nil)
		require.NoError(t, err)
		require.Equal(t, []AssigneeChangeResult{
			{Assignee: rene.Id(), Status: AssigneeChangeAlreadyAssigned},
			{Assignee: absent, Status: AssigneeChangeDuplicateInOp},
			{Assignee: rene.Id(), Status: AssigneeChangeRemoved},
			{Assignee: absent, Status: AssigneeChangeNotAssigned},
		}, results)
		require.Empty(t, op.Added)
		require.Equal(t, []entity.Id{rene.Id()}, op.Removed)
		require.Empty(t, b.Compile().Assignees)

		requireUnchanged(t, b, []entity.Id{absent}, []entity.Id{absent}, []AssigneeChangeResult{
			{Assignee: absent, Status: AssigneeChangeDuplicateInOp},
			{Assignee: absent, Status: AssigneeChangeNotAssigned},
		})
	})
}
