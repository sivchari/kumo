package ds

import (
	"math"
	"testing"
)

// The SDK cannot send a Limit beyond int32, so the integration tests cannot
// reach the values whose page end overflows int.
func TestDescribeDirectories_HugeLimitWithNextToken(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()

	for _, name := range []string{"a.example.com", "b.example.com"} {
		if _, err := storage.CreateDirectory(t.Context(), &CreateDirectoryRequest{Name: name}); err != nil {
			t.Fatal(err)
		}
	}

	all, _, err := storage.DescribeDirectories(t.Context(), nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}

	page, next, err := storage.DescribeDirectories(t.Context(), nil, math.MaxInt, all[1].DirectoryID)
	if err != nil {
		t.Fatal(err)
	}

	if len(page) != 1 || next != "" {
		t.Errorf("got %d directories and token %q, want the last one", len(page), next)
	}
}

func TestDescribeSnapshots_HugeLimitWithNextToken(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()

	directory, err := storage.CreateDirectory(t.Context(), &CreateDirectoryRequest{Name: "a.example.com"})
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"one", "two"} {
		if _, err := storage.CreateSnapshot(t.Context(), directory.DirectoryID, name); err != nil {
			t.Fatal(err)
		}
	}

	all, _, err := storage.DescribeSnapshots(t.Context(), "", nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}

	page, next, err := storage.DescribeSnapshots(t.Context(), "", nil, math.MaxInt, all[1].SnapshotID)
	if err != nil {
		t.Fatal(err)
	}

	if len(page) != 1 || next != "" {
		t.Errorf("got %d snapshots and token %q, want the last one", len(page), next)
	}
}
