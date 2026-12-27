package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// marshalFunc adapts a function to json.Marshaler.
type marshalFunc func() ([]byte, error)

func (f marshalFunc) MarshalJSON() ([]byte, error) { return f() }

// writers are the ways a snapshot gets written; each starts one and returns
// without waiting for it.
func writers() map[string]func(dataDir, name string, v json.Marshaler, done chan<- error) {
	return map[string]func(string, string, json.Marshaler, chan<- error){
		"SaveNow": func(dataDir, name string, v json.Marshaler, done chan<- error) {
			go func() { done <- SaveNow(dataDir, name, v) }()
		},
		"Save": func(dataDir, name string, v json.Marshaler, done chan<- error) {
			go func() { done <- Save(dataDir, name, v) }()
		},
		"scheduled": func(dataDir, name string, v json.Marshaler, done chan<- error) {
			ScheduleSave(dataDir, name, v.MarshalJSON)

			go func() {
				FlushSnapshots()
				done <- nil
			}()
		},
	}
}

func readSnapshot(t *testing.T, dataDir, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Clean(filepath.Join(dataDir, name+".json")))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("read snapshot: %v", err)
	}

	return string(data)
}

// A tick lists what is due before it writes, so a Save can come between the two,
// and after it a reload by the next instance.
func TestFlushOrRetry_SkipsWhatWasSavedSinceItWasListed(t *testing.T) {
	dataDir := t.TempDir()
	key := snapKey{dataDir: dataDir, name: "listed"}

	ScheduleSave(dataDir, "listed", json.RawMessage(`"older"`).MarshalJSON)

	if !slices.Contains(dueSnapshots(), key) {
		t.Fatal("the scheduled write is not due")
	}

	if err := Save(dataDir, "listed", json.RawMessage(`"final"`)); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if err := Load(dataDir, "listed", &json.RawMessage{}); err != nil {
		t.Fatalf("Load: %v", err)
	}

	flushOrRetry(key)

	if got := readSnapshot(t, dataDir, "listed"); got != `"final"` {
		t.Errorf("snapshot = %s, want \"final\"", got)
	}
}

// A Save that fails has not made the last write, so what is scheduled stays.
func TestSave_FailureDropsNothing(t *testing.T) {
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, "failed.json")

	// A directory in the way of the file fails the write.
	if err := os.Mkdir(path, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	ScheduleSave(dataDir, "failed", json.RawMessage(`"scheduled"`).MarshalJSON)

	if err := Save(dataDir, "failed", json.RawMessage(`"final"`)); err == nil {
		t.Fatal("Save succeeded")
	}

	if err := os.Remove(path); err != nil {
		t.Fatalf("remove: %v", err)
	}

	assertFlushed := func(want string) {
		t.Helper()

		FlushSnapshots()

		if got := readSnapshot(t, dataDir, "failed"); got != want {
			t.Errorf("snapshot = %s, want %s", got, want)
		}
	}

	assertFlushed(`"scheduled"`)

	ScheduleSave(dataDir, "failed", json.RawMessage(`"next"`).MarshalJSON)
	assertFlushed(`"next"`)
}

func TestSaveNow_WritesBeforeReturning(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "not-there-yet")

	if err := SaveNow(dataDir, "now", marshalFunc(func() ([]byte, error) { return []byte(`1`), nil })); err != nil {
		t.Fatalf("SaveNow: %v", err)
	}

	if got := readSnapshot(t, dataDir, "now"); got != `1` {
		t.Errorf("snapshot = %q, want 1", got)
	}
}

func TestSaveNow_MarshalError(t *testing.T) {
	dataDir := t.TempDir()
	refused := errors.New("refused")

	err := SaveNow(dataDir, "broken", marshalFunc(func() ([]byte, error) { return nil, refused }))
	if !errors.Is(err, refused) {
		t.Errorf("SaveNow error = %v, want %v", err, refused)
	}

	if got := readSnapshot(t, dataDir, "broken"); got != "" {
		t.Errorf("snapshot = %q, want none", got)
	}
}

// Every writer has to hold writeMu from marshalling on, or an older state could
// be written after a newer one.
func TestSnapshotWriters_MarshalUnderTheWriteLock(t *testing.T) {
	for writer, start := range writers() {
		t.Run(writer, func(t *testing.T) {
			done := make(chan error)
			locked := make(chan bool, 1)

			start(t.TempDir(), "locked-"+writer, marshalFunc(func() ([]byte, error) {
				free := writeMu.TryLock()
				if free {
					writeMu.Unlock()
				}

				locked <- !free

				return []byte(`1`), nil
			}), done)

			if !<-locked {
				t.Error("marshalled without holding the write lock")
			}

			if err := <-done; err != nil {
				t.Errorf("write: %v", err)
			}
		})
	}
}

// A state taken while another write is under way reaches the disk after it.
func TestSaveNow_WritesAfterTheWriteUnderWay(t *testing.T) {
	for writer, start := range writers() {
		t.Run(writer, func(t *testing.T) {
			dataDir, name := t.TempDir(), "order-"+writer
			started, release := make(chan struct{}), make(chan struct{})
			olderDone, newerDone := make(chan error), make(chan error)

			start(dataDir, name, marshalFunc(func() ([]byte, error) {
				close(started)
				<-release

				return []byte(`"older"`), nil
			}), olderDone)

			<-started

			go func() {
				newerDone <- SaveNow(dataDir, name, marshalFunc(func() ([]byte, error) {
					if got := readSnapshot(t, dataDir, name); got != `"older"` {
						t.Errorf("snapshot when the newer state is taken = %q, want the older one", got)
					}

					return []byte(`"newer"`), nil
				}))
			}()

			close(release)

			for _, done := range []chan error{olderDone, newerDone} {
				if err := <-done; err != nil {
					t.Errorf("write: %v", err)
				}
			}

			if got := readSnapshot(t, dataDir, name); got != `"newer"` {
				t.Errorf("snapshot = %q, want the newer state", got)
			}
		})
	}
}
