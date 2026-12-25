package registry

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

// TestSnapshots_MakeMapsForNullAndAbsentFields loads, for every service, a
// snapshot whose fields are null and one that has none of them, as an older
// version may have saved them.
func TestSnapshots_MakeMapsForNullAndAbsentFields(t *testing.T) {
	t.Parallel()

	values := validValues(t)

	forEachStorage(t, func(t *testing.T, name string, storageType reflect.Type) {
		t.Helper()

		saved := newStorage(name, storageType)
		fill(reflect.ValueOf(saved).Elem(), values, 0)

		fields := savedFields(t, marshal(t, saved))
		for field := range fields {
			fields[field] = nil
		}

		for _, data := range []string{string(encode(t, fields)), `{}`} {
			loaded := newStorage(name, storageType)

			if err := unmarshaler(t, loaded).UnmarshalJSON([]byte(data)); err != nil {
				t.Fatalf("load %s: %v", data, err)
			}

			if nils := nilMaps(loaded); len(nils) != 0 {
				t.Errorf("nil maps %v after loading %s", nils, data)
			}
		}
	})
}

// TestSnapshots_StartEmptyOnTypeError loads, for every service, snapshots with
// one field of the wrong type among filled ones.
func TestSnapshots_StartEmptyOnTypeError(t *testing.T) {
	t.Parallel()

	values := validValues(t)

	forEachStorage(t, func(t *testing.T, name string, storageType reflect.Type) {
		t.Helper()

		saved := newStorage(name, storageType)
		fill(reflect.ValueOf(saved).Elem(), values, 0)
		data := marshal(t, saved)

		empty := newStorage(name, storageType)
		if err := unmarshaler(t, empty).UnmarshalJSON([]byte(`{}`)); err != nil {
			t.Fatalf("load an empty snapshot: %v", err)
		}

		want := collections(t, marshal(t, empty))

		for field := range savedFields(t, data) {
			fields := savedFields(t, data)
			// A boolean fits none of the fields.
			fields[field] = json.RawMessage(`true`)

			dataDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dataDir, name+".json"), encode(t, fields), 0o600); err != nil {
				t.Fatalf("write snapshot: %v", err)
			}

			loaded := newStorage(name, storageType)

			if err := storage.Load(dataDir, name, unmarshaler(t, loaded)); err == nil {
				t.Fatalf("a snapshot with %s set to true loads", field)
			}

			if got := collections(t, marshal(t, loaded)); got != want {
				t.Errorf("state after %s failed to load = %s, want %s", field, got, want)
			}

			if nils := nilMaps(loaded); len(nils) != 0 {
				t.Errorf("nil maps %v after %s failed to load", nils, field)
			}
		}
	})
}

// collections returns the maps and lists of a snapshot, with times blanked.
func collections(t *testing.T, data []byte) string {
	t.Helper()

	fields := savedFields(t, data)
	maps.DeleteFunc(fields, func(_ string, value json.RawMessage) bool {
		return !bytes.ContainsAny(value[:1], "{[n")
	})

	times := regexp.MustCompile(`"\d{4}-\d\d-\d\dT[^"]*"`)

	return string(times.ReplaceAll(encode(t, fields), []byte(`"time"`)))
}

// savedFields returns the top-level fields of a snapshot.
func savedFields(t *testing.T, data []byte) map[string]json.RawMessage {
	t.Helper()

	var fields map[string]json.RawMessage

	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("read the fields: %v", err)
	}

	return fields
}

func encode(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()

	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	return data
}

// nilMaps returns the names of the saved fields of storage that are nil maps.
func nilMaps(state any) []string {
	var names []string

	v := reflect.ValueOf(state).Elem()

	for i := range v.NumField() {
		field := v.Type().Field(i)

		if field.IsExported() && field.Type.Kind() == reflect.Map && field.Tag.Get("json") != "-" && v.Field(i).IsNil() {
			names = append(names, field.Name)
		}
	}

	return names
}
