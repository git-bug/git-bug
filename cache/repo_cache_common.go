package cache

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

// BrowseRepo returns the underlying RepoBrowse implementation.
func (c *RepoCache) BrowseRepo() repository.RepoBrowse {
	return c.repo
}

// Config give access to the git configuration
func (c *RepoCache) Config() repository.Config {
	return c.repo.Config()
}

// Keyring give access to a user-wide storage for secrets
func (c *RepoCache) Keyring() repository.Keyring {
	return c.repo.Keyring()
}

// GetUserName returns the name the user has used to configure git
func (c *RepoCache) GetUserName() (string, error) {
	return c.repo.GetUserName()
}

// GetUserEmail returns the email address that the user has used to configure git.
func (c *RepoCache) GetUserEmail() (string, error) {
	return c.repo.GetUserEmail()
}

// GetCoreEditor returns the name of the editor that the user has used to configure git.
func (c *RepoCache) GetCoreEditor() (string, error) {
	return c.repo.GetCoreEditor()
}

// GetRemotes returns the configured remotes repositories.
func (c *RepoCache) GetRemotes() (map[string]string, error) {
	return c.repo.GetRemotes()
}

// LocalStorage return a billy.Filesystem giving access to $RepoPath/.git/git-bug
func (c *RepoCache) LocalStorage() repository.LocalStorage {
	return c.repo.LocalStorage()
}

// ReadData will attempt to read arbitrary data from the given hash
func (c *RepoCache) ReadData(ctx context.Context, hash repository.Hash) (io.ReadCloser, error) {
	return c.repo.ReadData(ctx, hash)
}

// StoreData will store arbitrary data and return the corresponding hash
func (c *RepoCache) StoreData(ctx context.Context, data []byte) (repository.Hash, error) {
	return c.repo.StoreData(ctx, data)
}

// Fetch retrieve updates from a remote
// This does not change the local entities
func (c *RepoCache) Fetch(ctx context.Context, remote string) (string, error) {
	prefixes := make([]string, len(c.subcaches))
	for i, subcache := range c.subcaches {
		prefixes[i] = subcache.GetNamespace()
	}

	// fetch everything at once, to have a single auth step if required.
	return c.repo.FetchRefs(ctx, remote, prefixes...)
}

// RemoveAll deletes all entities from the cache and the disk.
func (c *RepoCache) RemoveAll(ctx context.Context) error {
	// This is done sequentially on purpose: listing refs reads every loose ref
	// file, and on Windows a file can't be deleted while another goroutine has
	// it open.
	// The subcaches are in dependency order, so they are removed in reverse:
	// stopping halfway never leaves an entity whose dependencies are gone.
	for _, mgmt := range slices.Backward(c.subcaches) {
		if err := mgmt.RemoveAll(ctx); err != nil {
			return err
		}
	}
	return nil
}

// MergeAll will merge all the available remote entities
func (c *RepoCache) MergeAll(ctx context.Context, remote string) <-chan entity.MergeResult {
	out := make(chan entity.MergeResult)

	// the bugs are judged by the config: merged after it, they are built with it
	dependency := [][]cacheMgmt{
		{c.identities},
		{c.projectConfig},
		{c.bugs, c.boards},
	}

	// run MergeAll according to entities dependencies and merge the results
	go func() {
		defer close(out)

		for _, subcaches := range dependency {
			var wg sync.WaitGroup
			for _, subcache := range subcaches {
				wg.Add(1)
				go func(subcache cacheMgmt) {
					for res := range subcache.MergeAll(ctx, remote) {
						out <- res
					}
					wg.Done()
				}(subcache)
			}
			wg.Wait()
		}
	}()

	return out
}

// Push update a remote with the local changes
func (c *RepoCache) Push(ctx context.Context, remote string) (string, error) {
	prefixes := make([]string, len(c.subcaches))
	for i, subcache := range c.subcaches {
		prefixes[i] = subcache.GetNamespace()
	}

	// push everything at once, to have a single auth step if required
	return c.repo.PushRefs(ctx, remote, prefixes...)
}

// Pull will do a Fetch + MergeAll
// This function will return an error if a merge fail
func (c *RepoCache) Pull(ctx context.Context, remote string) error {
	_, err := c.Fetch(ctx, remote)
	if err != nil {
		return err
	}

	// MergeAll needs to be read to the end, so the first failure is kept for later
	var firstErr error
	for merge := range c.MergeAll(ctx, remote) {
		if firstErr != nil {
			continue
		}
		if merge.Err != nil {
			firstErr = merge.Err
		} else if merge.Status == entity.MergeStatusInvalid || merge.Status == entity.MergeStatusConflict {
			firstErr = fmt.Errorf("merge failure: %s", merge.Reason)
		}
	}

	return firstErr
}

func (c *RepoCache) SetUserIdentity(ctx context.Context, i *IdentityCache) error {
	c.muUserIdentity.Lock()
	defer c.muUserIdentity.Unlock()

	// Make sure that everything is fine
	if _, err := c.identities.Resolve(ctx, i.Id()); err != nil {
		if entity.IsErrNotFound(err) {
			panic("SetUserIdentity while the identity is not from the cache, something is wrong")
		}
		return err
	}

	err := identity.SetUserIdentity(c.repo, i.Identity)
	if err != nil {
		return err
	}

	c.userIdentityId = i.Id()

	return nil
}

func (c *RepoCache) ClearUserIdentity() error {
	c.muUserIdentity.Lock()
	defer c.muUserIdentity.Unlock()

	err := identity.ClearUserIdentity(c.repo)
	if err != nil {
		return err
	}

	c.userIdentityId = ""
	return nil
}

func (c *RepoCache) GetUserIdentity(ctx context.Context) (*IdentityCache, error) {
	c.muUserIdentity.RLock()
	if c.userIdentityId != "" {
		defer c.muUserIdentity.RUnlock()
		return c.identities.Resolve(ctx, c.userIdentityId)
	}
	c.muUserIdentity.RUnlock()

	c.muUserIdentity.Lock()
	defer c.muUserIdentity.Unlock()

	i, err := identity.GetUserIdentityId(c.repo)
	if err != nil {
		return nil, err
	}

	c.userIdentityId = i

	return c.identities.Resolve(ctx, i)
}

func (c *RepoCache) GetUserIdentityExcerpt(ctx context.Context) (*IdentityExcerpt, error) {
	c.muUserIdentity.RLock()
	if c.userIdentityId != "" {
		defer c.muUserIdentity.RUnlock()
		return c.identities.ResolveExcerpt(ctx, c.userIdentityId)
	}
	c.muUserIdentity.RUnlock()

	c.muUserIdentity.Lock()
	defer c.muUserIdentity.Unlock()

	i, err := identity.GetUserIdentityId(c.repo)
	if err != nil {
		return nil, err
	}

	c.userIdentityId = i

	return c.identities.ResolveExcerpt(ctx, i)
}

func (c *RepoCache) IsUserIdentitySet() (bool, error) {
	return identity.IsUserIdentitySet(c.repo)
}
