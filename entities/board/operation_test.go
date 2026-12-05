package board

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/entity/dag/dagtest"
	"github.com/git-bug/git-bug/repository"
)

func TestOperations(t *testing.T) {
	repo := repository.NewMockRepoClock()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)

	unix := time.Now().Unix()

	target := entity.DeriveId([]byte("target"))
	column := entity.DeriveId([]byte("column"))
	bug := Reference{Namespace: "bugs", Id: entity.DeriveId([]byte("bug"))}
	name, position, ordered, notOrdered := "Doing", "a0V", true, false
	empty, invalid := "", entity.Id("invalid")

	// makers build one operation of each type and form, for any author and time
	makers := []func(author identity.Interface, unixTime int64) Operation{
		func(a identity.Interface, u int64) Operation { return NewCreateOp(a, u, "title", "description") },
		func(a identity.Interface, u int64) Operation { return NewCreateOp(a, u, "title", "") },
		func(a identity.Interface, u int64) Operation { return NewSetTitleOp(a, u, "title") },
		func(a identity.Interface, u int64) Operation { return NewSetDescriptionOp(a, u, "description") },
		func(a identity.Interface, u int64) Operation { return NewSetDescriptionOp(a, u, "") },
		func(a identity.Interface, u int64) Operation { return NewAddColumnOp(a, u, "Backlog", "a0", true) },
		func(a identity.Interface, u int64) Operation { return NewAddColumnOp(a, u, "Done", "a1", false) },
		func(a identity.Interface, u int64) Operation { return NewEditColumnOp(a, u, target, &name, nil, nil) },
		func(a identity.Interface, u int64) Operation {
			return NewEditColumnOp(a, u, target, nil, &position, nil)
		},
		func(a identity.Interface, u int64) Operation {
			return NewEditColumnOp(a, u, target, nil, nil, &notOrdered)
		},
		func(a identity.Interface, u int64) Operation {
			return NewEditColumnOp(a, u, target, &name, &position, &ordered)
		},
		func(a identity.Interface, u int64) Operation { return NewRemoveColumnOp(a, u, target) },
		func(a identity.Interface, u int64) Operation { return NewAddItemDraftOp(a, u, "title", column, "a0") },
		func(a identity.Interface, u int64) Operation { return NewAddItemDraftOp(a, u, "title", "", "a0") },
		func(a identity.Interface, u int64) Operation { return NewAddItemEntityOp(a, u, bug, column, "a0") },
		func(a identity.Interface, u int64) Operation { return NewAddItemEntityOp(a, u, bug, "", "a0") },
		func(a identity.Interface, u int64) Operation { return NewMoveItemOp(a, u, target, nil, "a0") },
		func(a identity.Interface, u int64) Operation {
			return NewMoveItemOp(a, u, target, new(entity.Id), "a0")
		},
		func(a identity.Interface, u int64) Operation { return NewMoveItemOp(a, u, target, &column, "a0") },
		func(a identity.Interface, u int64) Operation { return NewRemoveItemOp(a, u, target) },
		func(a identity.Interface, u int64) Operation { return NewEditDraftOp(a, u, target, "title") },
		func(a identity.Interface, u int64) Operation { return NewConvertDraftOp(a, u, target, bug) },
		func(a identity.Interface, u int64) Operation {
			return NewSetMetadataOp(a, u, target, map[string]string{"key": "value"})
		},
	}

	t.Run("validate", func(t *testing.T) {
		for i, maker := range makers {
			require.NoError(t, maker(rene, unix).Validate(), i)
		}

		// the longest text, counted as code points: é is 2 bytes in UTF-8
		long := strings.Repeat("é", maxTitleLength)
		longDescription := strings.Repeat("é", maxDescriptionLength)
		longName := strings.Repeat("é", maxNameLength)
		require.NoError(t, NewCreateOp(rene, unix, long, longDescription).Validate())
		require.NoError(t, NewAddColumnOp(rene, unix, longName, "a0", false).Validate())
		require.NoError(t, NewAddItemEntityOp(rene, unix, Reference{Namespace: longName, Id: bug.Id}, column, "a0").Validate())
		tooLong, tooLongDescription, tooLongName := long+"é", longDescription+"é", longName+"é"

		bad := []Operation{
			// opbase
			&CreateOperation{OpBase: dag.NewOpBase(CreateOp, rene, 0), Title: "title"},
			&CreateOperation{OpBase: dag.NewOpBase(SetTitleOp, rene, unix), Title: "title"},

			NewCreateOp(rene, unix, "", ""),
			NewCreateOp(rene, unix, "multi\nline", ""),
			NewCreateOp(rene, unix, "title\u001b", ""),
			NewCreateOp(rene, unix, "title", "multi\nline"),
			NewCreateOp(rene, unix, tooLong, ""),
			NewCreateOp(rene, unix, "title", tooLongDescription),
			NewSetTitleOp(rene, unix, ""),
			NewSetTitleOp(rene, unix, "multi\nline"),
			NewSetTitleOp(rene, unix, tooLong),
			NewSetDescriptionOp(rene, unix, "multi\nline"),
			NewSetDescriptionOp(rene, unix, tooLongDescription),

			NewAddColumnOp(rene, unix, "", "a0", false),
			NewAddColumnOp(rene, unix, "multi\nline", "a0", false),
			NewAddColumnOp(rene, unix, "Backlog", "", false),
			NewAddColumnOp(rene, unix, "Backlog", "a00", false),
			NewAddColumnOp(rene, unix, tooLongName, "a0", false),
			NewEditColumnOp(rene, unix, target, nil, nil, nil),
			NewEditColumnOp(rene, unix, invalid, &name, nil, nil),
			NewEditColumnOp(rene, unix, "", &name, nil, nil),
			NewEditColumnOp(rene, unix, target, &empty, nil, nil),
			NewEditColumnOp(rene, unix, target, nil, &empty, nil),
			NewEditColumnOp(rene, unix, target, &tooLongName, nil, nil),
			NewRemoveColumnOp(rene, unix, invalid),
			NewRemoveColumnOp(rene, unix, ""),

			NewAddItemDraftOp(rene, unix, "", column, "a0"),
			NewAddItemDraftOp(rene, unix, "multi\nline", column, "a0"),
			NewAddItemDraftOp(rene, unix, "title", invalid, "a0"),
			NewAddItemDraftOp(rene, unix, "title", column, "a"),
			NewAddItemDraftOp(rene, unix, tooLong, column, "a0"),
			NewAddItemEntityOp(rene, unix, Reference{}, column, "a0"),
			NewAddItemEntityOp(rene, unix, Reference{Namespace: "bugs"}, column, "a0"),
			NewAddItemEntityOp(rene, unix, Reference{Namespace: "bugs", Id: invalid}, column, "a0"),
			NewAddItemEntityOp(rene, unix, Reference{Id: bug.Id}, column, "a0"),
			NewAddItemEntityOp(rene, unix, Reference{Namespace: "multi\nline", Id: bug.Id}, column, "a0"),
			NewAddItemEntityOp(rene, unix, Reference{Namespace: tooLongName, Id: bug.Id}, column, "a0"),
			NewAddItemEntityOp(rene, unix, bug, invalid, "a0"),
			NewAddItemEntityOp(rene, unix, bug, column, ""),
			NewMoveItemOp(rene, unix, invalid, nil, "a0"),
			NewMoveItemOp(rene, unix, "", nil, "a0"),
			NewMoveItemOp(rene, unix, target, &invalid, "a0"),
			NewMoveItemOp(rene, unix, target, nil, ""),
			NewRemoveItemOp(rene, unix, invalid),
			NewEditDraftOp(rene, unix, invalid, "title"),
			NewEditDraftOp(rene, unix, target, ""),
			NewEditDraftOp(rene, unix, target, "multi\nline"),
			NewEditDraftOp(rene, unix, target, tooLong),
			NewConvertDraftOp(rene, unix, invalid, bug),
			NewConvertDraftOp(rene, unix, target, Reference{}),
			NewConvertDraftOp(rene, unix, target, Reference{Namespace: "bugs", Id: invalid}),
			NewConvertDraftOp(rene, unix, target, Reference{Namespace: tooLongName, Id: bug.Id}),
		}
		for i, op := range bad {
			require.Error(t, op.Validate(), i)
		}
	})

	t.Run("serialize", func(t *testing.T) {
		for _, maker := range makers {
			dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (Operation, entity.Resolvers) {
				return maker(author, unixTime), nil
			})
		}
	})

	t.Run("decode", func(t *testing.T) {
		// decode reads the JSON of an operation, made of the common fields and of
		// the given members
		decode := func(members string) dag.Operation {
			raw := `{"timestamp":1609459200,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAAA",` + members + `}`
			op, err := operationUnmarshaler(t.Context(), json.RawMessage(raw), nil)
			require.NoError(t, err)
			return op
		}
		id := `"` + target.String() + `"`

		// the column of a move: absent or null to keep it, the empty string for
		// none, or an id
		for _, members := range []string{
			`"type":9,"item":` + id + `,"position":"a0"`,
			`"type":9,"item":` + id + `,"column":null,"position":"a0"`,
		} {
			op := decode(members)
			require.NoError(t, op.Invalid())
			require.Nil(t, op.(*MoveItemOperation).Column)
		}

		op := decode(`"type":9,"item":` + id + `,"column":"","position":"a0"`)
		require.NoError(t, op.Invalid())
		require.Equal(t, new(entity.Id), op.(*MoveItemOperation).Column)

		op = decode(`"type":9,"item":` + id + `,"column":` + id + `,"position":"a0"`)
		require.NoError(t, op.Invalid())
		require.Equal(t, target, *op.(*MoveItemOperation).Column)
		require.Equal(t, target, op.(*MoveItemOperation).Item)
		require.Equal(t, "a0", op.(*MoveItemOperation).Position)

		require.Error(t, decode(`"type":9,"item":`+id+`,"column":12,"position":"a0"`).Invalid())

		// a required member whose zero value is valid is not absent, nor null
		for _, members := range []string{
			`"type":1,"title":"Roadmap"`,
			`"type":1,"title":"Roadmap","description":null`,
			`"type":3`,
			`"type":4,"name":"Backlog","position":"a0"`,
			`"type":4,"name":"Backlog","position":"a0","priority_ordered":null`,
			`"type":7,"title":"title","position":"a0"`,
			`"type":7,"title":"title","column":null,"position":"a0"`,
			`"type":8,"namespace":"bugs","entity":` + id + `,"position":"a0"`,
			`"type":8,"namespace":"bugs","entity":` + id + `,"column":null,"position":"a0"`,
		} {
			require.ErrorContains(t, decode(members).Invalid(), "missing member", members)
		}

		// an absent member leaves the value of the column as it is
		op = decode(`"type":5,"column":` + id + `,"priority_ordered":false`)
		require.NoError(t, op.Invalid())
		edit := op.(*EditColumnOperation)
		require.Nil(t, edit.Name)
		require.Nil(t, edit.Position)
		require.Equal(t, &notOrdered, edit.PriorityOrdered)

		// a member that this client doesn't know is ignored
		op = decode(`"type":4,"name":"Backlog","position":"a0","priority_ordered":false,"color":"#ff0000"`)
		require.NoError(t, op.Invalid())
		require.Equal(t, "Backlog", op.(*AddColumnOperation).Name)

		// and so is an operation of a type that it doesn't know
		op = decode(`"type":1000,"whatever":true`)
		require.IsType(t, &dag.UnknownOperation[*Snapshot]{}, op)
	})

	t.Run("edit of an unknown property of a column", func(t *testing.T) {
		snap := &Snapshot{}
		NewCreateOp(rene, unix, "Roadmap", "").Apply(snap)
		add := NewAddColumnOp(rene, unix, "Backlog", "a0", true)
		add.Apply(snap)
		want := slices.Clone(snap.Columns)

		// editColumn decodes a column edit with only this member besides the column
		editColumn := func(member string) Operation {
			raw := `{"type":5,"timestamp":1609459200,"nonce":"AAAAAAAAAAAAAAAAAAAAAAAAAAAA","column":"` + add.Id().String() + `",` + member + `}`
			op, err := operationUnmarshaler(t.Context(), json.RawMessage(raw), nil)
			require.NoError(t, err)
			return authored(op, rene).(Operation)
		}

		// a member that this client doesn't know: valid, and changes nothing that
		// this client knows
		edit := editColumn(`"color":"#ff0000"`)
		require.NoError(t, edit.Validate())
		edit.Apply(snap)
		require.Equal(t, want, snap.Columns)

		// null is absent, even for a member that this client doesn't know
		require.ErrorContains(t, editColumn(`"color":null`).Validate(), "nothing to change")
	})
}

// authored gives op an author, keeping what it decoded: a read takes the author
// from the operation pack, which the JSON of an operation doesn't hold.
func authored(op dag.Operation, author identity.Interface) dag.Operation {
	base := reflect.ValueOf(op).Elem().FieldByName("OpBase").Addr().Interface().(*dag.OpBase)
	withAuthor := dag.NewOpBase(base.OperationType, author, base.UnixTime)
	withAuthor.Nonce, withAuthor.Metadata = base.Nonce, base.Metadata
	*base = withAuthor
	return op
}

func TestValidityExamples(t *testing.T) {
	repo := repository.NewMockRepoClock()
	rene, err := identity.NewIdentity(repo, "René Descartes", "rene@descartes.fr")
	require.NoError(t, err)

	// the validity examples of the spec, see the spec vectors in TestBoard. Each
	// one is completed with the common members it doesn't set.
	type example struct {
		Op   map[string]json.RawMessage `json:"op"`
		Note string                     `json:"note"`
	}
	var vectors struct {
		Examples struct {
			Common  map[string]json.RawMessage `json:"common"`
			Valid   []example                  `json:"valid"`
			Invalid []example                  `json:"invalid"`
		} `json:"validity_examples"`
	}
	data, err := os.ReadFile(filepath.Join("testdata", "board.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &vectors))
	examples := vectors.Examples
	require.NotEmpty(t, examples.Valid)
	require.NotEmpty(t, examples.Invalid)

	// judge returns why the operation of an example is invalid, nil if it is valid
	judge := func(members map[string]json.RawMessage) error {
		for name, value := range examples.Common {
			if _, ok := members[name]; !ok {
				members[name] = value
			}
		}
		raw, err := json.Marshal(members)
		require.NoError(t, err)

		op, err := operationUnmarshaler(t.Context(), raw, nil)
		require.NoError(t, err)
		if err := op.Invalid(); err != nil {
			// an operation that can't be decoded is flagged invalid already, which
			// giving it an author would lose
			return err
		}
		return authored(op, rene).Validate()
	}

	for _, example := range examples.Valid {
		t.Run("valid: "+example.Note, func(t *testing.T) {
			require.NoError(t, judge(example.Op))
		})
	}
	for _, example := range examples.Invalid {
		t.Run("invalid: "+example.Note, func(t *testing.T) {
			require.Error(t, judge(example.Op))
		})
	}
}
