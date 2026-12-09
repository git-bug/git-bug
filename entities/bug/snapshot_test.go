package bug

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

// A clone and its original can each have operations applied without the other noticing.
func TestSnapshotClone(t *testing.T) {
	repo := repository.NewMockRepo()

	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	isaac, err := identity.NewIdentity(repo, "Isaac Newton", "isaac@newton.uk")
	require.NoError(t, err)

	unix := time.Now().Unix()

	// apply builds a snapshot from scratch, so that two calls with the same
	// operations give independent, equal snapshots
	apply := func(ops ...Operation) *Snapshot {
		snap := &Snapshot{}
		for _, op := range ops {
			op.Apply(snap)
			snap.AppendOperation(op)
		}
		return snap
	}

	// in the order of the assignees and the dependencies of a bug
	first, second, third := entity.Id("1"), entity.Id("2"), entity.Id("3")

	create := NewCreateOp(rene, unix, "title", "create", nil)
	base := []Operation{
		create,
		NewAddCommentOp(rene, unix, "comment", nil),
		NewLabelChangeOperation(rene, unix, []common.Label{"first", "second"}, nil),
		NewAddDependencyOp(rene, unix, first),
		NewAddDependencyOp(rene, unix, second),
		NewAssigneeChangeOp(rene, unix, []entity.Id{first, second}, nil),
	}

	// one of each kind of operation that changes the snapshot: the comment edit and
	// the removals of a label, a dependency and an assignee modify existing elements
	// in place, the others append
	more := []Operation{
		NewEditCommentOp(isaac, unix, create.Id(), "create edited", nil),
		NewAddCommentOp(isaac, unix, "another comment", nil),
		NewSetTitleOp(isaac, unix, "edited title"),
		NewSetStatusOp(isaac, unix, common.ClosedStatus),
		NewLabelChangeOperation(isaac, unix, []common.Label{"third"}, []common.Label{"first"}),
		NewRemoveDependencyOp(isaac, unix, first),
		NewAddDependencyOp(isaac, unix, third),
		NewAssigneeChangeOp(isaac, unix, nil, []entity.Id{first}),
	}

	orig := apply(base...)
	clone := orig.Clone()
	require.Equal(t, orig, clone)

	// changing the clone leaves the original untouched
	for _, op := range more {
		op.Apply(clone)
		clone.AppendOperation(op)
	}
	require.Equal(t, apply(base...), orig)
	require.Equal(t, apply(append(base, more...)...), clone)

	// and changing the original leaves the clone untouched
	for _, op := range more {
		op.Apply(orig)
		orig.AppendOperation(op)
	}
	require.Equal(t, apply(append(base, more...)...), clone)
	require.Equal(t, apply(append(base, more...)...), orig)
}

// BenchmarkCompile compiles a committed bug of 1000 operations, mostly comments,
// with a title change every tenth.
func BenchmarkCompile(b *testing.B) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(b, err)
	require.NoError(b, rene.Commit(b.Context(), repo))
	unix := time.Now().Unix()

	bug, _, err := Create(rene, unix, "title 0", "message", nil, nil)
	require.NoError(b, err)
	for i := 1; i < 1000; i++ {
		if i%10 == 0 {
			bug.Append(NewSetTitleOp(rene, unix, fmt.Sprintf("title %d", i)))
		} else {
			bug.Append(NewAddCommentOp(rene, unix, fmt.Sprintf("comment %d", i), nil))
		}
	}
	require.NoError(b, bug.Commit(b.Context(), repo))

	for b.Loop() {
		bug.Compile()
	}
}
