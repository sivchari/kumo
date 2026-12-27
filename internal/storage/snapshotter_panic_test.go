package storage

import "testing"

// snapshotDirty reports whether key waits for another flush.
func snapshotDirty(key snapKey) bool {
	snapMu.Lock()
	defer snapMu.Unlock()

	e := snapEntries[key]

	return e != nil && e.dirty
}

// flushDue writes key as a tick would with marshal scheduled for it.
func flushDue(key snapKey, marshal Marshaler) {
	snapMu.Lock()
	snapEntries[key] = &snapshotEntry{marshal: marshal, dirty: true}
	snapMu.Unlock()

	flushOrRetry(key)
}

// The test calls flushOrRetry itself, so that the background loop other tests
// may have started cannot take the job from it.
func TestFlushOrRetry_PanicKeepsTheSnapshot(t *testing.T) {
	key := snapKey{dataDir: t.TempDir(), name: "panicking"}

	flushDue(key, func() ([]byte, error) { return []byte(`"good"`), nil })

	t.Cleanup(func() {
		snapMu.Lock()
		defer snapMu.Unlock()

		delete(snapEntries, key)
	})

	flushDue(key, func() ([]byte, error) { panic("marshal bug") })

	if got := readSnapshot(t, key.dataDir, key.name); got != `"good"` {
		t.Errorf("snapshot = %q, want %q", got, `"good"`)
	}

	if snapshotDirty(key) {
		t.Error("the entry is dirty, want no retry of the state that panicked")
	}

	// The write lock is free, so the next change is saved. This would hang
	// otherwise.
	flushDue(key, func() ([]byte, error) { return []byte(`"later"`), nil })

	if got := readSnapshot(t, key.dataDir, key.name); got != `"later"` {
		t.Errorf("snapshot after the next change = %q, want %q", got, `"later"`)
	}
}
