package dag

import (
	"context"
	"errors"

	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/lamport"
)

// The clocks of a namespace order its entities, so a time they hand out has to
// be above every time those entities already hold. A clock that is missing or
// corrupted can't be trusted for that, and is rebuilt from the entities
// themselves before it issues anything.
//
// Reading an entity witnesses its times, but only into a clock that is already
// usable: raising a missing clock from a single entity would only make it look
// complete. A clock can still be stale after another process pushed entities
// into the repository, and that's fine: those are concurrent with anything
// issued here until they are read, at which point they are witnessed.

// EnsureClocks makes sure that the clocks of a definition are usable, and
// rebuilds them from the entities of its namespace if not.
//
// Entities rebuild their clocks on their own when they need a time, so this is
// for callers that need all the clocks right before anything is written: a
// fresh clone has none, and an identity records every clock in each of its
// versions.
func EnsureClocks(ctx context.Context, def Definition, repo repository.Repo) error {
	for _, name := range []string{def.creationClock(), def.editClock()} {
		usable, err := clockUsable(repo, name)
		if err != nil {
			return err
		}
		if !usable {
			return rebuildClocks(ctx, def, repo)
		}
	}
	return nil
}

// clockUsable tells whether a clock exists and can issue times.
func clockUsable(repo repository.Repo, name string) (bool, error) {
	clock, err := repo.GetClock(name)
	if errors.Is(err, lamport.ErrClockNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	_, err = clock.Time()
	if unusableClock(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return true, nil
}

// unusableClock tells whether an error from a clock means that it has to be
// rebuilt: it's missing, or it's corrupted.
func unusableClock(err error) bool {
	return errors.Is(err, lamport.ErrClockNotExist) || errors.Is(err, lamport.ErrClockCorrupt)
}

// witnessClock witnesses a time read from an entity. A clock that isn't usable
// is left alone: raising it from this one entity would only make it look
// complete, that's for rebuildClocks to do, from all of them.
func witnessClock(repo repository.Repo, name string, time lamport.Time) error {
	err := repo.Witness(name, time)
	if unusableClock(err) {
		return nil
	}
	return err
}

// witnessEntityClocks witnesses the times of an entity into the clocks of its definition,
// see witnessClock.
func witnessEntityClocks(def Definition, repo repository.Repo, createTime, editTime lamport.Time) error {
	if err := witnessClock(repo, def.creationClock(), createTime); err != nil {
		return err
	}
	return witnessClock(repo, def.editClock(), editTime)
}

// incrementClock returns the next time of the clock with this name, one of the
// definition's, rebuilding the clocks first if it isn't usable.
func incrementClock(ctx context.Context, def Definition, repo repository.Repo, name string) (lamport.Time, error) {
	time, err := repo.Increment(name)
	if !unusableClock(err) {
		return time, err
	}

	err = rebuildClocks(ctx, def, repo)
	if err != nil {
		return 0, err
	}

	return repo.Increment(name)
}

// rebuildClocks creates the clocks of a definition again, from every entity of
// its namespace. The entities are only scanned, not checked: see
// readClockNoCheck.
func rebuildClocks(ctx context.Context, def Definition, repo repository.Repo) error {
	createTime, editTime, err := readAllClocksNoCheck(ctx, def, repo)
	if err != nil {
		return err
	}

	err = rebuildClock(repo, def.creationClock(), createTime)
	if err != nil {
		return err
	}

	return rebuildClock(repo, def.editClock(), editTime)
}

// rebuildClock creates a clock at a time found by scanning every entity, or
// raises the existing one to it. Another process can be rebuilding the same
// clock: whichever creates it, the other's witness brings it to the highest of
// the two.
func rebuildClock(repo repository.Repo, name string, time lamport.Time) error {
	// with no entity to witness, a clock starts from the beginning
	time = max(time, 1)

	clock, err := repo.GetOrCreateClock(name, time)
	if err != nil {
		return err
	}

	return clock.Witness(time)
}

// maxClockJump bounds how far a time read goes above the ones before it: the edit
// time of a commit above the ones of its parents, and the times of a root or a
// merge commit taken in above the local clocks, see readSince. A remote can't push
// the clocks toward their limit faster than that.
const maxClockJump = 1_000_000

// readLocalClocks returns the times of the clocks of a definition, which must be
// usable, see EnsureClocks.
func readLocalClocks(def Definition, repo repository.Repo) (createTime, editTime lamport.Time, err error) {
	createTime, err = clockTime(repo, def.creationClock())
	if err != nil {
		return 0, 0, err
	}
	editTime, err = clockTime(repo, def.editClock())
	if err != nil {
		return 0, 0, err
	}
	return createTime, editTime, nil
}

// clockTime returns the time of a clock of the repository.
func clockTime(repo repository.Repo, name string) (lamport.Time, error) {
	clock, err := repo.GetClock(name)
	if err != nil {
		return 0, err
	}
	return clock.Time()
}
