// Package storage provides common storage utilities.
package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// ErrUnreadable is returned on saving over a snapshot that the last Load could
// not read or decode.
var ErrUnreadable = errors.New("storage: snapshot did not load and is left as it is")

// Load reads a JSON snapshot from dataDir/{name}.json and unmarshals it into v.
// Returns nil if the file does not exist.
//
// Any other failure is logged and leaves the file unreadable: nothing in this
// package writes over it until a later Load of it succeeds. That includes an
// empty file, which no save produces, and a link to a missing file, which a save
// would replace. v may have been partly filled.
func Load(dataDir, name string, v json.Unmarshaler) error {
	// A write that has already found the file readable ends before it is judged.
	writeMu.Lock()
	defer writeMu.Unlock()

	path := snapshotPath(dataDir, name)
	err := load(path, v)

	if markLoaded(snapKey{dataDir: dataDir, name: name}, err) {
		slog.Error("failed to load snapshot: the file is left as it is, and changes to this service"+
			" are not saved; restore it from a backup and restart. Removing it instead starts the"+
			" service empty, and for S3 deletes the stored objects",
			"service", name, "path", path, "error", err)
	}

	return err
}

func load(path string, v json.Unmarshaler) error {
	data, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, os.ErrNotExist) {
		// Only a path with nothing at it is a first start.
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
	}

	if err != nil {
		return fmt.Errorf("failed to read snapshot %s: %w", path, err)
	}

	if err := v.UnmarshalJSON(data); err != nil {
		return fmt.Errorf("failed to unmarshal snapshot %s: %w", path, err)
	}

	return nil
}

// Save marshals v to JSON and writes it atomically to dataDir/{name}.json.
// It also clears any pending debounced snapshot for (dataDir, name): callers use
// Save for synchronous, authoritative persistence (e.g. a service's Close), after
// which the background flusher must not resurrect the entry.
//
// An unreadable snapshot is left as it is without an error, as Load has already
// reported it; use SaveNow where the state has to be on disk.
func Save(dataDir, name string, v json.Marshaler) error {
	err := SaveNow(dataDir, name, v)
	if errors.Is(err, ErrUnreadable) {
		return nil
	}

	if err != nil {
		return err
	}

	markClean(dataDir, name)

	return nil
}

func snapshotPath(dataDir, name string) string {
	return filepath.Join(dataDir, name+".json")
}

// writeSnapshot atomically writes data to dataDir/{name}.json WITHOUT creating
// dataDir. The background snapshotter uses it so that a flush which races with the
// removal of dataDir (e.g. a test's t.TempDir cleanup) fails cleanly instead of
// resurrecting the directory. dataDir is established up front in ScheduleSave.
func writeSnapshot(dataDir, name string, data []byte) error {
	path := snapshotPath(dataDir, name)
	tmp := path + ".tmp"

	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("failed to write temporary snapshot %s: %w", tmp, err)
	}

	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("failed to rename snapshot %s to %s: %w", tmp, path, err)
	}

	return nil
}
