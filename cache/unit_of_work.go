package cache

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/git-bug/git-bug/entity"
)

// UnitOfWork groups the changes of one action of a user, such as a request to the
// API or a screen of a terminal UI, over several entities, possibly of several
// repositories. Within a ctx carrying it, see StartUnitOfWork, the cache works on its
// views:
//   - resolving an entity, to change it, returns the same view every time, which
//     the unit of work holds from then on, and a new entity joins it
//   - the reads taking a ctx see its views: an entity it holds a view of is read
//     from that view, what it staged included, and the entities it created are
//     found like the others. This covers the state of an entity, see
//     RepoCacheBug.ResolveSnapshot, its excerpt, the entities a prefix matches,
//     and what is derived from them, such as RepoCacheBug.Ready. Reading an
//     entity doesn't add it to the unit of work.
//   - its views are committed together, by Commit, and nothing else commits:
//     committing a bug, a board or the config within it panics
//
// The reads without a ctx, such as SubCache.AllIds and RepoCacheBug.KnownLabels,
// only see the committed state. So does RepoCacheBug.Query, the search index only
// holding the committed state.
//
// Only bugs and boards take part: identities are resolved and committed as without
// a unit of work, and the config is resolved as without one.
//
// A unit of work lasts as long as one action: each of its views keeps in memory
// the loaded copy of its entity it was made from, which stops following the
// repository once the cache evicted it.
//
// It is safe for concurrent use. A nil *UnitOfWork is no unit of work: it holds no
// view, see withoutUnitOfWork.
type UnitOfWork struct {
	mu sync.Mutex
	// the views, per subcache then per entity: the same entity can be in several
	// repositories, each with its own view. Only join adds them, so the views of
	// a subcache are of its view type.
	views map[cacheMgmt]map[entity.Id]entityView
}

// unitOfWorkKey is the context key of the unit of work, a type of its own to not
// collide with any other key.
type unitOfWorkKey struct{}

// StartUnitOfWork returns a ctx carrying a new unit of work, and the unit of work, to
// commit. Only the code owning the action starts one: it panics if ctx carries one
// already, the changes of an action being committed once, by that code.
func StartUnitOfWork(ctx context.Context) (context.Context, *UnitOfWork) {
	if unitOfWorkOf(ctx) != nil {
		panic("a unit of work within another one")
	}
	u := &UnitOfWork{views: make(map[cacheMgmt]map[entity.Id]entityView)}
	return context.WithValue(ctx, unitOfWorkKey{}, u), u
}

// withoutUnitOfWork returns ctx without its unit of work, for what doesn't belong to
// the action: the work whose result every caller shares, and the changes to the
// repository itself.
func withoutUnitOfWork(ctx context.Context) context.Context {
	if unitOfWorkOf(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, unitOfWorkKey{}, (*UnitOfWork)(nil))
}

// unitOfWorkOf returns the unit of work that ctx carries, nil if none.
func unitOfWorkOf(ctx context.Context) *UnitOfWork {
	u, _ := ctx.Value(unitOfWorkKey{}).(*UnitOfWork)
	return u
}

// view returns the view of the entity id of sc that the unit of work holds, if
// any.
func (u *UnitOfWork) view[SharedT Shared, ExcerptT Excerpt, ViewT entityView](sc *SubCache[SharedT, ExcerptT, ViewT], id entity.Id) (ViewT, bool) {
	if u == nil {
		return *new(ViewT), false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	view, ok := u.views[sc][id]
	if !ok {
		return *new(ViewT), false
	}
	return view.(ViewT), true
}

// viewsOf returns the views of the entities of sc that the unit of work holds.
func (u *UnitOfWork) viewsOf[SharedT Shared, ExcerptT Excerpt, ViewT entityView](sc *SubCache[SharedT, ExcerptT, ViewT]) []ViewT {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	views := make([]ViewT, 0, len(u.views[sc]))
	for _, view := range u.views[sc] {
		views = append(views, view.(ViewT))
	}
	return views
}

// join has the unit of work hold view, the view of an entity of sc, unless it
// holds one for that entity already: the first view of an entity is the one of
// the unit of work. It returns that view: view itself without a unit of work.
func (u *UnitOfWork) join[SharedT Shared, ExcerptT Excerpt, ViewT entityView](sc *SubCache[SharedT, ExcerptT, ViewT], view ViewT) ViewT {
	if u == nil {
		return view
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if held, ok := u.views[sc][view.Id()]; ok {
		return held.(ViewT)
	}
	if u.views[sc] == nil {
		u.views[sc] = make(map[entity.Id]entityView)
	}
	u.views[sc][view.Id()] = view
	return view
}

// Commit commits the views holding staged operations. It stops at the first
// failure: the entities committed before stay committed, the others keep what they
// staged, for Commit to be called again. The views stay in the unit of work, to
// stage more on.
//
// The staging must be over when Commit is called: an operation staged or an
// entity created while it runs may be left to a later Commit.
func (u *UnitOfWork) Commit(ctx context.Context) error {
	ctx = withoutUnitOfWork(ctx)

	type held struct {
		typename string
		view     entityView
	}

	// the bugs first, so that another entity doesn't refer to a bug a failure
	// left out
	u.mu.Lock()
	var bugs, others []held
	for sc, views := range u.views {
		for _, view := range views {
			if _, ok := view.(*BugCache); ok {
				bugs = append(bugs, held{sc.Typename(), view})
			} else {
				others = append(others, held{sc.Typename(), view})
			}
		}
	}
	u.mu.Unlock()

	for _, h := range slices.Concat(bugs, others) {
		err := h.view.CommitAsNeeded(ctx)
		if err != nil {
			return fmt.Errorf("can't commit %s %s: %w", h.typename, h.view.Id().Human(), err)
		}
	}
	return nil
}
