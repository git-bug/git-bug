package bug

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag/dagtest"
	"github.com/git-bug/git-bug/repository"
)

func TestSetTitleSerialize(t *testing.T) {
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*SetTitleOperation, entity.Resolvers) {
		// as an older operation, recording the previous title
		op := NewSetTitleOp(author, unixTime, "title")
		op.DeprecatedWas = "was"
		return op, nil
	})
}

// The previous title comes from the ancestors of the operation, not from what an
// older operation recorded in was. A new one records nothing.
func TestSetTitleWas(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	require.NoError(t, rene.Commit(t.Context(), repo))
	unix := time.Now().Unix()

	recorded := func(title string) *SetTitleOperation {
		op := NewSetTitleOp(rene, unix, title)
		op.DeprecatedWas = "recorded"
		return op
	}
	b, _, err := Create(rene, unix, "first", "message", nil, nil)
	require.NoError(t, err)
	b.Append(NewSetTitleOp(rene, unix, "second"))
	require.NoError(t, b.Commit(t.Context(), repo))
	b.Append(NewAddCommentOp(rene, unix, "comment", nil))
	b.Append(recorded("third"))

	requireWas := func(snap *Snapshot) {
		t.Helper()
		var timeline, ops []string
		for _, item := range snap.Timeline {
			if item, ok := item.(*SetTitleTimelineItem); ok {
				timeline = append(timeline, item.Was)
			}
		}
		for _, op := range snap.Operations {
			if op, ok := op.(*SetTitleOperation); ok {
				ops = append(ops, op.Was())
			}
		}
		require.Equal(t, "third", snap.Title)
		require.Equal(t, []string{"first", "second"}, timeline)
		require.Equal(t, []string{"first", "second"}, ops)
	}

	// the last one is pending
	requireWas(b.Compile())

	require.NoError(t, b.Commit(t.Context(), repo))
	requireWas(b.Compile())

	read, err := Read(t.Context(), repo, b.Id())
	require.NoError(t, err)
	requireWas(read.Compile())
}
