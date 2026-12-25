package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain keeps the background flusher from ticking, so that the tests alone
// decide when a scheduled snapshot is written and logged.
func TestMain(m *testing.M) {
	if err := os.Setenv("KUMO_PERSIST_FLUSH_INTERVAL_MS", "3600000"); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

// state is a minimal service state.
type state struct {
	Values map[string]int `json:"values"`
}

func (s *state) UnmarshalJSON(data []byte) error {
	type alias state

	if err := json.Unmarshal(data, (*alias)(s)); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	return nil
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// describe returns what is at path: the content of a file or the target of a link.
func describe(t *testing.T, path string) string {
	t.Helper()

	if target, err := os.Readlink(path); err == nil {
		return "-> " + target
	}

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(data)
}

// captureLogs collects what is logged until the test ends and returns the lines
// that mention substr. Tests using it must not run in parallel.
func captureLogs(t *testing.T) func(substr string) []string {
	t.Helper()

	var buf bytes.Buffer

	logger, output, flags := slog.Default(), log.Writer(), log.Flags()

	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() {
		slog.SetDefault(logger)
		log.SetOutput(output)
		log.SetFlags(flags)
	})

	return func(substr string) []string {
		var lines []string

		for line := range strings.Lines(buf.String()) {
			if strings.Contains(line, substr) {
				lines = append(lines, line)
			}
		}

		return lines
	}
}

func TestLoad_FailureLeavesTheFile(t *testing.T) {
	file := func(content string) func(*testing.T, string) {
		return func(t *testing.T, path string) {
			t.Helper()
			writeFile(t, path, content)
		}
	}
	link := func(target string) func(*testing.T, string) {
		return func(t *testing.T, path string) {
			t.Helper()

			if err := os.Symlink(target, path); err != nil {
				t.Fatalf("symlink: %v", err)
			}
		}
	}

	tests := map[string]func(t *testing.T, path string){
		"truncated":  file(`{"values":{"a":`),
		"wrong type": file(`{"values":{"a":"one"}}`),
		"empty":      file(""),
		// A link to itself cannot be read, even by root, but can be renamed over.
		"unreadable":             link("kept.json"),
		"link to a missing file": link("gone.json"),
	}

	for name, damage := range tests {
		t.Run(name, func(t *testing.T) {
			dataDir := t.TempDir()
			path := filepath.Join(dataDir, "kept.json")
			damage(t, path)

			want := describe(t, path)

			if err := Load(dataDir, "kept", &state{}); err == nil {
				t.Fatal("Load succeeded")
			}

			// MarshalJSON may change other files, so it must not even be called.
			v := marshalFunc(func() ([]byte, error) {
				t.Error("marshalled for an unreadable snapshot")

				return []byte(`{}`), nil
			})

			if err := SaveNow(dataDir, "kept", v); !errors.Is(err, ErrUnreadable) {
				t.Errorf("SaveNow error = %v, want ErrUnreadable", err)
			}

			if err := Save(dataDir, "kept", v); err != nil {
				t.Errorf("Save error = %v, want none", err)
			}

			ScheduleSave(dataDir, "kept", v.MarshalJSON)
			FlushSnapshots()

			if got := describe(t, path); got != want {
				t.Errorf("snapshot = %q, want %q", got, want)
			}
		})
	}
}

func TestLoad_FailureEmptiesWhatWasDecoded(t *testing.T) {
	dataDir := t.TempDir()
	writeFile(t, filepath.Join(dataDir, "partly.json"), `{"values":{"a":1,"b":"two","c":3}}`)

	got := &state{}
	if err := Load(dataDir, "partly", got); err == nil {
		t.Fatal("Load succeeded")
	}

	if len(got.Values) != 0 {
		t.Errorf("values = %v, want none", got.Values)
	}
}

// unmarshalFunc adapts a function to json.Unmarshaler.
type unmarshalFunc func([]byte) error

func (f unmarshalFunc) UnmarshalJSON(data []byte) error { return f(data) }

// A save made while the file is being loaded waits for the outcome, or it could
// write over a file that is about to be found unreadable.
func TestLoad_SaveWaitsForTheOutcome(t *testing.T) {
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, "during.json")
	writeFile(t, path, `{`)

	saved := make(chan error, 1)

	err := Load(dataDir, "during", unmarshalFunc(func([]byte) error {
		// Nothing else writes now, so a lock that can be taken is not held.
		if writeMu.TryLock() {
			writeMu.Unlock()
			t.Error("loading without the write lock")
		}

		go func() {
			saved <- SaveNow(dataDir, "during", marshalFunc(func() ([]byte, error) { return []byte(`{}`), nil }))
		}()

		return errors.New("refused")
	}))
	if err == nil {
		t.Fatal("Load succeeded")
	}

	if err := <-saved; !errors.Is(err, ErrUnreadable) {
		t.Errorf("SaveNow error = %v, want ErrUnreadable", err)
	}

	if got := describe(t, path); got != `{` {
		t.Errorf("snapshot = %q, want it left as it was", got)
	}
}

func TestLoad_MissingFileIsAFirstStart(t *testing.T) {
	dataDir := t.TempDir()

	if err := Load(dataDir, "first", &state{}); err != nil {
		t.Fatalf("Load: %v", err)
	}

	if err := SaveNow(dataDir, "first", marshalFunc(func() ([]byte, error) { return []byte(`{}`), nil })); err != nil {
		t.Fatalf("SaveNow: %v", err)
	}

	if got := readSnapshot(t, dataDir, "first"); got != `{}` {
		t.Errorf("snapshot = %q, want {}", got)
	}
}

func TestLoad_SuccessAllowsSavingAgain(t *testing.T) {
	tests := map[string]func(t *testing.T, dataDir string){
		"repaired": func(t *testing.T, dataDir string) {
			t.Helper()
			writeFile(t, filepath.Join(dataDir, "again.json"), `{"values":{"a":1}}`)
		},
		// Scheduling a save has to create the directory again.
		"removed with its directory": func(t *testing.T, dataDir string) {
			t.Helper()

			if err := os.RemoveAll(dataDir); err != nil {
				t.Fatalf("remove: %v", err)
			}
		},
	}

	for name, repair := range tests {
		t.Run(name, func(t *testing.T) {
			dataDir := filepath.Join(t.TempDir(), "data")
			if err := os.Mkdir(dataDir, 0o750); err != nil {
				t.Fatalf("mkdir: %v", err)
			}

			writeFile(t, filepath.Join(dataDir, "again.json"), `{`)

			if err := Load(dataDir, "again", &state{}); err == nil {
				t.Fatal("Load of a broken snapshot succeeded")
			}

			repair(t, dataDir)

			if err := Load(dataDir, "again", &state{}); err != nil {
				t.Fatalf("Load: %v", err)
			}

			ScheduleSave(dataDir, "again", func() ([]byte, error) { return []byte(`"scheduled"`), nil })
			FlushSnapshots()

			if got := readSnapshot(t, dataDir, "again"); got != `"scheduled"` {
				t.Errorf("snapshot = %q, want the scheduled state", got)
			}
		})
	}
}

func TestLoad_FailureDropsTheScheduledSave(t *testing.T) {
	dataDir := t.TempDir()
	marshal := func() ([]byte, error) { return []byte(`{}`), nil }

	ScheduleSave(dataDir, "dropped", marshal)
	writeFile(t, filepath.Join(dataDir, "dropped.json"), `{`)

	if err := Load(dataDir, "dropped", &state{}); err == nil {
		t.Fatal("Load succeeded")
	}

	FlushSnapshots()

	// A flush that had collected the save before the Load writes nothing either.
	if err := flush(snapKey{dataDir: dataDir, name: "dropped"}, marshal); !errors.Is(err, ErrUnreadable) {
		t.Errorf("flush error = %v, want ErrUnreadable", err)
	}

	if got := readSnapshot(t, dataDir, "dropped"); got != `{` {
		t.Errorf("snapshot = %q, want it left as it was", got)
	}
}

func TestLoad_LogsAFailureOnce(t *testing.T) {
	logged := captureLogs(t)
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, "logged.json")
	writeFile(t, path, `{`)

	for range 2 {
		if err := Load(dataDir, "logged", &state{}); err == nil {
			t.Fatal("Load succeeded")
		}
	}

	ScheduleSave(dataDir, "logged", func() ([]byte, error) { return []byte(`{}`), nil })
	FlushSnapshots()

	if lines := logged(dataDir); len(lines) != 1 || !strings.Contains(lines[0], path) {
		t.Errorf("logged %q, want one line naming %s", lines, path)
	}
}

func TestFlushSnapshots_LogsALastingFailureOnce(t *testing.T) {
	logged := captureLogs(t)
	dataDir := filepath.Join(t.TempDir(), "data")
	schedule := func() {
		ScheduleSave(dataDir, "lasting", func() ([]byte, error) { return []byte(`{}`), nil })
	}

	removeDataDir := func() {
		if err := os.RemoveAll(dataDir); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}

	schedule()
	removeDataDir()

	for range 3 {
		FlushSnapshots()
	}

	if lines := logged(dataDir); len(lines) != 1 {
		t.Fatalf("logged %q, want one line", lines)
	}

	// Once a write has succeeded, the next failure is news again.
	if err := os.Mkdir(dataDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	FlushSnapshots()
	removeDataDir()
	schedule()
	FlushSnapshots()
	FlushSnapshots()

	if lines := logged(dataDir); len(lines) != 2 {
		t.Errorf("logged %q, want a second line", lines)
	}
}
