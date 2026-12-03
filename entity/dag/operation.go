package dag

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/jsondoc"
	"github.com/git-bug/git-bug/util/lamport"
)

// OperationType is an operation type identifier
type OperationType int64

// Operation is a piece of data defining a change to reflect on the state of an Entity.
// What this Operation or Entity's state looks like is not of the resort of this package as it only deals with the
// data structure and storage.
type Operation interface {
	// Id return the Operation identifier
	//
	// Some care need to be taken to define a correct Id derivation and enough entropy in the data used to avoid
	// collisions. Notably:
	// - the Id of the first Operation will be used as the Id of the Entity. Collision need to be avoided across entities
	//   of the same type (example: no collision within the "bug" namespace).
	// - collisions can also happen within the set of Operations of an Entity. Simple Operation might not have enough
	//   entropy to yield unique Ids (example: two "close" operation within the same second, same author).
	//   If this is a concern, it is recommended to include a piece of random data in the operation's data, to guarantee
	//   a minimal amount of entropy and avoid collision.
	//
	//   Author's note: I tried to find a clever way around that inelegance (stuffing random useless data into the stored
	//   structure is not exactly elegant), but I failed to find a proper way. Essentially, anything that would reuse some
	//   other data (parent operation's Id, lamport clock) or the graph structure (depth) impose that the Id would only
	//   make sense in the context of the graph and yield some deep coupling between Entity and Operation. This in turn
	//   make the whole thing even less elegant.
	//
	// A common way to derive an Id will be to use the entity.DeriveId() function on the serialized operation data.
	Id() entity.Id
	// Type return the type of the operation
	Type() OperationType
	// Validate check if the Operation data is valid
	Validate() error
	// Invalid returns why an operation read from an entity is invalid, or nil if
	// it is not. Such an operation was judged valid by earlier rules, or pushed to
	// a repository directly: it is kept as it is, but has no effect, as a snapshot
	// leaves it out. See dag-entity.md §6 in the spec.
	Invalid() error
	// Author returns the author of this operation
	Author() identity.Interface
	// Time return the time when the operation was added
	Time() time.Time
	// EditTime returns the Lamport time of the pack holding the operation, on the
	// edit clock of its namespace: the time the operation was made, relative to the
	// operations of every entity of the namespace. It is 0 for an operation not
	// committed yet. Committing an operation leaves it as it is: the entity holds
	// a copy of it, with its edit time.
	EditTime() lamport.Time
	// Ancestors yields the operations this one was made on top of, each once, in
	// reverse total order (dag-entity.md §9 in the spec). Invalid ones included.
	//
	// So the first ancestor setting a value gives the last value the writer saw. A
	// later merge can add operations in between, but doesn't reorder these.
	//
	// A staged operation has those it was staged on top of. Its copy in
	// Entity.Operations or in a snapshot has those it would be committed on top
	// of, see Rebase. The two differ if the committed state moved meanwhile.
	Ancestors() iter.Seq[Operation]

	// SetMetadata store arbitrary metadata about the operation
	SetMetadata(key string, value string)
	// GetMetadata retrieve arbitrary metadata about the operation
	GetMetadata(key string) (string, bool)
	// AllMetadata return all metadata for this operation
	AllMetadata() map[string]string

	// setId allow to set the Id, used when unmarshalling only
	setId(id entity.Id)
	// setAuthor allow to set the author, used when unmarshalling only
	setAuthor(author identity.Interface)
	// setInvalid flags the operation as invalid, used when unmarshalling only, see
	// Invalid
	setInvalid(reason error)
	// setEditTime sets the edit time, used when reading a pack, or on a copy being
	// committed
	setEditTime(time lamport.Time)
	// directParents returns the operations this one was made directly on top of,
	// see Ancestors
	directParents() []Operation
	// setDirectParents sets the direct parents, when reading a pack, or by
	// LinkOperation
	setDirectParents(parents []Operation)
	// totalOrderIndex returns the index of the operation in the total order of its
	// Entity (dag-entity.md §9 in the spec). It only compares with operations of
	// the same Entity as loaded in memory.
	totalOrderIndex() int
	// setTotalOrderIndex sets the index in the total order, when reading, or by
	// LinkOperation
	setTotalOrderIndex(index int)
	// addExtraMetadataImmutable adds metadata not carried by the operation itself
	// on the operation, see withExtraMetadata
	addExtraMetadataImmutable(metadata map[string]string)
}

type OperationWithApply[SnapT Snapshot] interface {
	Operation

	// Apply the operation to a Snapshot to create the final state
	Apply(snapshot SnapT)
}

// OperationWithFiles is an optional extension for an Operation that has files dependency, stored in git.
type OperationWithFiles interface {
	// GetFiles return the files needed by this operation
	// This implies that the Operation maintain and store internally the references to those files. This is how
	// this information is read later, when loading from storage.
	// For example, an operation that has a text value referencing some files would maintain a mapping (text ref -->
	// hash).
	GetFiles() []repository.Hash
}

// OperationDoesntChangeSnapshot is an interface signaling that the Operation implementing it doesn't change the
// snapshot, for example a metadata operation that act on other operations.
type OperationDoesntChangeSnapshot interface {
	DoesntChangeSnapshot()
}

// Snapshot is the minimal interface that a snapshot need to implement
type Snapshot interface {
	// AllOperations returns all the operations that have been applied to that snapshot, in order.
	// It is the snapshot's own slice: SetMetadataOperation replaces its target in it.
	AllOperations() []Operation
	// AppendOperation add an operation in the list
	AppendOperation(op Operation)
}

// OpBase implement the common feature that every Operation should support.
type OpBase struct {
	// Not serialized. Store the op's id in memory.
	id entity.Id
	// Not serialized
	author identity.Interface
	// Not serialized. The edit time of the pack holding the operation, see
	// Operation.EditTime.
	editTime lamport.Time
	// Not serialized. Why the operation is invalid, see Operation.Invalid.
	invalid error
	// Not serialized. The operations this one was made directly on top of, see
	// Operation.Ancestors.
	parents []Operation
	// Not serialized. The index in the total order, see Operation.totalOrderIndex.
	index int

	OperationType OperationType `json:"type"`
	UnixTime      int64         `json:"timestamp"`

	// mandatory random bytes to ensure a better randomness of the data used to later generate the ID
	// len(Nonce) should be > 20 and < 64 bytes
	// It has no functional purpose and should be ignored.
	Nonce []byte `json:"nonce"`

	Metadata map[string]string `json:"metadata,omitempty"`
	// Not serialized. Store the extra metadata in memory,
	// compiled from SetMetadataOperation.
	extraMetadata map[string]string
}

func NewOpBase(opType OperationType, author identity.Interface, unixTime int64) OpBase {
	return OpBase{
		OperationType: opType,
		author:        author,
		UnixTime:      unixTime,
		Nonce:         makeNonce(20),
		id:            entity.UnsetId,
	}
}

func makeNonce(len int) []byte {
	result := make([]byte, len)
	_, err := rand.Read(result)
	if err != nil {
		panic(err)
	}
	return result
}

func IdOperation(op Operation, base *OpBase) entity.Id {
	if base.id == "" {
		// something went really wrong
		panic("op's id not set")
	}
	if base.id == entity.UnsetId {
		// This means we are trying to get the op's Id *before* it has been stored, for instance when
		// adding multiple ops in one go in an OperationPack.
		// As the Id is computed based on the actual bytes written on the disk, we are going to predict
		// those and then get the Id. This is safe as it will be the exact same code writing on disk later.

		data, err := json.Marshal(op)
		if err != nil {
			panic(err)
		}

		base.id = entity.DeriveId(data)
	}
	return base.id
}

func (base *OpBase) Type() OperationType {
	return base.OperationType
}

// Time return the time when the operation was added
func (base *OpBase) Time() time.Time {
	return time.Unix(base.UnixTime, 0)
}

// Validate check the OpBase for errors
func (base *OpBase) Validate(op Operation, opType OperationType) error {
	if base.OperationType == 0 {
		return fmt.Errorf("operation type unset")
	}
	if base.OperationType != opType {
		return fmt.Errorf("incorrect operation type (expected: %v, actual: %v)", opType, base.OperationType)
	}

	if op.Time().Unix() == 0 {
		return fmt.Errorf("time not set")
	}
	if base.UnixTime > jsondoc.MaxInt || base.UnixTime < -jsondoc.MaxInt {
		return fmt.Errorf("timestamp out of range")
	}

	// The author only needs to resolve, see dag-entity.md §5 in the spec: the
	// versions of its identity are judged when taken in, see identity.md §4.5.
	if base.author == nil {
		return fmt.Errorf("author not set")
	}

	if op, ok := op.(OperationWithFiles); ok {
		for _, hash := range op.GetFiles() {
			if !hash.IsValid() {
				return fmt.Errorf("file with invalid hash %v", hash)
			}
		}
	}

	if len(base.Nonce) > 64 {
		return fmt.Errorf("nonce is too big")
	}
	if len(base.Nonce) < 20 {
		return fmt.Errorf("nonce is too small")
	}

	if err := validateMetadata(base.Metadata); err != nil {
		return fmt.Errorf("metadata: %w", err)
	}

	return nil
}

// IsAuthored is a sign post method for gqlgen
func (base *OpBase) IsAuthored() {}

// Author return author identity
func (base *OpBase) Author() identity.Interface {
	return base.author
}

// IdIsSet returns true if the id has been set already
func (base *OpBase) IdIsSet() bool {
	return base.id != "" && base.id != entity.UnsetId
}

// SetMetadata store arbitrary metadata about the operation
func (base *OpBase) SetMetadata(key string, value string) {
	if base.IdIsSet() {
		panic("set metadata on an operation with already an Id")
	}

	if base.Metadata == nil {
		base.Metadata = make(map[string]string)
	}
	base.Metadata[key] = value
}

// GetMetadata retrieve arbitrary metadata about the operation
func (base *OpBase) GetMetadata(key string) (string, bool) {
	val, ok := base.Metadata[key]

	if ok {
		return val, true
	}

	// extraMetadata can't replace the original operations value if any
	val, ok = base.extraMetadata[key]

	return val, ok
}

// AllMetadata return all metadata for this operation
func (base *OpBase) AllMetadata() map[string]string {
	result := make(map[string]string)

	maps.Copy(result, base.extraMetadata)

	// Original metadata take precedence
	maps.Copy(result, base.Metadata)

	return result
}

// setId allow to set the Id, used when unmarshalling only
func (base *OpBase) setId(id entity.Id) {
	if base.id != "" && base.id != entity.UnsetId {
		panic("trying to set id again")
	}
	base.id = id
}

// setAuthor allow to set the author, used when unmarshalling only
func (base *OpBase) setAuthor(author identity.Interface) {
	base.author = author
}

// Invalid returns why the operation is invalid, see Operation.Invalid.
func (base *OpBase) Invalid() error {
	return base.invalid
}

// setInvalid flags the operation as invalid, used when unmarshalling only
func (base *OpBase) setInvalid(reason error) {
	base.invalid = reason
}

// EditTime returns the Lamport time of the pack holding the operation, see
// Operation.EditTime.
func (base *OpBase) EditTime() lamport.Time {
	return base.editTime
}

// setEditTime sets the edit time, used when reading a pack, or on a copy being
// committed
func (base *OpBase) setEditTime(time lamport.Time) {
	base.editTime = time
}

// Ancestors yields the operations this one was made on top of, see
// Operation.Ancestors.
func (base *OpBase) Ancestors() iter.Seq[Operation] {
	return func(yield func(Operation) bool) {
		// The ancestors left to yield, sorted by total order index. An operation
		// reached again is already there, at its index. An operation always comes
		// after its parents, so the last one is the next to yield.
		var queue []Operation
		push := func(op Operation) {
			i, found := slices.BinarySearchFunc(queue, op.totalOrderIndex(), func(queued Operation, index int) int {
				return cmp.Compare(queued.totalOrderIndex(), index)
			})
			if !found {
				queue = append(queue, nil)
				copy(queue[i+1:], queue[i:])
				queue[i] = op
			}
		}
		for _, parent := range base.parents {
			push(parent)
		}
		for len(queue) > 0 {
			op := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			if !yield(op) {
				return
			}
			for _, parent := range op.directParents() {
				push(parent)
			}
		}
	}
}

// directParents returns the operations this one was made directly on top of,
// see Operation.Ancestors.
func (base *OpBase) directParents() []Operation {
	return base.parents
}

// setDirectParents sets the direct parents, when reading a pack, or by
// LinkOperation.
func (base *OpBase) setDirectParents(parents []Operation) {
	base.parents = parents
}

// totalOrderIndex returns the index of the operation in the total order, see
// Operation.totalOrderIndex.
func (base *OpBase) totalOrderIndex() int {
	return base.index
}

// setTotalOrderIndex sets the index in the total order, when reading, or by
// LinkOperation.
func (base *OpBase) setTotalOrderIndex(index int) {
	base.index = index
}

// addExtraMetadataImmutable sets the given metadata that the operation doesn't
// have already. The map is replaced, not modified: a copy of the operation made
// before shares the previous one, see withExtraMetadata.
func (base *OpBase) addExtraMetadataImmutable(metadata map[string]string) {
	extra := maps.Clone(base.extraMetadata)
	if extra == nil {
		extra = make(map[string]string, len(metadata))
	}
	for key, value := range metadata {
		if _, exist := extra[key]; !exist {
			extra[key] = value
		}
	}
	base.extraMetadata = extra
}

// withExtraMetadata returns a copy of op carrying the given metadata on top of
// its own, see addExtraMetadataImmutable. op itself is left untouched: operations
// are shared between snapshots, and with whoever reads them, so they are never
// modified once created.
// The copy is shallow and of the same concrete type, with the same id.
func withExtraMetadata(op Operation, metadata map[string]string) Operation {
	result := shallowCopy(op)
	result.addExtraMetadataImmutable(metadata)
	return result
}

// LinkOperation makes parents the direct parents of op, and places op right
// after them in the total order. parents must include the last operation in
// that order: the heads of a committed state (see Tracked.Heads), or the
// operation staged last. op is modified, so it must not be shared yet.
func LinkOperation(op Operation, parents []Operation) {
	op.setDirectParents(parents)
	op.setTotalOrderIndex(nextIndex(parents))
}

// Rebase returns copies of ops, operations not committed yet, linked as if
// committed in that order on top of onto, the heads of the committed state (see
// Tracked.Heads). ops are left untouched: they keep the ancestors they were
// staged on top of, and whoever staged them may be reading them.
func Rebase[OpT Operation](ops []OpT, onto []Operation) []OpT {
	result := make([]OpT, len(ops))
	parents := onto
	for i, op := range ops {
		cpy := shallowCopy(op)
		LinkOperation(cpy, parents)
		result[i] = cpy.(OpT)
		parents = []Operation{cpy}
	}
	return result
}

// nextIndex returns the total order index right after heads, the operations
// nothing was made on top of yet, see LinkOperation. The heads are enough to look
// at: the last operation in the total order is always one of them, as anything
// made on top of it would come after it.
func nextIndex(heads []Operation) int {
	next := 0
	for _, head := range heads {
		next = max(next, head.totalOrderIndex()+1)
	}
	return next
}

// shallowCopy returns a shallow copy of op, of the same concrete type, with the
// same id.
func shallowCopy(op Operation) Operation {
	// operations are pointers, as OpBase's methods have pointer receivers
	orig := reflect.ValueOf(op).Elem()
	cpy := reflect.New(orig.Type())
	cpy.Elem().Set(orig)
	return cpy.Interface().(Operation)
}
