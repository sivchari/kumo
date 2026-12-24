package storage

import "testing"

// snapshotDirty reports whether key waits for another flush.
func snapshotDirty(key snapKey) bool {
	snapMu.Lock()
	defer snapMu.Unlock()

	e := snapEntries[key]

	return e != nil && e.dirty
}

// The test calls flushOrRetry itself, so that the background loop other tests
// may have started cannot take the job from it.
func TestFlushOrRetry_PanicKeepsTheSnapshot(t *testing.T) {
	key := snapKey{dataDir: t.TempDir(), name: "panicking"}

	flushOrRetry(key, func() ([]byte, error) { return []byte(`"good"`), nil })

	snapMu.Lock()
	snapEntries[key] = &snapshotEntry{}
	snapMu.Unlock()

	t.Cleanup(func() {
		snapMu.Lock()
		defer snapMu.Unlock()

		delete(snapEntries, key)
	})

	flushOrRetry(key, func() ([]byte, error) { panic("marshal bug") })

	if got := readSnapshot(t, key.dataDir, key.name); got != `"good"` {
		t.Errorf("snapshot = %q, want %q", got, `"good"`)
	}

	if snapshotDirty(key) {
		t.Error("the entry is dirty, want no retry of the state that panicked")
	}

	// The write lock is free, so the next change is saved. This would hang
	// otherwise.
	flushOrRetry(key, func() ([]byte, error) { return []byte(`"later"`), nil })

	if got := readSnapshot(t, key.dataDir, key.name); got != `"later"` {
		t.Errorf("snapshot after the next change = %q, want %q", got, `"later"`)
	}
}
