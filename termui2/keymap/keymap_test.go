package keymap

import (
	"reflect"
	"testing"

	"charm.land/bubbles/v2/key"
	"github.com/stretchr/testify/require"
)

func TestNoKeyDoesTwoThings(t *testing.T) {
	contexts := map[string][]any{
		"list of the bugs":   {Global, BugList},
		"list of the boards": {Global, BoardList},
		"bug":                {Global, Bug},
		"board":              {Global, Board},
		"picker":             {Picker},
		"prompt":             {Prompt},
		"confirmation":       {Confirm},
	}
	for name, keymaps := range contexts {
		t.Run(name, func(t *testing.T) {
			owners := map[string]string{}
			for _, km := range keymaps {
				for field, b := range bindings(reflect.ValueOf(km), reflect.TypeOf(km).Name()) {
					for _, k := range b.Keys() {
						require.NotContains(t, owners, k, "%q is %s and %s", k, owners[k], field)
						owners[k] = field
					}
				}
			}
		})
	}
}

// bindings returns the bindings of a keymap, and those of the keymaps it holds,
// by the path of their field.
func bindings(v reflect.Value, path string) map[string]key.Binding {
	res := map[string]key.Binding{}
	for i := range v.NumField() {
		field := path + "." + v.Type().Field(i).Name
		switch f := v.Field(i).Interface().(type) {
		case key.Binding:
			if f.Enabled() {
				res[field] = f
			}
		default:
			for k, b := range bindings(v.Field(i), field) {
				res[k] = b
			}
		}
	}
	return res
}
