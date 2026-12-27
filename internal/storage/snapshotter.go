package storage

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/panics"
)

// Marshaler returns a fresh JSON snapshot of a service's state. Implementations
// must be safe to call WITHOUT the caller holding the service lock: the background
// flusher invokes them off the mutation path, so they acquire their own read lock
// (this is exactly what each service's MarshalJSON does).
type Marshaler func() ([]byte, error)

// defaultFlushIntervalMS is how often dirty snapshots are written to disk.
const defaultFlushIntervalMS = 1000

// snapKey identifies a snapshot by its destination. Keying by both dataDir and
// name (not name alone) keeps two storage instances that share a service name but
// persist to different directories — e.g. successive instances in a test — from
// clobbering each other's pending entry.
type snapKey struct {
	dataDir string
	name    string
}

type snapshotEntry struct {
	marshal Marshaler
	dirty   bool
	// unreadable says that the last Load of the file failed.
	unreadable bool
	// closed says that Save has made the last write, so that nothing is
	// scheduled until the next Load.
	closed bool
	// flushErr is the message of the last scheduled write, empty if it succeeded.
	flushErr string
}

//nolint:gocheckglobals // a single process-wide debouncer coalesces all services' snapshots.
var (
	snapMu      sync.Mutex
	snapEntries = map[snapKey]*snapshotEntry{}
	snapStarted bool

	// writeMu is held from marshalling a snapshot until it is on disk, so that
	// an older state never replaces a newer one. Load holds it too, so that no
	// write follows a failed Load.
	writeMu sync.Mutex
)

// SaveNow marshals v and writes it to dataDir/{name}.json before returning,
// creating dataDir if needed, for a change that has to be on disk before
// something outside the service happens. The caller must not hold a lock that
// v.MarshalJSON takes. It returns ErrUnreadable, without marshalling v, for an
// unreadable snapshot.
func SaveNow(dataDir, name string, v json.Marshaler) error {
	writeMu.Lock()
	defer writeMu.Unlock()

	return writeNow(dataDir, name, v)
}

// writeNow is SaveNow for a caller that holds writeMu.
func writeNow(dataDir, name string, v json.Marshaler) error {
	// MarshalJSON may change other files: S3 removes the object bodies that
	// its state no longer refers to.
	if err := checkReadable(snapKey{dataDir: dataDir, name: name}); err != nil {
		return err
	}

	data, err := v.MarshalJSON()
	if err != nil {
		return fmt.Errorf("failed to marshal snapshot %s: %w", name, err)
	}

	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return fmt.Errorf("failed to create data directory %s: %w", dataDir, err)
	}

	return writeSnapshot(dataDir, name, data)
}

// flush writes the snapshot of key if a scheduled write of it is still due,
// which it no longer is once another flush or a Save has written it. The caller
// holds writeMu.
func flush(key snapKey) error {
	if err := checkReadable(key); err != nil {
		return err
	}

	marshal := claim(key)
	if marshal == nil {
		return nil
	}

	data, err := marshal()
	if err != nil {
		return fmt.Errorf("failed to marshal snapshot %s: %w", key.name, err)
	}

	return writeSnapshot(key.dataDir, key.name, data)
}

// ScheduleSave coalesces frequent persistence requests for a (dataDir, name) into
// periodic background snapshots, instead of marshalling the whole store on every
// mutation (which is O(n) per write and, under high write rates, dominates both
// CPU and transient allocation, driving RSS up until OOM).
//
// It is cheap to call while holding a service lock: it only records the latest
// marshal callback and marks the entry dirty. A single background goroutine
// flushes dirty entries every KUMO_PERSIST_FLUSH_INTERVAL_MS (default 1000ms) by
// calling the marshal callback off the lock.
//
// Durability trade-off: up to one flush interval of mutations may be lost on a
// hard crash. Graceful shutdown still persists synchronously via Save in each
// service's Close.
// Nothing is scheduled for an unreadable snapshot, or after a Save until the
// next Load.
func ScheduleSave(dataDir, name string, marshal Marshaler) {
	if dataDir == "" {
		return
	}

	snapMu.Lock()

	key := snapKey{dataDir: dataDir, name: name}

	e := snapEntries[key]
	if e == nil {
		e = &snapshotEntry{}
		snapEntries[key] = e
	}

	if e.unreadable || e.closed {
		snapMu.Unlock()

		return
	}

	// Load makes entries too, so the first registration is the first callback.
	isNew := e.marshal == nil

	e.marshal = marshal
	e.dirty = true

	startLoop := !snapStarted
	if startLoop {
		snapStarted = true
	}

	snapMu.Unlock()

	// Done outside the lock so a disk syscall never serializes other services'
	// mutations. Establish the data directory once, on first registration, so the
	// background flusher can write without MkdirAll and therefore never resurrects
	// a dataDir removed mid-run. Best-effort: a genuine failure surfaces (as a
	// retried flush) rather than being silently lost.
	if isNew {
		_ = os.MkdirAll(dataDir, 0o750)
	}

	if startLoop {
		go flushLoop()
	}
}

// claim takes the scheduled write of key, or returns nil if none is due.
func claim(key snapKey) Marshaler {
	snapMu.Lock()
	defer snapMu.Unlock()

	e := snapEntries[key]
	if e == nil || !e.dirty {
		return nil
	}

	e.dirty = false

	return e.marshal
}

// markSaved records that Save has made the last write of key: what is due is
// dropped, nothing more is scheduled until the next Load, and the marshal
// callback is let go with the state it holds.
func markSaved(key snapKey) {
	snapMu.Lock()
	defer snapMu.Unlock()

	e := snapEntries[key]
	if e == nil {
		e = &snapshotEntry{}
		snapEntries[key] = e
	}

	e.marshal = nil
	e.dirty = false
	e.closed = true
}

// markLoaded records the outcome of a Load, dropping what was pending for a file
// that failed, and reports whether the file has just become unreadable.
func markLoaded(key snapKey, loadErr error) bool {
	snapMu.Lock()
	defer snapMu.Unlock()

	e := snapEntries[key]
	if e == nil {
		if loadErr == nil {
			return false
		}

		e = &snapshotEntry{}
		snapEntries[key] = e
	}

	turned := loadErr != nil && !e.unreadable
	e.unreadable = loadErr != nil
	e.closed = false

	if e.unreadable {
		e.dirty = false
	}

	return turned
}

// checkReadable returns ErrUnreadable if the file of key must not be written.
func checkReadable(key snapKey) error {
	snapMu.Lock()
	defer snapMu.Unlock()

	if e := snapEntries[key]; e != nil && e.unreadable {
		return fmt.Errorf("%w: %s", ErrUnreadable, snapshotPath(key.dataDir, key.name))
	}

	return nil
}

// settleFlush records the outcome of a scheduled write. A failed one is retried
// on the next tick, and logged only when it differs from the one before, so that
// a lasting failure is reported once.
func settleFlush(key snapKey, err error) {
	snapMu.Lock()

	e := snapEntries[key]
	if e == nil || e.unreadable {
		snapMu.Unlock()

		return
	}

	message := ""
	if err != nil {
		message = err.Error()
		e.dirty = true
	}

	report := message != "" && message != e.flushErr
	e.flushErr = message

	snapMu.Unlock()

	if report {
		slog.Warn("failed to save snapshot, retrying",
			"service", key.name, "path", snapshotPath(key.dataDir, key.name), "error", err)
	}
}

func flushInterval() time.Duration {
	ms := defaultFlushIntervalMS

	if v := os.Getenv("KUMO_PERSIST_FLUSH_INTERVAL_MS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ms = n
		}
	}

	return time.Duration(ms) * time.Millisecond
}

func flushLoop() {
	ticker := time.NewTicker(flushInterval())
	defer ticker.Stop()

	for range ticker.C {
		FlushSnapshots()
	}
}

// FlushSnapshots writes every dirty snapshot to disk now. The background loop
// calls it on each tick; it is also exported so tests can force a flush.
func FlushSnapshots() {
	// Marshal and write off snapMu so a slow disk never blocks mutations.
	// writeSnapshot does not create dataDir, so a flush racing with dataDir
	// removal fails instead of resurrecting the directory.
	for _, key := range dueSnapshots() {
		flushOrRetry(key)
	}
}

// dueSnapshots lists the snapshots with a scheduled write. Each stays due until
// it is claimed under writeMu, so that a Save made meanwhile takes it over.
func dueSnapshots() []snapKey {
	snapMu.Lock()
	defer snapMu.Unlock()

	var keys []snapKey

	for key, e := range snapEntries {
		if e.dirty {
			keys = append(keys, key)
		}
	}

	return keys
}

// flushOrRetry writes one scheduled snapshot, or marks it dirty again so that
// the next tick retries it.
//
// A panic is logged and leaves the snapshot on disk as it was: a state is
// marshalled whole before any of it is written, and the file is replaced by
// renaming. The entry is not marked dirty again, since the same state would
// panic again; the next change to the service schedules another attempt.
func flushOrRetry(key snapKey) {
	defer panics.Recover("storage: snapshot panicked", "service", key.name, "dataDir", key.dataDir)

	// Held until the outcome is recorded, so that a Save never comes before a
	// failed write is marked to be retried.
	writeMu.Lock()
	defer writeMu.Unlock()

	settleFlush(key, flush(key))
}
