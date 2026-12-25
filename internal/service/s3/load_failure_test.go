package s3

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A type error leaves the rest of a snapshot decoded, which must not be served.
func TestNewMemoryStorage_StartsEmptyOnTypeError(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	snapshot := []byte(`{"buckets":{"b":{"name":"b","objects":{},"versioningStatus":1}}}`)

	if err := os.WriteFile(filepath.Join(dataDir, "s3.json"), snapshot, 0o600); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}

	s := NewMemoryStorage(WithDataDir(dataDir))

	buckets, err := s.ListBuckets(t.Context())
	if err != nil || len(buckets) != 0 {
		t.Fatalf("ListBuckets = %v, %v, want none", buckets, err)
	}

	if err := s.CreateBucket(t.Context(), "b"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	if _, err := s.CreateMultipartUpload(t.Context(), "b", "k", nil); err != nil {
		t.Fatalf("CreateMultipartUpload: %v", err)
	}
}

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
