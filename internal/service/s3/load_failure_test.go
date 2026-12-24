package s3

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A snapshot that does not load holds the only record of the object bodies on
// disk: saving the state that was loaded instead would delete them as orphans.
func TestMemoryStorage_Close_KeepsBlobsOfUnreadableSnapshot(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	path := filepath.Join(dataDir, "s3.json")

	first := NewMemoryStorage(WithDataDir(dataDir))
	if err := first.CreateBucket(t.Context(), "b"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	if _, err := first.PutObject(t.Context(), "b", "k", bytes.NewReader([]byte("the only copy")), nil); err != nil {
		t.Fatalf("PutObject: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if err := os.WriteFile(path, []byte(`{"buckets":`), 0o600); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	second := NewMemoryStorage(WithDataDir(dataDir))
	if err := second.CreateBucket(t.Context(), "other"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	if err := second.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	blobs, err := os.ReadDir(filepath.Join(dataDir, objectsDir))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}

	if len(blobs) != 1 {
		t.Errorf("blobs = %d, want the one of the unloaded object", len(blobs))
	}

	if got, err := os.ReadFile(filepath.Clean(path)); err != nil || string(got) != `{"buckets":` {
		t.Errorf("snapshot = %q, %v, want it left as it was", got, err)
	}
}
