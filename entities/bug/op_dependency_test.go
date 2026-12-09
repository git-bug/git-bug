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

func TestDependencySerialize(t *testing.T) {
	dependency := entity.DeriveId([]byte("dependency"))

	t.Run("add", func(t *testing.T) {
		dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*AddDependencyOperation, entity.Resolvers) {
			return NewAddDependencyOp(author, unixTime, dependency), nil
		})
	})
	t.Run("remove", func(t *testing.T) {
		dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*RemoveDependencyOperation, entity.Resolvers) {
			return NewRemoveDependencyOp(author, unixTime, dependency), nil
		})
	})
}

// The stored form of the operations, as in the examples of testdata/bug.json in
// the spec: it can't change once bugs hold them.
func TestDependencyFormat(t *testing.T) {
	const dependency = entity.Id("33dcef3638da84aec74b85583fdfbac9b416897ae0f144ab6948b6bef9785b5e")

	t.Run("add", func(t *testing.T) {
		raw := `{"type":10,"timestamp":1609495200,"nonce":"LLLLLLLLLLLLLLLLLLLLLLLLLLLL","dependency":"33dcef3638da84aec74b85583fdfbac9b416897ae0f144ab6948b6bef9785b5e"}`
		op, err := operationUnmarshaler(t.Context(), []byte(raw), nil)
		require.NoError(t, err)
		require.IsType(t, &AddDependencyOperation{}, op)
		require.Equal(t, dependency, op.(*AddDependencyOperation).Dependency)

		written, err := json.Marshal(op)
		require.NoError(t, err)
		require.JSONEq(t, raw, string(written))
	})
	t.Run("remove", func(t *testing.T) {
		raw := `{"type":11,"timestamp":1609498800,"nonce":"OOOOOOOOOOOOOOOOOOOOOOOOOOOO","dependency":"33dcef3638da84aec74b85583fdfbac9b416897ae0f144ab6948b6bef9785b5e"}`
		op, err := operationUnmarshaler(t.Context(), []byte(raw), nil)
		require.NoError(t, err)
		require.IsType(t, &RemoveDependencyOperation{}, op)
		require.Equal(t, dependency, op.(*RemoveDependencyOperation).Dependency)

		written, err := json.Marshal(op)
		require.NoError(t, err)
		require.JSONEq(t, raw, string(written))
	})
}

func TestDependencyApply(t *testing.T) {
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

	t.Run("sorted", func(t *testing.T) {
		snap := apply(
			NewAddDependencyOp(isaac, unix, c),
			NewAddDependencyOp(isaac, unix, a),
			NewAddDependencyOp(isaac, unix, b),
		)
		require.Equal(t, []entity.Id{a, b, c}, snap.Dependencies)
		require.True(t, snap.HasDependency(b))

		NewRemoveDependencyOp(isaac, unix, b).Apply(snap)
		require.Equal(t, []entity.Id{a, c}, snap.Dependencies)
		require.False(t, snap.HasDependency(b))
	})

	// two people may make the same change at once
	t.Run("repeated", func(t *testing.T) {
		snap := apply(NewAddDependencyOp(rene, unix, a), NewAddDependencyOp(isaac, unix, a))
		require.Equal(t, []entity.Id{a}, snap.Dependencies)

		NewRemoveDependencyOp(rene, unix, a).Apply(snap)
		NewRemoveDependencyOp(isaac, unix, a).Apply(snap)
		require.Empty(t, snap.Dependencies)
	})

	t.Run("the last operation wins", func(t *testing.T) {
		add, remove := NewAddDependencyOp(rene, unix, a), NewRemoveDependencyOp(isaac, unix, a)
		require.Empty(t, apply(add, remove).Dependencies)
		require.Equal(t, []entity.Id{a}, apply(remove, add).Dependencies)
	})

	t.Run("on itself, no effect", func(t *testing.T) {
		require.Equal(t, apply(), apply(NewAddDependencyOp(isaac, unix, create.Id())))
	})

	t.Run("timeline and actors", func(t *testing.T) {
		add, remove := NewAddDependencyOp(isaac, unix, a), NewRemoveDependencyOp(isaac, unix, a)
		snap := apply(add, remove)

		require.Len(t, snap.Timeline, 3)
		added := snap.Timeline[1].(*AddDependencyTimelineItem)
		require.Equal(t, entity.CombineIds(snap.Id(), add.Id()), added.CombinedId())
		require.Equal(t, a, added.Dependency)
		removed := snap.Timeline[2].(*RemoveDependencyTimelineItem)
		require.Equal(t, entity.CombineIds(snap.Id(), remove.Id()), removed.CombinedId())
		require.Equal(t, a, removed.Dependency)

		require.True(t, snap.HasActor(isaac.Id()))
		require.False(t, snap.HasParticipant(isaac.Id()))
	})
}

func TestChangeDependencies(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	unix := time.Now().Unix()

	// not a bug of the repository
	absent := entity.DeriveId([]byte("absent"))

	// newBug returns a bug with the given dependencies
	newBug := func(t *testing.T, dependencies ...entity.Id) *Bug {
		t.Helper()
		b, _, err := Create(rene, unix, "title", "message", nil, nil)
		require.NoError(t, err)
		for _, id := range dependencies {
			b.Append(NewAddDependencyOp(rene, unix, id))
		}
		return b
	}

	// requireRefused checks that a change failed, without an operation
	requireRefused := func(t *testing.T, b *Bug, change func(b *Bug) error) {
		t.Helper()
		before := len(b.Operations())
		require.Error(t, change(b))
		require.Len(t, b.Operations(), before)
	}
	add := func(id entity.Id) func(b *Bug) error {
		return func(b *Bug) error { _, err := AddDependency(b, rene, unix, id, nil); return err }
	}
	remove := func(id entity.Id) func(b *Bug) error {
		return func(b *Bug) error { _, err := RemoveDependency(b, rene, unix, id, nil); return err }
	}

	t.Run("refused", func(t *testing.T) {
		b := newBug(t)
		requireRefused(t, b, add("invalid"))
		requireRefused(t, b, add(b.Id()))
		requireRefused(t, b, remove("invalid"))
		requireRefused(t, b, remove(absent))
	})

	t.Run("added once", func(t *testing.T) {
		b := newBug(t)
		op, err := AddDependency(b, rene, unix, absent, map[string]string{"key": "value"})
		require.NoError(t, err)
		value, ok := op.GetMetadata("key")
		require.True(t, ok)
		require.Equal(t, "value", value)
		require.Equal(t, []entity.Id{absent}, b.Compile().Dependencies)

		requireRefused(t, b, add(absent))
	})

	t.Run("removed once", func(t *testing.T) {
		b := newBug(t, absent)
		op, err := RemoveDependency(b, rene, unix, absent, map[string]string{"key": "value"})
		require.NoError(t, err)
		value, ok := op.GetMetadata("key")
		require.True(t, ok)
		require.Equal(t, "value", value)
		require.Empty(t, b.Compile().Dependencies)

		requireRefused(t, b, remove(absent))
	})
}
