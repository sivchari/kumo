// Package panics keeps a panic in a background goroutine from ending the
// process. net/http already does this for the goroutines that serve requests.
//
// A panic is a bug, so it is always logged at error level with its stack. Fatal
// errors of the runtime, such as a concurrent map write, cannot be recovered.
package panics

import (
	"fmt"
	"log/slog"
	"runtime/debug"
)

// Recover stops the panic of the calling goroutine, if any, and logs it.
//
// It must be deferred directly: recover returns nil in a function that the
// deferred function calls.
func Recover(msg string, attrs ...any) {
	if value := recover(); value != nil {
		report(value, msg, attrs)
	}
}

// Run calls fn and returns nil, or logs the panic of fn and returns it as an
// error, for a caller that has to record the failure.
func Run(fn func(), msg string, attrs ...any) (err error) {
	defer func() {
		if value := recover(); value != nil {
			report(value, msg, attrs)
			err = fmt.Errorf("kumo internal error: %v", value)
		}
	}()

	fn()

	return nil
}

// report logs a recovered value with the stack of the goroutine that raised it.
// It must be called while the panic unwinds.
func report(value any, msg string, attrs []any) {
	slog.Error(msg, append(attrs, "panic", value, "stack", string(debug.Stack()))...)
}
