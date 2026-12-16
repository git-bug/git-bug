// Package models contains the various GraphQL data models.
//
// A query can reach several repositories, through Query.repository. Each model
// carries the repository it comes from, so that the resolvers of its fields find
// what it refers to, such as the boards holding a bug, in that same repository.
package models

import (
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

type ConnectionInput struct {
	After  *string
	Before *string
	First  *int
	Last   *int
}

type Repository struct {
	// Name is the name of the repository in the MultiRepoCache, empty for an
	// unnamed one.
	Name string
	Repo *cache.RepoCache
}

// BugAssignee is an assignee of a bug: the id of the identity, and the repository
// of the bug, where it is resolved.
type BugAssignee struct {
	Repo *cache.RepoCache
	Id   entity.Id
}

// BugDependency is a dependency of a bug: the id of the bug depended on, and the
// repository of the bug, where it is resolved.
type BugDependency struct {
	Repo *cache.RepoCache
	Id   entity.Id
}

// GitRef is a wrapper around a RefMeta that includes the Repo,
// to keep the repo context in sub-resolvers.
type GitRef struct {
	Repo *cache.RepoCache
	repository.RefMeta
}

// GitCommitMeta is a wrapper around a CommitMeta that includes the Repo,
// to keep the repo context in sub-resolvers.
type GitCommitMeta struct {
	Repo *cache.RepoCache
	repository.CommitMeta
}

// GitTreeEntry wraps a TreeEntry with the repository context (Repo, Ref, Path)
// of the resolution to that tree. SiblingNames lists all entries in the same
// directory so that the first lastCommit resolver call walks history for the whole
// directory at once; subsequent sibling calls hit the cache.
type GitTreeEntry struct {
	Repo         *cache.RepoCache
	Ref          string
	Path         string
	SiblingNames []string
	repository.TreeEntry
}
