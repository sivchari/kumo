package dynamodb

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// snapshotCopies returns the contents of the copies kept of dir's snapshot.
func snapshotCopies(t *testing.T, dir string) map[string]string {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join(dir, snapshotName+".json.before-drop-*"))
	if err != nil {
		t.Fatalf("Glob() error = %v", err)
	}

	copies := make(map[string]string, len(paths))

	for _, path := range paths {
		data, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}

		copies[path] = string(data)
	}

	return copies
}

// openAndClose loads the storage of dir and saves it again.
func openAndClose(t *testing.T, dir string) {
	t.Helper()

	s := NewMemoryStorage("", WithDataDir(dir))
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestReportDroppedItems_StopsSavingWithoutCopy(t *testing.T) {
	t.Parallel()

	s := &MemoryStorage{
		dataDir: filepath.Join(t.TempDir(), "missing"),
		dropped: []droppedItem{{table: testKeyTable}},
	}

	s.reportDroppedItems()

	if s.dataDir != "" {
		t.Errorf("dataDir = %q, want saving turned off", s.dataDir)
	}
}

// Not parallel: it replaces the default logger.
func TestNewMemoryStorage_KeepsCopyOfSnapshotWithDroppedItems(t *testing.T) {
	var logs bytes.Buffer

	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	one, other := "1", "1.00"
	colliding := map[string]Item{
		"N:1":    {testKeyHash: {N: &one}, testKeyMarker: {S: &one}},
		"N:1.00": {testKeyHash: {N: &other}, testKeyMarker: {S: &other}},
	}
	dir := writeSnapshotOfItems(t, "N", colliding)
	path := filepath.Clean(filepath.Join(dir, snapshotName+".json"))

	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	openAndClose(t, dir)

	first := snapshotCopies(t, dir)
	if len(first) != 1 {
		t.Fatalf("kept %d copies, want 1", len(first))
	}

	for copied, data := range first {
		if data != string(original) {
			t.Errorf("copy = %s, want the snapshot as it was: %s", data, original)
		}

		// The item of the table and the item of the backup.
		if got := strings.Count(logs.String(), "snapshot_copy="+copied); got != 2 {
			t.Errorf("warnings naming the copy = %d, want 2 in %s", got, logs.String())
		}
	}

	if got := strings.Count(logs.String(), "backup=nightly"); got != 1 {
		t.Errorf("warnings naming the backup = %d, want 1 in %s", got, logs.String())
	}

	// What was saved has nothing left to drop.
	openAndClose(t, dir)

	if got := snapshotCopies(t, dir); len(got) != 1 {
		t.Fatalf("kept %d copies after reloading the saved state, want 1", len(got))
	}

	// A later drop must not replace the earlier copy.
	again := writeSnapshotOfItems(t, "N", colliding)
	if err := os.Rename(filepath.Join(again, snapshotName+".json"), path); err != nil {
		t.Fatalf("Rename() error = %v", err)
	}

	openAndClose(t, dir)

	if got := snapshotCopies(t, dir); len(got) != 2 {
		t.Fatalf("kept %d copies after dropping again, want 2", len(got))
	}
}
