package panics_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/panics"
)

// captureLog sends the default logger to the returned buffer until the test
// ends. A test that uses it must not run in parallel.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()

	var out bytes.Buffer

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &out
}

// explode panics, so that its name has to show in a logged stack.
func explode() { panic("boom") }

// Not parallel: it replaces the default logger.
func TestRecover_LogsThePanicWithItsStack(t *testing.T) {
	out := captureLog(t)

	func() {
		defer panics.Recover("job panicked", "job", "j-1")

		explode()
	}()

	for _, want := range []string{"level=ERROR", `msg="job panicked"`, "job=j-1", "panic=boom", "panics_test.explode"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("log = %q, want it to contain %q", out, want)
		}
	}
}

// Not parallel: it replaces the default logger.
func TestRecover_LogsNothingWithoutAPanic(t *testing.T) {
	out := captureLog(t)

	func() {
		defer panics.Recover("job panicked")
	}()

	if out.Len() != 0 {
		t.Errorf("log = %q, want none", out)
	}
}

// Not parallel: it replaces the default logger.
func TestRun_ReturnsThePanicAsAnError(t *testing.T) {
	out := captureLog(t)

	err := panics.Run(explode, "job panicked")
	if err == nil || err.Error() != "kumo internal error: boom" {
		t.Errorf("Run() error = %v, want kumo internal error: boom", err)
	}

	if !strings.Contains(out.String(), "panics_test.explode") {
		t.Errorf("log = %q, want the stack of the panic", out)
	}
}

// Not parallel: it replaces the default logger.
func TestRun_ReturnsNilWithoutAPanic(t *testing.T) {
	out := captureLog(t)
	ran := false

	if err := panics.Run(func() { ran = true }, "job panicked"); err != nil || !ran {
		t.Errorf("Run() error = %v, ran = %t, want nil and true", err, ran)
	}

	if out.Len() != 0 {
		t.Errorf("log = %q, want none", out)
	}
}
