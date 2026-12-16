package cache

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entity"
)

// sortedBacklinks returns a copy of b, with the sources of each link sorted, to
// compare backlinks whatever the order of their sources.
func sortedBacklinks(b backlinks) backlinks {
	res := maps.Clone(b)
	for l, sources := range res {
		res[l] = slices.Sorted(slices.Values(sources))
	}
	return res
}

func TestSortLinks(t *testing.T) {
	t.Run("by relation, namespace and target, without duplicates", func(t *testing.T) {
		newLink := func(relation, namespace string, target entity.Id) link {
			return link{relation: relation, namespace: namespace, target: target}
		}
		a, b := newLink("dependency", "bugs", "a"), newLink("dependency", "bugs", "b")
		otherNamespace, otherRelation := newLink("dependency", "other", "a"), newLink("item", "bugs", "a")
		require.Equal(t,
			[]link{a, b, otherNamespace, otherRelation},
			sortLinks([]link{otherRelation, otherNamespace, b, a, b}))
	})
}

func TestBacklinks(t *testing.T) {
	newLink := func(relation string, target entity.Id) link {
		return link{relation: relation, namespace: "bugs", target: target}
	}
	a, b, c := newLink("dependency", "a"), newLink("dependency", "b"), newLink("dependency", "c")
	other := newLink("item", "a")

	t.Run("an entity added, then removed", func(t *testing.T) {
		bl := make(backlinks)
		bl.update("x", nil, []link{a, other})
		require.Equal(t, backlinks{a: {"x"}, other: {"x"}}, bl)

		bl.update("x", []link{a, other}, nil)
		require.Empty(t, bl)
	})

	t.Run("only the links that changed", func(t *testing.T) {
		bl := make(backlinks)
		bl.update("x", nil, []link{b, c})
		bl.update("y", nil, []link{c})

		// a added before b, b removed, c kept
		bl.update("x", []link{b, c}, []link{a, c})
		require.Equal(t, backlinks{a: {"x"}, c: {"x", "y"}}, sortedBacklinks(bl))

		// the same links again change nothing
		bl.update("x", []link{a, c}, []link{a, c})
		require.Equal(t, backlinks{a: {"x"}, c: {"x", "y"}}, sortedBacklinks(bl))

		bl.update("y", []link{c}, nil)
		require.Equal(t, backlinks{a: {"x"}, c: {"x"}}, bl)
	})

	t.Run("a link removed of which the entity isn't a source", func(t *testing.T) {
		bl := make(backlinks)
		bl.update("x", nil, []link{a})
		bl.update("y", []link{a}, nil)
		require.Equal(t, backlinks{a: {"x"}}, bl)
	})
}
