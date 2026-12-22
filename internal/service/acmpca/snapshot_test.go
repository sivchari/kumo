package acmpca

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// untaggedFields returns the fields a snapshot of typ would name after their Go
// identifier.
func untaggedFields(typ reflect.Type, seen map[reflect.Type]bool) []string {
	kind := typ.Kind()
	if kind == reflect.Pointer || kind == reflect.Slice || kind == reflect.Array || kind == reflect.Map {
		return untaggedFields(typ.Elem(), seen)
	}

	if kind != reflect.Struct {
		return nil
	}

	// A type with its own encoding, as time.Time, names no fields.
	if seen[typ] || reflect.PointerTo(typ).Implements(reflect.TypeFor[json.Marshaler]()) && typ != reflect.TypeFor[MemoryStorage]() {
		return nil
	}

	seen[typ] = true

	var untagged []string

	for i := range typ.NumField() {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}

		if name, _, _ := strings.Cut(field.Tag.Get("json"), ","); name == "" {
			untagged = append(untagged, typ.Name()+"."+field.Name)
		}

		untagged = append(untagged, untaggedFields(field.Type, seen)...)
	}

	return untagged
}

func TestMemoryStorage_SnapshotKeys(t *testing.T) {
	t.Parallel()

	// Renaming a Go field must not lose what an earlier snapshot stored.
	if untagged := untaggedFields(reflect.TypeFor[MemoryStorage](), map[reflect.Type]bool{}); len(untagged) > 0 {
		t.Errorf("persisted fields without an explicit key: %v", untagged)
	}
}
