package ssm

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// overwrite puts the value "new" over each of the parameters.
func overwrite(t *testing.T, storage *MemoryStorage, names ...string) {
	t.Helper()

	for _, name := range names {
		if _, err := storage.PutParameter(t.Context(), &PutParameterRequest{Name: name, Value: "new", Overwrite: true}); err != nil {
			t.Fatalf("PutParameter(%q): %v", name, err)
		}
	}
}

// A snapshot written before versions were kept loads, and its parameters read
// back, names that are now refused included.
func TestNewMemoryStorage_SnapshotWithoutHistory(t *testing.T) {
	t.Parallel()

	const snapshot = `{
	"parameters": {
		"/old/param": {"Name":"/old/param","Type":"String","Value":"third","Version":3,
			"LastModifiedDate":"2026-01-02T03:04:05Z","ARN":"arn:aws:ssm:us-east-1:000000000000:parameter/old/param",
			"DataType":"text","Tier":"Standard","Description":"kept","KeyID":""},
		"aws old:name": {"Name":"aws old:name","Type":"String","Value":"odd","Version":1,
			"LastModifiedDate":"2026-01-02T03:04:05Z","ARN":"arn:aws:ssm:us-east-1:000000000000:parameter/aws old:name",
			"DataType":"text","Tier":"Standard","Description":"","KeyID":""}
	},
	"tags": {}
}`

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ssm.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	storage := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() {
		if err := storage.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	want := func(reference, value string) {
		t.Helper()

		got, err := storage.GetParameter(t.Context(), reference)
		if err != nil {
			t.Fatalf("GetParameter(%q): %v", reference, err)
		}

		if got.Value != value {
			t.Errorf("GetParameter(%q) = %q, want %q", reference, got.Value, value)
		}
	}

	want("/old/param", "third")
	want("/old/param:3", "third")
	want("aws old:name", "odd")

	_, err := storage.GetParameter(t.Context(), "/old/param:2")

	var refused *ParameterError
	if !errors.As(err, &refused) || refused.Type != ErrParameterVersionNotFound {
		t.Errorf("GetParameter of a version from before = %v, want %s", err, ErrParameterVersionNotFound)
	}

	overwrite(t, storage, "/old/param", "aws old:name")
	want("/old/param:3", "third")
	want("/old/param:4", "new")
	want("aws old:name", "new")
	want("aws old:name:1", "odd")
}
