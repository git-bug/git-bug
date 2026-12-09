package dag

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/jsondoc"
	"github.com/git-bug/git-bug/util/lamport"
)

const opsEntryName = "ops"
const extraEntryName = "extra"
const versionEntryPrefix = "version-"
const createClockEntryPrefix = "create-clock-"
const editClockEntryPrefix = "edit-clock-"

// The hash of the empty blob in a SHA-1 and in a SHA-256 repository: it only
// depends on the hash function.
const (
	emptyBlobSHA1   repository.Hash = "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391"
	emptyBlobSHA256 repository.Hash = "473a0f4c3be8a93681a267e3b1e9a7dcda1185436fe141f7749120a303721813"
)

// operationPack is a wrapper structure to store multiple operations in a single git blob.
// Additionally, it holds and stores the metadata for those operations.
type operationPack struct {
	// An identifier, taken from a hash of the serialized Operations.
	id entity.Id

	// The author of the Operations. Must be the same author for all the Operations.
	Author identity.Interface
	// The list of Operation stored in the operationPack
	Operations []Operation
	// Encode the entity's logical time of creation across all entities of the same type.
	// Only exist on the root operationPack
	CreateTime lamport.Time
	// Encode the entity's logical time of last edition across all entities of the same type.
	// Exist on all operationPack
	EditTime lamport.Time
}

func (opp *operationPack) Id() entity.Id {
	if opp.id == "" || opp.id == entity.UnsetId {
		// This means we are trying to get the opp's Id *before* it has been stored.
		// As the Id is computed based on the actual bytes written on the disk, we are going to predict
		// those and then get the Id. This is safe as it will be the exact same code writing on disk later.

		data, err := json.Marshal(opp)
		if err != nil {
			panic(err)
		}
		opp.id = entity.DeriveId(data)
	}

	return opp.id
}

// MarshalJSON writes the pack. "ops" is an array even when the pack has no
// operation, as in a merge commit: a writer never writes null.
func (opp *operationPack) MarshalJSON() ([]byte, error) {
	ops := opp.Operations
	if ops == nil {
		ops = []Operation{}
	}
	return json.Marshal(struct {
		Author     identity.Interface `json:"author"`
		Operations []Operation        `json:"ops"`
	}{
		Author:     opp.Author,
		Operations: ops,
	})
}

func (opp *operationPack) Validate() error {
	if opp.Author == nil {
		return fmt.Errorf("missing author")
	}
	for _, op := range opp.Operations {
		if op.Author().Id() != opp.Author.Id() {
			return fmt.Errorf("operation has different author than the operationPack's")
		}
	}
	if opp.EditTime == 0 {
		return fmt.Errorf("lamport edit time is zero")
	}
	// a reader rejects a larger clock, see parseClock
	if opp.CreateTime > jsondoc.MaxInt || opp.EditTime > jsondoc.MaxInt {
		return fmt.Errorf("lamport time out of range")
	}
	return nil
}

// Write writes the OperationPack in git, with zero, one or more parent commits.
// If the repository has a key pair able to sign (that is, with a private key), the resulting commit is signed with that key.
// Return the hash of the created commit.
func (opp *operationPack) Write(ctx context.Context, def Definition, repo repository.Repo, parentCommit ...repository.Hash) (repository.Hash, error) {
	if err := opp.Validate(); err != nil {
		return "", err
	}

	// For different reason, we store the clocks and format version directly in the git tree.
	// Version has to be accessible before any attempt to decode to return early with a unique error.
	// Clocks could possibly be stored in the git blob but it's nice to separate data and metadata, and
	// we are storing something directly in the tree already so why not.
	//
	// To have a valid Tree, we point the "fake" entries to always the same value, the empty blob.
	emptyBlobHash, err := repo.StoreData(ctx, []byte{})
	if err != nil {
		return "", err
	}

	// Write the Ops as a Git blob containing the serialized array of operations
	data, err := json.Marshal(opp)
	if err != nil {
		return "", err
	}

	// compute the Id while we have the serialized data
	opp.id = entity.DeriveId(data)

	hash, err := repo.StoreData(ctx, data)
	if err != nil {
		return "", err
	}

	// Make a Git tree referencing this blob and encoding the other values:
	// - format version
	// - clocks
	// - extra data
	tree := []repository.TreeEntry{
		{ObjectType: repository.Blob, Hash: emptyBlobHash,
			Name: fmt.Sprintf(versionEntryPrefix+"%d", def.FormatVersion)},
		{ObjectType: repository.Blob, Hash: hash,
			Name: opsEntryName},
		{ObjectType: repository.Blob, Hash: emptyBlobHash,
			Name: fmt.Sprintf(editClockEntryPrefix+"%d", opp.EditTime)},
	}
	if opp.CreateTime > 0 {
		tree = append(tree, repository.TreeEntry{
			ObjectType: repository.Blob,
			Hash:       emptyBlobHash,
			Name:       fmt.Sprintf(createClockEntryPrefix+"%d", opp.CreateTime),
		})
	}
	if extraTree := opp.makeExtraTree(); len(extraTree) > 0 {
		extraTreeHash, err := repo.StoreTree(ctx, extraTree)
		if err != nil {
			return "", err
		}
		tree = append(tree, repository.TreeEntry{
			ObjectType: repository.Tree,
			Hash:       extraTreeHash,
			Name:       extraEntryName,
		})
	}

	// Store the tree
	treeHash, err := repo.StoreTree(ctx, tree)
	if err != nil {
		return "", err
	}

	// Write a Git commit referencing the tree, with the previous commit as parent
	// If we have keys, sign.
	var commitHash repository.Hash

	// Sign the commit if we have a key
	signingKey, err := opp.Author.SigningKey(repo)
	if err != nil {
		return "", err
	}

	if signingKey != nil {
		commitHash, err = repo.StoreSignedCommit(ctx, treeHash, signingKey.PGPEntity(), parentCommit...)
	} else {
		commitHash, err = repo.StoreCommit(ctx, treeHash, parentCommit...)
	}

	if err != nil {
		return "", err
	}

	return commitHash, nil
}

func (opp *operationPack) makeExtraTree() []repository.TreeEntry {
	var tree []repository.TreeEntry
	counter := 0
	added := make(map[repository.Hash]any)

	for _, ops := range opp.Operations {
		ops, ok := ops.(OperationWithFiles)
		if !ok {
			continue
		}

		for _, file := range ops.GetFiles() {
			if _, has := added[file]; !has {
				tree = append(tree, repository.TreeEntry{
					ObjectType: repository.Blob,
					Hash:       file,
					// The name is not important here, we only need to
					// reference the blob.
					Name: fmt.Sprintf("file%d", counter),
				})
				counter++
				added[file] = struct{}{}
			}
		}
	}

	return tree
}

// readOperationPack read the operationPack encoded in git at the given Tree hash.
//
// Validity of the Lamport clocks is left for the caller to decide.
func readOperationPack(ctx context.Context, def Definition, repo repository.RepoData, resolvers entity.Resolvers, commit repository.Commit) (*operationPack, error) {
	entries, err := repo.ReadTree(ctx, commit.TreeHash)
	if err != nil {
		return nil, err
	}

	// check the format version first, fail early instead of trying to read something
	var version uint
	for _, entry := range entries {
		if after, ok := strings.CutPrefix(entry.Name, versionEntryPrefix); ok {
			if version != 0 {
				return nil, fmt.Errorf("multiple format versions")
			}
			if !isEmptyBlob(entry) {
				return nil, fmt.Errorf("format version: not a regular file pointing to the empty blob")
			}
			v, err := parseEntryNumber(after)
			if err != nil {
				return nil, fmt.Errorf("can't read format version: %w", err)
			}
			if v > 1<<12 {
				return nil, fmt.Errorf("format version too big")
			}
			version = uint(v)
		}
	}
	if version == 0 {
		return nil, entity.NewErrUnknownFormat(def.FormatVersion)
	}
	if version != def.FormatVersion {
		return nil, entity.NewErrInvalidFormat(version, def.FormatVersion)
	}

	var id entity.Id
	var author identity.Interface
	var ops []Operation
	var createTime lamport.Time
	var editTime lamport.Time

	for _, entry := range entries {
		switch {
		case entry.Name == opsEntryName:
			if author != nil {
				return nil, fmt.Errorf("multiple ops entries")
			}
			r, err := repo.ReadData(ctx, entry.Hash)
			if err != nil {
				return nil, fmt.Errorf("failed to read git blob data: %w", err)
			}
			data, err := io.ReadAll(r)
			_ = r.Close()
			if err != nil {
				return nil, fmt.Errorf("failed to read git blob data: %w", err)
			}
			ops, author, err = unmarshallPack(ctx, def, resolvers, data)
			if err != nil {
				return nil, err
			}
			id = entity.DeriveId(data)

		case strings.HasPrefix(entry.Name, createClockEntryPrefix):
			if createTime != 0 {
				return nil, fmt.Errorf("multiple creation lamport times")
			}
			if !isEmptyBlob(entry) {
				return nil, fmt.Errorf("creation lamport time: not a regular file pointing to the empty blob")
			}
			createTime, err = parseClock(strings.TrimPrefix(entry.Name, createClockEntryPrefix))
			if err != nil {
				return nil, fmt.Errorf("can't read creation lamport time: %w", err)
			}

		case strings.HasPrefix(entry.Name, editClockEntryPrefix):
			if editTime != 0 {
				return nil, fmt.Errorf("multiple edit lamport times")
			}
			if !isEmptyBlob(entry) {
				return nil, fmt.Errorf("edit lamport time: not a regular file pointing to the empty blob")
			}
			editTime, err = parseClock(strings.TrimPrefix(entry.Name, editClockEntryPrefix))
			if err != nil {
				return nil, fmt.Errorf("can't read edit lamport time: %w", err)
			}
		}
	}

	// the ops entry gives the author: without one, there is no pack
	if author == nil {
		return nil, fmt.Errorf("no ops entry")
	}

	for _, op := range ops {
		op.setEditTime(editTime)
	}

	// Judge each operation by its position, see Definition.ValidatePosition: the
	// root operation is the first of the pack of the root commit, the only one
	// without parents.
	if def.ValidatePosition != nil {
		root := len(commit.Parents) == 0
		for i, op := range ops {
			if op.Invalid() != nil {
				continue
			}
			if err := def.ValidatePosition(op, root && i == 0); err != nil {
				op.setInvalid(err)
			}
		}
	}

	// Verify signature if we expect one
	keys := author.ValidKeysAtTime(def.editClock(), editTime)
	if len(keys) > 0 {
		// this is a *very* convoluted and inefficient way to make OpenPGP accept to check a signature, but anything
		// else goes against the grain and make it very unhappy.
		keyring := openpgp.EntityList{}
		for _, key := range keys {
			keyring = append(keyring, key.PGPEntity())
		}
		_, err = openpgp.CheckDetachedSignature(keyring, commit.SignedData, commit.Signature, nil)
		if err != nil {
			return nil, fmt.Errorf("signature failure: %v", err)
		}
	}

	return &operationPack{
		id:         id,
		Author:     author,
		Operations: ops,
		CreateTime: createTime,
		EditTime:   editTime,
	}, nil
}

// readOperationPackClock is similar to readOperationPack but only read and decode the Lamport clocks.
// Validity of those is left for the caller to decide.
func readOperationPackClock(ctx context.Context, repo repository.RepoData, commit repository.Commit) (lamport.Time, lamport.Time, error) {
	entries, err := repo.ReadTree(ctx, commit.TreeHash)
	if err != nil {
		return 0, 0, err
	}

	var createTime lamport.Time
	var editTime lamport.Time

	for _, entry := range entries {
		switch {
		case strings.HasPrefix(entry.Name, createClockEntryPrefix):
			createTime, err = parseClock(strings.TrimPrefix(entry.Name, createClockEntryPrefix))
			if err != nil {
				return 0, 0, fmt.Errorf("can't read creation lamport time: %w", err)
			}

		case strings.HasPrefix(entry.Name, editClockEntryPrefix):
			editTime, err = parseClock(strings.TrimPrefix(entry.Name, editClockEntryPrefix))
			if err != nil {
				return 0, 0, fmt.Errorf("can't read edit lamport time: %w", err)
			}
		}
	}

	return createTime, editTime, nil
}

// parseClock reads the Lamport time of a clock entry, after its prefix: a number
// up to jsondoc.MaxInt, see dag-entity.md §4 in the spec. A clock read is
// witnessed, then recorded in JSON, as by the versions of an identity: a larger
// one would make those unreadable.
func parseClock(s string) (lamport.Time, error) {
	v, err := parseEntryNumber(s)
	if err != nil {
		return 0, err
	}
	if v > jsondoc.MaxInt {
		return 0, fmt.Errorf("%d out of range", v)
	}
	return lamport.Time(v), nil
}

// parseEntryNumber reads the number of a version or clock entry, after its
// prefix: a positive integer written [1-9][0-9]*, see dag-entity.md §3 in the spec.
func parseEntryNumber(s string) (uint64, error) {
	if s == "" || s[0] < '1' || s[0] > '9' {
		return 0, fmt.Errorf("%q is not written [1-9][0-9]*", s)
	}
	// after a first digit, ParseUint in base 10 only accepts digits
	return strconv.ParseUint(s, 10, 64)
}

// isEmptyBlob tells if a tree entry is a regular file pointing to the empty blob,
// as the version and clock entries are, see dag-entity.md §4 in the spec.
func isEmptyBlob(entry repository.TreeEntry) bool {
	return entry.ObjectType == repository.Blob &&
		(entry.Hash == emptyBlobSHA1 || entry.Hash == emptyBlobSHA256)
}

// unmarshallPack checks data by the pack rules of dag-entity.md §5 in the spec:
// a JSON document (see jsondoc), an author id, and in ops an object with an
// integer type for each operation. It then delegates the unmarshalling of the
// Operation's JSON to the decoding function provided by the concrete entity.
// This gives access to the concrete type of each Operation.
func unmarshallPack(ctx context.Context, def Definition, resolvers entity.Resolvers, data []byte) ([]Operation, identity.Interface, error) {
	aux := struct {
		Author     identity.IdentityStub `json:"author"`
		Operations []json.RawMessage     `json:"ops"`
	}{}

	if err := jsondoc.Unmarshal(data, &aux); err != nil {
		return nil, nil, fmt.Errorf("invalid operation pack: %w", err)
	}

	if err := aux.Author.Id().Validate(); err != nil {
		return nil, nil, fmt.Errorf("invalid operation pack: author id: %w", err)
	}

	for i, raw := range aux.Operations {
		// an element of ops is an object whose type is an integer: decoding
		// rejects any other value, and leaves the type nil when absent or null
		var op struct {
			Type *OperationType `json:"type"`
		}
		if err := jsondoc.Unmarshal(raw, &op); err != nil {
			return nil, nil, fmt.Errorf("invalid operation pack: element %d of ops: %w", i, err)
		}
		if op.Type == nil {
			return nil, nil, fmt.Errorf("invalid operation pack: element %d of ops: missing type", i)
		}
	}

	author, err := entity.Resolve[identity.Interface](ctx, resolvers, aux.Author.Id())
	if err != nil {
		return nil, nil, err
	}

	ops := make([]Operation, 0, len(aux.Operations))

	for _, raw := range aux.Operations {
		// delegate to specialized unmarshal function
		op, err := def.OperationUnmarshaler(ctx, raw, resolvers)
		if err != nil {
			return nil, nil, err
		}
		// Set the id from the serialized data
		op.setId(entity.DeriveId(raw))
		// Set the author, taken from the OperationPack
		op.setAuthor(author)
		// An invalid operation is kept, flagged, see Operation.Invalid
		if err := op.Validate(); err != nil {
			op.setInvalid(err)
		}

		ops = append(ops, op)
	}

	return ops, author, nil
}
