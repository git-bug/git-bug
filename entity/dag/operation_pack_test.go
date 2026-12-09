package dag

import (
	"encoding/json"
	"math/rand"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/jsondoc"
)

func TestOperationPackReadWrite(t *testing.T) {
	repo, author, _, resolver, def := makeTestContext()

	opp := &operationPack{
		Author: author,
		Operations: []Operation{
			newOp1(author, "foo"),
			newOp2(author, "bar"),
		},
		CreateTime: 123,
		EditTime:   456,
	}

	commitHash, err := opp.Write(t.Context(), def, repo)
	require.NoError(t, err)

	commit, err := repo.ReadCommit(t.Context(), commitHash)
	require.NoError(t, err)

	opp2, err := readOperationPack(t.Context(), def, repo, resolver, commit)
	require.NoError(t, err)

	for _, op := range opp.Operations {
		// force the creation of the id
		op.Id()
		// read with the edit time of their pack
		op.setEditTime(opp.EditTime)
	}
	require.Equal(t, opp, opp2)

	t.Run("no operation", func(t *testing.T) {
		// a merge commit holds a pack without operation, written as an empty
		// array: a writer never writes null
		data, err := json.Marshal(&operationPack{Author: author, EditTime: 456})
		require.NoError(t, err)
		var raw map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &raw))
		require.Equal(t, `[]`, string(raw["ops"]))
	})

	t.Run("clock out of range", func(t *testing.T) {
		// a writer never writes a clock above jsondoc.MaxInt
		tooLate := &operationPack{Author: author, CreateTime: 1, EditTime: jsondoc.MaxInt + 1}
		_, err := tooLate.Write(t.Context(), def, repo)
		require.ErrorContains(t, err, "lamport time out of range")

		// a reader rejects one, as written into the edit clock entry of the pack above
		entries, err := repo.ReadTree(t.Context(), commit.TreeHash)
		require.NoError(t, err)
		for _, c := range []struct {
			clock uint64
			valid bool
		}{{jsondoc.MaxInt, true}, {jsondoc.MaxInt + 1, false}} {
			renamed := make([]repository.TreeEntry, len(entries))
			for i, entry := range entries {
				if strings.HasPrefix(entry.Name, editClockEntryPrefix) {
					entry.Name = editClockEntryPrefix + strconv.FormatUint(c.clock, 10)
				}
				renamed[i] = entry
			}
			tree, err := repo.StoreTree(t.Context(), renamed)
			require.NoError(t, err)
			hash, err := repo.StoreCommit(t.Context(), tree)
			require.NoError(t, err)
			commit, err := repo.ReadCommit(t.Context(), hash)
			require.NoError(t, err)

			_, err = readOperationPack(t.Context(), def, repo, resolver, commit)
			_, _, clockErr := readOperationPackClock(t.Context(), repo, commit)
			if c.valid {
				require.NoError(t, err)
				require.NoError(t, clockErr)
			} else {
				require.ErrorContains(t, err, "out of range")
				require.ErrorContains(t, clockErr, "out of range")
			}
		}
	})
}

func TestOperationPackSignedReadWrite(t *testing.T) {
	type makerFn func() (repository.Repo, identity.Interface, identity.Interface, entity.Resolvers, Definition)

	for _, maker := range []makerFn{
		makeTestContext,
		func() (repository.Repo, identity.Interface, identity.Interface, entity.Resolvers, Definition) {
			return makeTestContextGoGit(t)
		},
	} {
		repo, author, _, resolver, def := maker()

		err := author.(*identity.Identity).Mutate(repo, func(orig *identity.Mutator) {
			orig.Keys = append(orig.Keys, identity.GenerateKey())
		})
		require.NoError(t, err)

		opp := &operationPack{
			Author: author,
			Operations: []Operation{
				newOp1(author, "foo"),
				newOp2(author, "bar"),
			},
			CreateTime: 123,
			EditTime:   456,
		}

		commitHash, err := opp.Write(t.Context(), def, repo)
		require.NoError(t, err)

		commit, err := repo.ReadCommit(t.Context(), commitHash)
		require.NoError(t, err)

		opp2, err := readOperationPack(t.Context(), def, repo, resolver, commit)
		require.NoError(t, err)

		for _, op := range opp.Operations {
			// force the creation of the id
			op.Id()
			// read with the edit time of their pack
			op.setEditTime(opp.EditTime)
		}
		require.Equal(t, opp, opp2)
	}
}

func TestOperationPackFiles(t *testing.T) {
	repo, author, _, resolver, def := makeTestContext()

	blobHash1, err := repo.StoreData(t.Context(), randomData())
	require.NoError(t, err)

	blobHash2, err := repo.StoreData(t.Context(), randomData())
	require.NoError(t, err)

	opp := &operationPack{
		Author: author,
		Operations: []Operation{
			newOp1(author, "foo", blobHash1, blobHash2),
			newOp1(author, "foo", blobHash2),
		},
		CreateTime: 123,
		EditTime:   456,
	}

	commitHash, err := opp.Write(t.Context(), def, repo)
	require.NoError(t, err)

	commit, err := repo.ReadCommit(t.Context(), commitHash)
	require.NoError(t, err)

	opp2, err := readOperationPack(t.Context(), def, repo, resolver, commit)
	require.NoError(t, err)

	for _, op := range opp.Operations {
		// force the creation of the id
		op.Id()
		// read with the edit time of their pack
		op.setEditTime(opp.EditTime)
	}
	require.Equal(t, opp, opp2)

	require.ElementsMatch(t, opp2.Operations[0].(OperationWithFiles).GetFiles(), []repository.Hash{
		blobHash1,
		blobHash2,
	})
	require.ElementsMatch(t, opp2.Operations[1].(OperationWithFiles).GetFiles(), []repository.Hash{
		blobHash2,
	})

	tree, err := repo.ReadTree(t.Context(), commit.TreeHash)
	require.NoError(t, err)

	extraTreeHash, ok := repository.SearchTreeEntry(tree, extraEntryName)
	require.True(t, ok)

	extraTree, err := repo.ReadTree(t.Context(), extraTreeHash.Hash)
	require.NoError(t, err)
	require.ElementsMatch(t, extraTree, []repository.TreeEntry{
		{
			ObjectType: repository.Blob,
			Hash:       blobHash1,
			Name:       "file0",
		},
		{
			ObjectType: repository.Blob,
			Hash:       blobHash2,
			Name:       "file1",
		},
	})
}

func randomData() []byte {
	var letterRunes = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	b := make([]byte, 32)
	for i := range b {
		b[i] = letterRunes[rand.Intn(len(letterRunes))]
	}
	return b
}

func TestUnmarshallPack(t *testing.T) {
	_, author, _, resolvers, def := makeTestContext()
	id := string(author.Id())

	// the pack rules of dag-entity.md §5 in the spec
	op := `{"type":1,"timestamp":1609459200,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAAA","field_1":"foo"}`
	cases := []struct {
		name  string
		raw   string
		valid bool
	}{
		{"the reference: every rule followed", `{"author":{"id":"` + id + `"},"ops":[` + op + `]}`, true},
		{"a member of author that the reader does not know is ignored", `{"author":{"id":"` + id + `","name":"Alice"},"ops":[` + op + `]}`, true},
		{"ops that is absent, as in a merge commit", `{"author":{"id":"` + id + `"}}`, true},
		{"ops that is null is absent", `{"author":{"id":"` + id + `"},"ops":null}`, true},
		{"a pack without author", `{"ops":[` + op + `]}`, false},
		{"an author that is null is absent", `{"author":null,"ops":[` + op + `]}`, false},
		{"an author without id", `{"author":{},"ops":[` + op + `]}`, false},
		{"an author id in uppercase", `{"author":{"id":"` + strings.ToUpper(id) + `"},"ops":[` + op + `]}`, false},
		{"an author id of 40 characters", `{"author":{"id":"` + id[:40] + `"},"ops":[` + op + `]}`, false},
		{"an element of ops without type", `{"author":{"id":"` + id + `"},"ops":[{"timestamp":1609459200,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAAA"}]}`, false},
		{"a type that is null is absent", `{"author":{"id":"` + id + `"},"ops":[{"type":null,"timestamp":1609459200,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAAA"}]}`, false},
		{"a type that is a string", `{"author":{"id":"` + id + `"},"ops":[{"type":"1","timestamp":1609459200,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAAA"}]}`, false},
		{"a type with a fraction", `{"author":{"id":"` + id + `"},"ops":[{"type":1.0,"timestamp":1609459200,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAAA"}]}`, false},
		{"an element of ops that is null", `{"author":{"id":"` + id + `"},"ops":[null]}`, false},
		{"an element of ops that is not an object", `{"author":{"id":"` + id + `"},"ops":[1]}`, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := unmarshallPack(t.Context(), def, resolvers, []byte(c.raw))
			if c.valid {
				require.NoError(t, err)
			} else {
				// rejected by the pack rules, not by the operation unmarshaler
				require.ErrorContains(t, err, "invalid operation pack")
			}
		})
	}
}

func TestPackTreeSpecExamples(t *testing.T) {
	// the tree_examples of testdata/dag-entity.json in the spec, for an entity of
	// format version 4. An entry given by its name alone is ops, holding a valid pack,
	// or a regular file pointing to the empty blob; a file gives the others.
	type file struct {
		name    string
		mode    repository.ObjectType
		content string // the bytes of a blob; a tree is the empty tree
	}
	const notEmptyBlob = "not a regular file pointing to the empty blob"
	const badNumber = "is not written [1-9][0-9]*"
	cases := []struct {
		note    string
		root    bool
		entries []any // a name or a file
		err     string
	}{
		{"the reference for a root commit", true, []any{"create-clock-1", "edit-clock-5", "ops", "version-4"}, ""},
		{"the reference for another commit", false, []any{"edit-clock-5", "ops", "version-4"}, ""},
		{"an entry that belongs to no row, ignored with its content", false, []any{"edit-clock-5", file{"notes", repository.Blob, "text"}, "ops", "version-4"}, ""},
		{"two edit clocks", false, []any{"edit-clock-5", "edit-clock-9", "ops", "version-4"}, "multiple edit lamport times"},
		{"no edit clock", false, []any{"ops", "version-4"}, "lamport edit time is zero"},
		{"two creation clocks", true, []any{"create-clock-1", "create-clock-2", "edit-clock-5", "ops", "version-4"}, "multiple creation lamport times"},
		{"a root commit without a creation clock", true, []any{"edit-clock-5", "ops", "version-4"}, "creation lamport time not set"},
		{"a creation clock on a commit other than the root", false, []any{"create-clock-1", "edit-clock-5", "ops", "version-4"}, "creation lamport time on a non-root commit"},
		{"two format versions", false, []any{"edit-clock-5", "ops", "version-4", "version-5"}, "multiple format versions"},
		{"no format version", false, []any{"edit-clock-5", "ops"}, "unreadable data"},
		{"no ops", false, []any{"edit-clock-5", "version-4"}, "no ops entry"},
		{"a clock with leading zeros", false, []any{"edit-clock-007", "ops", "version-4"}, badNumber},
		{"a clock with a sign", false, []any{"edit-clock-+7", "ops", "version-4"}, badNumber},
		{"a clock in hexadecimal", false, []any{"edit-clock-0x7", "ops", "version-4"}, badNumber},
		{"a clock without digits", false, []any{"edit-clock-", "ops", "version-4"}, badNumber},
		{"an edit clock of 0", true, []any{"create-clock-1", "edit-clock-0", "ops", "version-4"}, badNumber},
		{"a creation clock of 0", true, []any{"create-clock-0", "edit-clock-5", "ops", "version-4"}, badNumber},
		{"a clock of 2^53, beyond the integers", false, []any{"edit-clock-9007199254740992", "ops", "version-4"}, "out of range"},
		{"a format version with a leading zero", false, []any{"edit-clock-5", "ops", "version-04"}, badNumber},
		{"an edit clock pointing to a blob that isn't empty", false, []any{file{"edit-clock-5", repository.Blob, "5"}, "ops", "version-4"}, notEmptyBlob},
		{"a creation clock pointing to a blob that isn't empty", true, []any{file{"create-clock-1", repository.Blob, "1"}, "edit-clock-5", "ops", "version-4"}, notEmptyBlob},
		{"a format version pointing to a blob that isn't empty", false, []any{"edit-clock-5", "ops", file{"version-4", repository.Blob, "4"}}, notEmptyBlob},
		{"an edit clock pointing to the empty tree, which has no bytes either", false, []any{file{"edit-clock-5", repository.Tree, ""}, "ops", "version-4"}, notEmptyBlob},
		{"an edit clock as an executable pointing to the empty blob", false, []any{file{"edit-clock-5", repository.Executable, ""}, "ops", "version-4"}, notEmptyBlob},
		{"a format version as a symbolic link pointing to the empty blob", false, []any{"edit-clock-5", "ops", file{"version-4", repository.Symlink, ""}}, notEmptyBlob},
	}

	for _, c := range cases {
		t.Run(c.note, func(t *testing.T) {
			repo, author, _, resolvers, def := makeTestContext()
			def.FormatVersion = 4

			emptyBlob, err := repo.StoreData(t.Context(), []byte{})
			require.NoError(t, err)
			storePack := func(op Operation) repository.Hash {
				data, err := json.Marshal(&operationPack{Author: author, Operations: []Operation{op}})
				require.NoError(t, err)
				hash, err := repo.StoreData(t.Context(), data)
				require.NoError(t, err)
				return hash
			}

			// the commit is the root, or comes after a valid one
			var ops repository.Hash
			var parents []repository.Hash
			if c.root {
				ops = storePack(newOp1(author, "root"))
			} else {
				root := &operationPack{
					Author:     author,
					Operations: []Operation{newOp1(author, "root")},
					CreateTime: 1,
					EditTime:   1,
				}
				hash, err := root.Write(t.Context(), def, repo)
				require.NoError(t, err)
				parents = append(parents, hash)
				ops = storePack(newOp2(author, "next"))
			}

			var entries []repository.TreeEntry
			for _, e := range c.entries {
				switch e := e.(type) {
				case string:
					hash := emptyBlob
					if e == opsEntryName {
						hash = ops
					}
					entries = append(entries, repository.TreeEntry{ObjectType: repository.Blob, Hash: hash, Name: e})
				case file:
					var hash repository.Hash
					if e.mode == repository.Tree {
						hash, err = repo.StoreTree(t.Context(), nil)
					} else {
						hash, err = repo.StoreData(t.Context(), []byte(e.content))
					}
					require.NoError(t, err)
					entries = append(entries, repository.TreeEntry{ObjectType: e.mode, Hash: hash, Name: e.name})
				}
			}
			tree, err := repo.StoreTree(t.Context(), entries)
			require.NoError(t, err)
			commit, err := repo.StoreCommit(t.Context(), tree, parents...)
			require.NoError(t, err)

			_, _, err = readEntity(t.Context(), def, repo, resolvers, "", commit, false)
			if c.err == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, c.err)
			}
		})
	}
}
