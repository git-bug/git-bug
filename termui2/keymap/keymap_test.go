package keymap

import (
	"maps"
	"reflect"
	"testing"

	"charm.land/bubbles/v2/key"
	"github.com/stretchr/testify/require"
)

func TestNoKeyDoesTwoThings(t *testing.T) {
	// bindings returns the bindings of a keymap, and those of the keymaps it
	// holds, by the path of their field.
	var bindings func(v reflect.Value, path string) map[string]key.Binding
	bindings = func(v reflect.Value, path string) map[string]key.Binding {
		res := map[string]key.Binding{}
		for i := range v.NumField() {
			field := path + "." + v.Type().Field(i).Name
			switch f := v.Field(i).Interface().(type) {
			case key.Binding:
				if f.Enabled() {
					res[field] = f
				}
			default:
				maps.Copy(res, bindings(v.Field(i), field))
			}
		}
		return res
	}

	contexts := map[string][]any{
		"list of the bugs":   {Global, BugList},
		"list of the boards": {Global, BoardList},
		"identity":           {Global, Identity},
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
