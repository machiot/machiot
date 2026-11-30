package msg

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// StrictUnmarshal decodes JSON into v. When v points to a struct, only
// top-level keys that exactly equal a field's JSON name are decoded; any other
// key, including one that differs only in case, is ignored (protocol §2).
// encoding/json alone would match keys case-insensitively. Nested structs are
// strict only if they decode through StrictUnmarshal themselves (as PinState
// does). Other targets decode with json.Unmarshal.
func StrictUnmarshal(data []byte, v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
		return json.Unmarshal(data, v)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	names := jsonNames(rv.Elem().Type())
	for k := range raw {
		if !names[k] {
			delete(raw, k)
		}
	}
	exact, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(exact, v)
}

// StrictUnmarshalReject is StrictUnmarshal for input that must be exact: a
// top-level key that is not exactly one of v's JSON field names is an error,
// not ignored. The error names the first such key in sorted order. Non-struct
// targets decode with json.Unmarshal.
func StrictUnmarshalReject(data []byte, v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
		return json.Unmarshal(data, v)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	names := jsonNames(rv.Elem().Type())
	var unknown []string
	for k := range raw {
		if !names[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf("unknown key %q", unknown[0])
	}
	return json.Unmarshal(data, v)
}

// jsonNames returns the JSON key of every exported field of struct type t.
func jsonNames(t reflect.Type) map[string]bool {
	names := map[string]bool{}
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		names[name] = true
	}
	return names
}
