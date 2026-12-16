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

func TestDependencyChangeSerialize(t *testing.T) {
	added, removed := entity.DeriveId([]byte("added")), entity.DeriveId([]byte("removed"))

	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*DependencyChangeOperation, entity.Resolvers) {
		return NewDependencyChangeOp(author, unixTime, []entity.Id{added}, []entity.Id{removed}), nil
	})
}

// The stored form of the operation, as in the examples of bug.md and
// testdata/bug.json in the spec: it can't change once bugs hold them.
func TestDependencyChangeFormat(t *testing.T) {
	const (
		first  = entity.Id("c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2")
		second = entity.Id("33dcef3638da84aec74b85583fdfbac9b416897ae0f144ab6948b6bef9785b5e")
	)

	cases := []struct {
		name           string
		raw            string
		added, removed []entity.Id
	}{
		{
			"added",
			`{"type":10,"timestamp":1609495200,"nonce":"LLLLLLLLLLLLLLLLLLLLLLLLLLLL","added":["33dcef3638da84aec74b85583fdfbac9b416897ae0f144ab6948b6bef9785b5e"]}`,
			[]entity.Id{second}, nil,
		},
		{
			"removed",
			`{"type":10,"timestamp":1609498800,"nonce":"OOOOOOOOOOOOOOOOOOOOOOOOOOOO","removed":["33dcef3638da84aec74b85583fdfbac9b416897ae0f144ab6948b6bef9785b5e"]}`,
			nil, []entity.Id{second},
		},
		{
			"both",
			`{"type":10,"timestamp":1609484400,"nonce":"iUy8tA1rP7qOdZbW5XeIcNAAAAA=","added":["c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2"],"removed":["33dcef3638da84aec74b85583fdfbac9b416897ae0f144ab6948b6bef9785b5e"]}`,
			[]entity.Id{first}, []entity.Id{second},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			op, err := operationUnmarshaler(t.Context(), []byte(c.raw), nil)
			require.NoError(t, err)
			require.IsType(t, &DependencyChangeOperation{}, op)
			require.Equal(t, c.added, op.(*DependencyChangeOperation).Added)
			require.Equal(t, c.removed, op.(*DependencyChangeOperation).Removed)

			written, err := json.Marshal(op)
			require.NoError(t, err)
			require.JSONEq(t, c.raw, string(written))
		})
	}
}

func TestDependencyChangeApply(t *testing.T) {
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
	depend := func(author identity.Interface, ids ...entity.Id) Operation {
		return NewDependencyChangeOp(author, unix, ids, nil)
	}
	undepend := func(author identity.Interface, ids ...entity.Id) Operation {
		return NewDependencyChangeOp(author, unix, nil, ids)
	}

	t.Run("sorted", func(t *testing.T) {
		snap := apply(depend(isaac, c, a, b))
		require.Equal(t, []entity.Id{a, b, c}, snap.Dependencies)
		require.True(t, snap.HasDependency(b))

		undepend(isaac, b).Apply(snap)
		require.Equal(t, []entity.Id{a, c}, snap.Dependencies)
		require.False(t, snap.HasDependency(b))
	})

	// two people may make the same change at once
	t.Run("repeated", func(t *testing.T) {
		snap := apply(depend(rene, a), depend(isaac, a, a))
		require.Equal(t, []entity.Id{a}, snap.Dependencies)

		undepend(rene, a).Apply(snap)
		undepend(isaac, a).Apply(snap)
		require.Empty(t, snap.Dependencies)
	})

	t.Run("the last operation wins", func(t *testing.T) {
		add, remove := depend(rene, a), undepend(isaac, a)
		require.Empty(t, apply(add, remove).Dependencies)
		require.Equal(t, []entity.Id{a}, apply(remove, add).Dependencies)
	})

	t.Run("in both lists, removed", func(t *testing.T) {
		require.Empty(t, apply(NewDependencyChangeOp(isaac, unix, []entity.Id{a}, []entity.Id{a})).Dependencies)
		require.Empty(t, apply(depend(isaac, a), NewDependencyChangeOp(isaac, unix, []entity.Id{a}, []entity.Id{a})).Dependencies)
	})

	t.Run("on itself", func(t *testing.T) {
		// left out
		op := depend(isaac, create.Id(), a)
		snap := apply(op)
		require.Equal(t, []entity.Id{a}, snap.Dependencies)
		require.Equal(t, []entity.Id{a}, snap.Timeline[1].(*DependencyChangeTimelineItem).Added)

		// and alone, no effect
		require.Equal(t, apply(), apply(depend(isaac, create.Id())))
	})

	t.Run("timeline and actors", func(t *testing.T) {
		op := NewDependencyChangeOp(isaac, unix, []entity.Id{a, b}, []entity.Id{c})
		snap := apply(op)

		require.Len(t, snap.Timeline, 2)
		item := snap.Timeline[1].(*DependencyChangeTimelineItem)
		require.Equal(t, entity.CombineIds(snap.Id(), op.Id()), item.CombinedId())
		require.Equal(t, []entity.Id{a, b}, item.Added)
		require.Equal(t, []entity.Id{c}, item.Removed)

		require.True(t, snap.HasActor(isaac.Id()))
		require.False(t, snap.HasParticipant(isaac.Id()))
	})
}

func TestChangeDependencies(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)
	unix := time.Now().Unix()

	// bugs that are not in the repository
	absent, other := entity.DeriveId([]byte("absent")), entity.DeriveId([]byte("other"))

	// newBug returns a bug with the given dependencies
	newBug := func(t *testing.T, dependencies ...entity.Id) *Bug {
		t.Helper()
		b, _, err := Create(rene, unix, "title", "message", nil, nil)
		require.NoError(t, err)
		if len(dependencies) > 0 {
			b.Append(NewDependencyChangeOp(rene, unix, dependencies, nil))
		}
		return b
	}

	// requireRefused checks that a change failed, without an operation
	requireRefused := func(t *testing.T, b *Bug, add, remove []entity.Id) {
		t.Helper()
		before := len(b.Operations())
		_, op, err := ChangeDependencies(b, rene, unix, add, remove, nil)
		require.Error(t, err)
		require.Nil(t, op)
		require.Len(t, b.Operations(), before)
	}

	// requireUnchanged checks that a change succeeded with the given results,
	// without an operation
	requireUnchanged := func(t *testing.T, b *Bug, add, remove []entity.Id, want []DependencyChangeResult) {
		t.Helper()
		before := len(b.Operations())
		results, op, err := ChangeDependencies(b, rene, unix, add, remove, nil)
		require.NoError(t, err)
		require.Equal(t, want, results)
		require.Nil(t, op)
		require.Len(t, b.Operations(), before)
	}

	t.Run("an invalid id, refused", func(t *testing.T) {
		b := newBug(t)
		requireRefused(t, b, []entity.Id{absent, "invalid"}, nil)
		requireRefused(t, b, []entity.Id{absent}, []entity.Id{""})
	})

	t.Run("nothing to change", func(t *testing.T) {
		b := newBug(t)
		requireUnchanged(t, b, nil, nil, nil)
		requireUnchanged(t, b, []entity.Id{b.Id()}, []entity.Id{absent}, []DependencyChangeResult{
			{Dependency: b.Id(), Status: DependencyChangeSelf},
			{Dependency: absent, Status: DependencyChangeNotSet},
		})
	})

	t.Run("added", func(t *testing.T) {
		b := newBug(t)
		results, op, err := ChangeDependencies(b, rene, unix, []entity.Id{absent, b.Id(), other, absent}, nil, map[string]string{"key": "value"})
		require.NoError(t, err)
		require.Equal(t, []DependencyChangeResult{
			{Dependency: absent, Status: DependencyChangeAdded},
			{Dependency: b.Id(), Status: DependencyChangeSelf},
			{Dependency: other, Status: DependencyChangeAdded},
			{Dependency: absent, Status: DependencyChangeDuplicateInOp},
		}, results)
		require.Equal(t, []entity.Id{absent, other}, op.Added)
		value, ok := op.GetMetadata("key")
		require.True(t, ok)
		require.Equal(t, "value", value)
		require.True(t, b.Compile().HasDependency(absent))
		require.True(t, b.Compile().HasDependency(other))

		requireUnchanged(t, b, []entity.Id{absent}, nil, []DependencyChangeResult{
			{Dependency: absent, Status: DependencyChangeAlreadySet},
		})
	})

	t.Run("only what changes", func(t *testing.T) {
		b := newBug(t, absent, other)
		results, op, err := ChangeDependencies(b, rene, unix, []entity.Id{other}, []entity.Id{absent, absent}, nil)
		require.NoError(t, err)
		require.Equal(t, []DependencyChangeResult{
			{Dependency: other, Status: DependencyChangeAlreadySet},
			{Dependency: absent, Status: DependencyChangeRemoved},
			{Dependency: absent, Status: DependencyChangeDuplicateInOp},
		}, results)
		require.Empty(t, op.Added)
		require.Equal(t, []entity.Id{absent}, op.Removed)
		require.Equal(t, []entity.Id{other}, b.Compile().Dependencies)

		requireUnchanged(t, b, nil, []entity.Id{absent}, []DependencyChangeResult{
			{Dependency: absent, Status: DependencyChangeNotSet},
		})
	})

	t.Run("in both lists, not a dependency after", func(t *testing.T) {
		b := newBug(t, absent)
		both := []entity.Id{absent, other}
		results, op, err := ChangeDependencies(b, rene, unix, both, both, nil)
		require.NoError(t, err)
		require.Equal(t, []DependencyChangeResult{
			{Dependency: absent, Status: DependencyChangeAlreadySet},
			{Dependency: other, Status: DependencyChangeDuplicateInOp},
			{Dependency: absent, Status: DependencyChangeRemoved},
			{Dependency: other, Status: DependencyChangeNotSet},
		}, results)
		require.Empty(t, op.Added)
		require.Equal(t, []entity.Id{absent}, op.Removed)
		require.Empty(t, b.Compile().Dependencies)

		requireUnchanged(t, b, []entity.Id{other}, []entity.Id{other}, []DependencyChangeResult{
			{Dependency: other, Status: DependencyChangeDuplicateInOp},
			{Dependency: other, Status: DependencyChangeNotSet},
		})
	})
}
