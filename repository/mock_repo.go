package repository

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/99designs/keyring"
	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/git-bug/gitconfig"
	"github.com/go-git/go-billy/v5/memfs"

	"github.com/git-bug/git-bug/util/lamport"
)

var _ Repo = &mockRepo{}

// mockRepo defines an instance of Repo that can be used for testing.
type mockRepo struct {
	*ComposedRepo
	*mockRepoTest
}

func NewMockRepo() *mockRepo {
	data := newMockRepoDataBrowse()
	return &mockRepo{
		ComposedRepo: &ComposedRepo{
			RepoConfig:  NewRepoConfig(newMockConfig()),
			RepoKeyring: NewMockRepoKeyring(),
			RepoStorage: NewRepoStorage(billyLocalStorage{Filesystem: NewLockedFilesystem(memfs.New())}),
			RepoIndex:   NewSqliteIndex(":memory:"),
			RepoData:    data,
			RepoBrowse:  data,
			RepoClock:   NewMockRepoClock(),
		},
		mockRepoTest: NewMockRepoTest(data),
	}
}

// newMockConfig returns an in-memory configuration with a user, an editor and
// a remote set.
func newMockConfig() Config {
	config := &memConfig{}
	err := config.Update(func(f *gitconfig.File) error {
		return errors.Join(
			f.Set("user.name", "René Descartes"),
			f.Set("user.email", "user@example.com"),
			f.Set("core.editor", "vi"),
			f.Set("remote.origin.url", "git://github.com/git-bug/git-bug"),
		)
	})
	if err != nil {
		panic(err)
	}
	return config
}

func NewMockRepoKeyring() RepoKeyring {
	return NewRepoKeyring(keyring.NewArrayKeyring(nil))
}

var _ RepoData = &mockRepoDataBrowse{}

type commit struct {
	treeHash Hash
	parents  []Hash
	sig      string
	date     time.Time
	message  string
}

// mockRepoDataBrowse keeps everything in maps, guarded by mu: it is safe for
// concurrent use, as a cache syncing in the background requires. Each public
// method touching the maps holds mu, which also makes UpdateRef atomic, as
// RepoData requires; StoreCommit only delegates to such methods, and the
// private helpers run under the caller's lock.
type mockRepoDataBrowse struct {
	mu sync.Mutex

	blobs   map[Hash][]byte
	trees   map[Hash]string
	commits map[Hash]commit
	refs    map[string]Hash
}

func newMockRepoDataBrowse() *mockRepoDataBrowse {
	return &mockRepoDataBrowse{
		blobs:   make(map[Hash][]byte),
		trees:   make(map[Hash]string),
		commits: make(map[Hash]commit),
		refs:    make(map[string]Hash),
	}
}

func (r *mockRepoDataBrowse) StoreData(ctx context.Context, data []byte) (Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return "", err
	}

	// hashed as git does, for a blob to have the same hash as in a git repository,
	// such as the empty blob of the entities
	rawHash := sha1.Sum(append(fmt.Appendf(nil, "blob %d\x00", len(data)), data...))
	hash := Hash(fmt.Sprintf("%x", rawHash))
	r.blobs[hash] = data
	return hash, nil
}

func (r *mockRepoDataBrowse) ReadData(ctx context.Context, hash Hash) (io.ReadCloser, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	data, ok := r.blobs[hash]
	if !ok {
		return nil, ErrNotFound
	}

	return io.NopCloser(bytes.NewReader(data)), nil
}

func (r *mockRepoDataBrowse) StoreTree(ctx context.Context, entries []TreeEntry) (Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return "", err
	}

	buffer := prepareTreeEntries(entries)
	rawHash := sha1.Sum(buffer.Bytes())
	hash := Hash(fmt.Sprintf("%x", rawHash))
	r.trees[hash] = buffer.String()

	return hash, nil
}

func (r *mockRepoDataBrowse) ReadTree(ctx context.Context, hash Hash) ([]TreeEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var data string

	data, ok := r.trees[hash]

	if !ok {
		// Git will understand a commit hash to reach a tree
		commit, ok := r.commits[hash]

		if !ok {
			return nil, ErrNotFound
		}

		data, ok = r.trees[commit.treeHash]

		if !ok {
			return nil, ErrNotFound
		}
	}

	return readTreeEntries(data)
}

func (r *mockRepoDataBrowse) StoreCommit(ctx context.Context, treeHash Hash, parents ...Hash) (Hash, error) {
	return r.StoreSignedCommit(ctx, treeHash, nil, parents...)
}

func (r *mockRepoDataBrowse) StoreSignedCommit(ctx context.Context, treeHash Hash, signKey *openpgp.Entity, parents ...Hash) (Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return "", err
	}

	hasher := sha1.New()
	hasher.Write([]byte(treeHash))
	for _, parent := range parents {
		hasher.Write([]byte(parent))
	}
	rawHash := hasher.Sum(nil)
	hash := Hash(fmt.Sprintf("%x", rawHash))
	c := commit{
		treeHash: treeHash,
		parents:  parents,
		date:     time.Now(),
	}
	if signKey != nil {
		// unlike go-git, we only sign the tree hash for simplicity instead of all the fields (parents ...)
		var sig bytes.Buffer
		if err := openpgp.DetachSign(&sig, signKey, strings.NewReader(string(treeHash)), nil); err != nil {
			return "", err
		}
		c.sig = sig.String()
	}
	r.commits[hash] = c
	return hash, nil
}

func (r *mockRepoDataBrowse) ReadCommit(ctx context.Context, hash Hash) (Commit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return Commit{}, err
	}

	c, ok := r.commits[hash]
	if !ok {
		return Commit{}, ErrNotFound
	}

	result := Commit{
		Hash:     hash,
		Parents:  c.parents,
		TreeHash: c.treeHash,
	}

	if c.sig != "" {
		// Note: this is actually incorrect as the signed data should be the full commit (+comment, +date ...)
		// but only the tree hash work for our purpose here.
		result.SignedData = strings.NewReader(string(c.treeHash))
		result.Signature = strings.NewReader(c.sig)
	}

	return result, nil
}

func (r *mockRepoDataBrowse) ListRefs(ctx context.Context, namespace string) (map[string]Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return r.listRefs(refPrefix(namespace)), nil
}

func (r *mockRepoDataBrowse) ResolveRef(ctx context.Context, namespace string, key string) (Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return "", err
	}

	return r.lookupRef(refPrefix(namespace) + key)
}

func (r *mockRepoDataBrowse) UpdateRef(ctx context.Context, namespace string, key string, old Hash, commit Hash) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	ref := refPrefix(namespace) + key
	if r.refs[ref] != old {
		return fmt.Errorf("%w: %s", ErrRefChanged, ref)
	}
	r.refs[ref] = commit
	return nil
}

func (r *mockRepoDataBrowse) RemoveRef(ctx context.Context, namespace string, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	delete(r.refs, refPrefix(namespace)+key)
	return nil
}

func (r *mockRepoDataBrowse) ListTrackingRefs(ctx context.Context, remote string, namespace string) (map[string]Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return r.listRefs(trackingRefPrefix(remote, namespace)), nil
}

func (r *mockRepoDataBrowse) ResolveTrackingRef(ctx context.Context, remote string, namespace string, key string) (Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return "", err
	}

	return r.lookupRef(trackingRefPrefix(remote, namespace) + key)
}

func (r *mockRepoDataBrowse) RemoveTrackingRef(ctx context.Context, remote string, namespace string, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	delete(r.refs, trackingRefPrefix(remote, namespace)+key)
	return nil
}

func (r *mockRepoDataBrowse) listRefs(prefix string) map[string]Hash {
	refs := make(map[string]Hash)
	for ref, hash := range r.refs {
		if key, ok := strings.CutPrefix(ref, prefix); ok {
			refs[key] = hash
		}
	}
	return refs
}

func (r *mockRepoDataBrowse) lookupRef(name string) (Hash, error) {
	h, ok := r.refs[name]
	if !ok {
		return "", ErrNotFound
	}
	return h, nil
}

// resolveRev resolves a rev matching the RepoBrowse contract:
// refs/heads/<rev>, refs/tags/<rev>, full ref name, raw commit hash.
func (r *mockRepoDataBrowse) resolveRev(rev string) (Hash, error) {
	for _, candidate := range []string{"refs/heads/" + rev, "refs/tags/" + rev, rev} {
		if h, ok := r.refs[candidate]; ok {
			return h, nil
		}
	}
	if _, ok := r.commits[Hash(rev)]; ok {
		return Hash(rev), nil
	}
	return "", ErrNotFound
}

// treeEntriesAtHash parses the entries of the tree stored under hash.
func (r *mockRepoDataBrowse) treeEntriesAtHash(hash Hash) ([]TreeEntry, error) {
	data, ok := r.trees[hash]
	if !ok {
		return nil, ErrNotFound
	}
	return readTreeEntries(data)
}

// treeEntriesAt returns the directory entries at path inside the tree rooted at
// treeHash. path="" returns root entries. Returns ErrNotFound if path doesn't
// exist or resolves to a blob rather than a tree.
func (r *mockRepoDataBrowse) treeEntriesAt(treeHash Hash, path string) ([]TreeEntry, error) {
	path = strings.Trim(path, "/")
	if path == "" {
		return r.treeEntriesAtHash(treeHash)
	}
	seg, rest, _ := strings.Cut(path, "/")
	entries, err := r.treeEntriesAtHash(treeHash)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Name != seg || e.ObjectType != Tree {
			continue
		}
		if rest == "" {
			return r.treeEntriesAtHash(e.Hash)
		}
		return r.treeEntriesAt(e.Hash, rest)
	}
	return nil, ErrNotFound
}

// blobHashAt walks the tree to find the blob hash for the file at path.
func (r *mockRepoDataBrowse) blobHashAt(treeHash Hash, path string) (Hash, error) {
	path = strings.Trim(path, "/")
	seg, rest, hasRest := strings.Cut(path, "/")
	entries, err := r.treeEntriesAtHash(treeHash)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.Name != seg {
			continue
		}
		if !hasRest {
			return e.Hash, nil
		}
		if e.ObjectType != Tree {
			return "", ErrNotFound
		}
		return r.blobHashAt(e.Hash, rest)
	}
	return "", ErrNotFound
}

// diffTrees returns the changed files between two trees, recursing into
// sub-trees. fromHash=="" means an empty (non-existent) tree.
func (r *mockRepoDataBrowse) diffTrees(fromHash, toHash Hash, prefix string) []ChangedFile {
	var fromEntries, toEntries []TreeEntry
	if fromHash != "" {
		fromEntries, _ = r.treeEntriesAtHash(fromHash)
	}
	if toHash != "" {
		toEntries, _ = r.treeEntriesAtHash(toHash)
	}

	fromMap := make(map[string]TreeEntry, len(fromEntries))
	for _, e := range fromEntries {
		fromMap[e.Name] = e
	}
	toMap := make(map[string]TreeEntry, len(toEntries))
	for _, e := range toEntries {
		toMap[e.Name] = e
	}

	var result []ChangedFile
	for _, e := range toEntries {
		path := prefix + e.Name
		f, existed := fromMap[e.Name]
		if e.ObjectType == Tree {
			var sub Hash
			if existed {
				sub = f.Hash
			}
			result = append(result, r.diffTrees(sub, e.Hash, path+"/")...)
		} else if !existed {
			result = append(result, ChangedFile{Path: path, Status: ChangeStatusAdded})
		} else if f.Hash != e.Hash {
			result = append(result, ChangedFile{Path: path, Status: ChangeStatusModified})
		}
	}
	for _, f := range fromEntries {
		if _, exists := toMap[f.Name]; exists {
			continue
		}
		path := prefix + f.Name
		if f.ObjectType == Tree {
			result = append(result, r.diffTrees(f.Hash, "", path+"/")...)
		} else {
			result = append(result, ChangedFile{Path: path, Status: ChangeStatusDeleted})
		}
	}
	return result
}

func mockCommitMeta(hash Hash, c commit) CommitMeta {
	return CommitMeta{
		Hash:    hash,
		Parents: c.parents,
		Date:    c.date,
		Message: c.message,
	}
}

func (r *mockRepoDataBrowse) Branches(ctx context.Context) ([]BranchInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var branches []BranchInfo
	for ref, hash := range r.refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, ok := strings.CutPrefix(ref, "refs/heads/")
		if !ok {
			continue
		}
		branches = append(branches, BranchInfo{
			Name: name,
			Hash: hash,
		})
	}
	return branches, nil
}

func (r *mockRepoDataBrowse) Tags(ctx context.Context) ([]TagInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var tags []TagInfo
	for ref, hash := range r.refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, ok := strings.CutPrefix(ref, "refs/tags/")
		if !ok {
			continue
		}
		tags = append(tags, TagInfo{Name: name, Hash: hash})
	}
	return tags, nil
}

func (r *mockRepoDataBrowse) TreeAtPath(ctx context.Context, rev, path string) ([]TreeEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	startHash, err := r.resolveRev(rev)
	if err != nil {
		return nil, ErrNotFound
	}
	c, ok := r.commits[startHash]
	if !ok {
		return nil, ErrNotFound
	}
	return r.treeEntriesAt(c.treeHash, path)
}

func (r *mockRepoDataBrowse) BlobAtPath(ctx context.Context, rev, path string) (io.ReadCloser, int64, Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	startHash, err := r.resolveRev(rev)
	if err != nil {
		return nil, 0, "", ErrNotFound
	}
	c, ok := r.commits[startHash]
	if !ok {
		return nil, 0, "", ErrNotFound
	}
	blobHash, err := r.blobHashAt(c.treeHash, path)
	if err != nil {
		return nil, 0, "", ErrNotFound
	}
	data, ok := r.blobs[blobHash]
	if !ok {
		return nil, 0, "", ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(data)), int64(len(data)), blobHash, nil
}

func (r *mockRepoDataBrowse) CommitLog(ctx context.Context, rev, path string, limit int, after Hash, since, until *time.Time) ([]CommitMeta, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	startHash, err := r.resolveRev(rev)
	if err != nil {
		return nil, ErrNotFound
	}
	path = strings.Trim(path, "/")
	var result []CommitMeta
	skipping := after != ""
	current := startHash
	seen := make(map[Hash]bool)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if seen[current] {
			break
		}
		seen[current] = true
		c, ok := r.commits[current]
		if !ok {
			break
		}
		if skipping {
			if current == after {
				skipping = false
			}
			if len(c.parents) == 0 {
				break
			}
			current = c.parents[0]
			continue
		}
		meta := mockCommitMeta(current, c)
		if since != nil && meta.Date.Before(*since) {
			if len(c.parents) == 0 {
				break
			}
			current = c.parents[0]
			continue
		}
		if until != nil && meta.Date.After(*until) {
			if len(c.parents) == 0 {
				break
			}
			current = c.parents[0]
			continue
		}
		if path != "" {
			var fromTreeHash Hash
			if len(c.parents) > 0 {
				if parent, ok := r.commits[c.parents[0]]; ok {
					fromTreeHash = parent.treeHash
				}
			}
			touched := false
			for _, f := range r.diffTrees(fromTreeHash, c.treeHash, "") {
				if f.Path == path || strings.HasPrefix(f.Path, path+"/") {
					touched = true
					break
				}
			}
			if !touched {
				if len(c.parents) == 0 {
					break
				}
				current = c.parents[0]
				continue
			}
		}
		result = append(result, meta)
		if limit > 0 && len(result) >= limit {
			break
		}
		if len(c.parents) == 0 {
			break
		}
		current = c.parents[0]
	}
	return result, nil
}

func (r *mockRepoDataBrowse) LastCommitForEntries(ctx context.Context, rev, path string, names []string) (map[string]CommitMeta, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	startHash, err := r.resolveRev(rev)
	if err != nil {
		return nil, ErrNotFound
	}
	path = strings.Trim(path, "/")
	remaining := make(map[string]bool, len(names))
	for _, n := range names {
		remaining[n] = true
	}
	result := make(map[string]CommitMeta)
	current := startHash
	seen := make(map[Hash]bool)
	for len(remaining) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if seen[current] {
			break
		}
		seen[current] = true
		c, ok := r.commits[current]
		if !ok {
			break
		}
		curEntries, err := r.treeEntriesAt(c.treeHash, path)
		if err != nil {
			if len(c.parents) == 0 {
				break
			}
			current = c.parents[0]
			continue
		}
		curMap := make(map[string]Hash, len(curEntries))
		for _, e := range curEntries {
			curMap[e.Name] = e.Hash
		}
		if len(c.parents) == 0 {
			for name := range remaining {
				if _, ok := curMap[name]; ok {
					result[name] = mockCommitMeta(current, c)
					delete(remaining, name)
				}
			}
			break
		}
		pc, ok := r.commits[c.parents[0]]
		if !ok {
			break
		}
		parentEntries, _ := r.treeEntriesAt(pc.treeHash, path)
		parentMap := make(map[string]Hash, len(parentEntries))
		for _, e := range parentEntries {
			parentMap[e.Name] = e.Hash
		}
		for name := range remaining {
			cur, curExists := curMap[name]
			par, parExists := parentMap[name]
			if curExists && (!parExists || cur != par) {
				result[name] = mockCommitMeta(current, c)
				delete(remaining, name)
			}
		}
		current = c.parents[0]
	}
	return result, nil
}

func (r *mockRepoDataBrowse) CommitDetail(ctx context.Context, hash Hash) (CommitDetail, error) {
	if err := ctx.Err(); err != nil {
		return CommitDetail{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	c, ok := r.commits[hash]
	if !ok {
		return CommitDetail{}, ErrNotFound
	}
	var fromTreeHash Hash
	if len(c.parents) > 0 {
		if parent, ok := r.commits[c.parents[0]]; ok {
			fromTreeHash = parent.treeHash
		}
	}
	return CommitDetail{
		CommitMeta: mockCommitMeta(hash, c),
		Files:      r.diffTrees(fromTreeHash, c.treeHash, ""),
	}, nil
}

func (r *mockRepoDataBrowse) CommitFileDiff(ctx context.Context, hash Hash, filePath string) (FileDiff, error) {
	if err := ctx.Err(); err != nil {
		return FileDiff{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	c, ok := r.commits[hash]
	if !ok {
		return FileDiff{}, ErrNotFound
	}
	var fromTreeHash Hash
	if len(c.parents) > 0 {
		if parent, ok := r.commits[c.parents[0]]; ok {
			fromTreeHash = parent.treeHash
		}
	}
	files := r.diffTrees(fromTreeHash, c.treeHash, "")
	var matched *ChangedFile
	for i := range files {
		if files[i].Path == filePath {
			matched = &files[i]
			break
		}
	}
	if matched == nil {
		return FileDiff{}, ErrNotFound
	}
	fd := FileDiff{
		Path:     filePath,
		IsNew:    matched.Status == ChangeStatusAdded,
		IsDelete: matched.Status == ChangeStatusDeleted,
	}
	var oldContent, newContent []byte
	if fromTreeHash != "" {
		if bh, err := r.blobHashAt(fromTreeHash, filePath); err == nil {
			oldContent = r.blobs[bh]
		}
	}
	if bh, err := r.blobHashAt(c.treeHash, filePath); err == nil {
		newContent = r.blobs[bh]
	}
	fd.Hunks = mockDiffHunks(oldContent, newContent)
	return fd, nil
}

func (r *mockRepoDataBrowse) Head(ctx context.Context) (RefMeta, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	hash, ok := r.refs["HEAD"]
	if !ok {
		return RefMeta{}, ErrNotFound
	}
	if _, ok := r.commits[hash]; !ok {
		return RefMeta{}, ErrNotFound
	}
	return RefMeta{
		Name:      "HEAD",
		ShortName: "HEAD",
		Type:      GitRefTypeCommit,
		Hash:      string(hash),
	}, nil
}

// mockDiffHunks produces a single DiffHunk using a prefix/suffix scan.
func mockDiffHunks(old, new []byte) []DiffHunk {
	oldLines := splitBlobLines(old)
	newLines := splitBlobLines(new)
	i := 0
	for i < len(oldLines) && i < len(newLines) && oldLines[i] == newLines[i] {
		i++
	}
	j, k := len(oldLines), len(newLines)
	for j > i && k > i && oldLines[j-1] == newLines[k-1] {
		j--
		k--
	}
	if j == i && k == i {
		return nil // no changed region
	}
	oldLine, newLine := 1, 1
	var lines []DiffLine
	for _, l := range oldLines[:i] {
		lines = append(lines, DiffLine{Type: DiffLineContext, Content: l, OldLine: oldLine, NewLine: newLine})
		oldLine++
		newLine++
	}
	for _, l := range oldLines[i:j] {
		lines = append(lines, DiffLine{Type: DiffLineDeleted, Content: l, OldLine: oldLine})
		oldLine++
	}
	for _, l := range newLines[i:k] {
		lines = append(lines, DiffLine{Type: DiffLineAdded, Content: l, NewLine: newLine})
		newLine++
	}
	for _, l := range oldLines[j:] {
		lines = append(lines, DiffLine{Type: DiffLineContext, Content: l, OldLine: oldLine, NewLine: newLine})
		oldLine++
		newLine++
	}
	return []DiffHunk{{OldStart: 1, OldLines: len(oldLines), NewStart: 1, NewLines: len(newLines), Lines: lines}}
}

func splitBlobLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

var _ RepoClock = &mockRepoClock{}

type mockRepoClock struct {
	mu     sync.Mutex
	clocks map[string]lamport.Clock
}

func NewMockRepoClock() *mockRepoClock {
	return &mockRepoClock{
		clocks: make(map[string]lamport.Clock),
	}
}

func (r *mockRepoClock) AllClocks() (map[string]lamport.Clock, error) {
	return r.clocks, nil
}

func (r *mockRepoClock) GetClock(name string) (lamport.Clock, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if c, ok := r.clocks[name]; ok {
		return c, nil
	}
	return nil, ErrClockNotExist
}

func (r *mockRepoClock) GetOrCreateClock(name string, initial lamport.Time) (lamport.Clock, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if c, ok := r.clocks[name]; ok {
		return c, nil
	}

	c := lamport.NewMemClockWithTime(uint64(initial))
	r.clocks[name] = c
	return c, nil
}

func (r *mockRepoClock) Increment(name string) (lamport.Time, error) {
	c, err := r.GetClock(name)
	if err != nil {
		return lamport.Time(0), err
	}
	return c.Increment()
}

func (r *mockRepoClock) Witness(name string, time lamport.Time) error {
	c, err := r.GetClock(name)
	if err != nil {
		return err
	}
	return c.Witness(time)
}

type mockRepoTest struct {
	data *mockRepoDataBrowse
}

func NewMockRepoTest(data *mockRepoDataBrowse) *mockRepoTest {
	return &mockRepoTest{data: data}
}

func (r *mockRepoTest) SetBranch(name string, commit Hash) error {
	r.data.mu.Lock()
	defer r.data.mu.Unlock()
	r.data.refs["refs/heads/"+name] = commit
	return nil
}

func (r *mockRepoTest) SetTag(name string, commit Hash) error {
	r.data.mu.Lock()
	defer r.data.mu.Unlock()
	r.data.refs["refs/tags/"+name] = commit
	return nil
}
