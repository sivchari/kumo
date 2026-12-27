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
// A Load also allows saves to be scheduled again after a Save.
//
// Any other failure is logged and leaves the file unreadable: nothing in this
// package writes over it until a later Load of it succeeds. That includes an
// empty file, which no save produces, and a link to a missing file, which a save
// would replace.
//
// A v that failed to unmarshal is emptied again, so that no part of a snapshot
// is served as the saved state. v.UnmarshalJSON must therefore accept null for
// every top-level field and make anew the maps that it needs.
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
		discard(v, data)

		return fmt.Errorf("failed to unmarshal snapshot %s: %w", path, err)
	}

	return nil
}

// discard empties v after it failed to unmarshal data, which leaves in v what
// was decoded before and around the error.
//
// It has v load the fields of data again, each as null: that drops the maps,
// slices and pointers that were filled, without replacing v or copying its
// lock. Numbers, strings and booleans keep what was read.
func discard(v json.Unmarshaler, data []byte) {
	var fields map[string]json.RawMessage

	// Nothing is decoded from data that is not an object.
	if json.Unmarshal(data, &fields) != nil {
		return
	}

	for name := range fields {
		fields[name] = nil
	}

	empty, err := json.Marshal(fields)
	if err == nil {
		err = v.UnmarshalJSON(empty)
	}

	if err != nil {
		slog.Error("failed to empty a partly loaded state", "error", err)
	}
}

// Save marshals v to JSON and writes it atomically to dataDir/{name}.json, as
// the last write of that state: what is scheduled for (dataDir, name) is dropped,
// and so is what gets scheduled afterwards, until the next Load. A service's
// Close uses it, so that work still running in the background writes nothing
// once the service is closed. A Save that fails drops nothing.
//
// An unreadable snapshot is left as it is without an error, as Load has already
// reported it; use SaveNow where the state has to be on disk.
func Save(dataDir, name string, v json.Marshaler) error {
	writeMu.Lock()
	defer writeMu.Unlock()

	err := writeNow(dataDir, name, v)
	if errors.Is(err, ErrUnreadable) {
		return nil
	}

	if err != nil {
		return err
	}

	markSaved(snapKey{dataDir: dataDir, name: name})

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
