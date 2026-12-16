package cache

import (
	"cmp"
	"slices"

	"github.com/git-bug/git-bug/entity"
)

// link is a reference from an entity, its source, to another, its target, as the
// excerpt of the source gives it, see Excerpt.links. The target may be absent
// from the repository, or of a type this client doesn't know.
type link struct {
	// relation tells what the link means, such as a dependency. Each excerpt
	// type defines the relations of the links it gives.
	relation string
	// namespace is the namespace of the target.
	namespace string
	// target is the id of the target.
	target entity.Id
}

// compareLinks is the order of the links of an excerpt, see sortLinks.
func compareLinks(a, b link) int {
	return cmp.Or(
		cmp.Compare(a.relation, b.relation),
		cmp.Compare(a.namespace, b.namespace),
		cmp.Compare(a.target, b.target),
	)
}

// sortLinks sorts links by compareLinks and drops the duplicates, in place. An
// excerpt gives its links in that order, for backlinks.update to compare two
// sets of links in a single pass.
func sortLinks(links []link) []link {
	slices.SortFunc(links, compareLinks)
	return slices.Compact(links)
}

// backlinks is the reverse of the links of the entities of a subcache: for each
// link, its sources, in no particular order. It finds the entities linking to
// another without going through all of them.
type backlinks map[link][]entity.Id

// update changes the links of the entity source from previous to current, both
// sorted by sortLinks. Only the links that differ are changed, so an excerpt
// rebuilt with the same links changes nothing. An entity is added with no
// previous links, and removed with no current ones.
func (b backlinks) update(source entity.Id, previous, current []link) {
	i, j := 0, 0
	for i < len(previous) && j < len(current) {
		switch c := compareLinks(previous[i], current[j]); {
		case c < 0:
			b.remove(source, previous[i])
			i++
		case c > 0:
			b.add(source, current[j])
			j++
		default:
			i++
			j++
		}
	}
	for _, l := range previous[i:] {
		b.remove(source, l)
	}
	for _, l := range current[j:] {
		b.add(source, l)
	}
}

func (b backlinks) add(source entity.Id, l link) {
	b[l] = append(b[l], source)
}

// remove removes source from the sources of l, dropping l once it has none.
func (b backlinks) remove(source entity.Id, l link) {
	sources := slices.DeleteFunc(b[l], func(id entity.Id) bool { return id == source })
	if len(sources) == 0 {
		delete(b, l)
		return
	}
	b[l] = sources
}
