package cloudfront

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// shortRunTimeout keeps the timeout tests fast; the runs they stop
// would otherwise go on forever.
const shortRunTimeout = 300 * time.Millisecond

// compileBeforeTiming compiles QuickJS first, so a test's clock measures
// the run and not the one-time compilation, which runs take outside
// their deadline.
func compileBeforeTiming(t *testing.T) {
	t.Helper()

	if err := compileQuickJS(); err != nil {
		t.Fatalf("compile QuickJS: %v", err)
	}
}

func TestRunFunction_HandlerMutatesRequest(t *testing.T) {
	code := []byte(`
		function handler(event) {
			console.log("touched " + event.request.uri);
			event.request.headers["x-from-kumo"] = { value: "hello" };
			return event.request;
		}
	`)
	event := `{"request":{"method":"GET","uri":"/x","headers":{}}}`

	got := runFunction(t.Context(), code, event)
	if got.Error != "" {
		t.Fatalf("unexpected error: %s", got.Error)
	}

	if !strings.Contains(got.Output, `"x-from-kumo"`) || !strings.Contains(got.Output, `"hello"`) {
		t.Errorf("Output missing injected header: %s", got.Output)
	}

	if len(got.LogLines) != 1 || !strings.HasPrefix(got.LogLines[0], "touched ") {
		t.Errorf("LogLines = %v", got.LogLines)
	}
}

func TestRunFunction_MissingHandlerReturnsError(t *testing.T) {
	got := runFunction(t.Context(), []byte(`var x = 1;`), `{}`)
	if got.Error == "" {
		t.Fatalf("expected error when handler is missing")
	}
}

func TestRunFunction_SyntaxErrorIsReported(t *testing.T) {
	got := runFunction(t.Context(), []byte(`function handler(event) {`), `{}`)
	if got.Error == "" {
		t.Fatalf("expected syntax error")
	}
}

func TestRunFunction_NoHostFileSystem(t *testing.T) {
	const escape = "kumo-function-escape.txt"

	t.Cleanup(func() { _ = os.Remove(escape) })

	// qjs:std stays importable, so this exercises the runtime's file
	// system itself: runner.go is in the test's working directory.
	code := []byte(`
		async function handler(event) {
			const std = await import("qjs:std");
			const f = std.open("` + escape + `", "w");
			if (f !== null) { f.puts("escaped"); f.close(); }
			return { source: std.loadFile("runner.go"), opened: f !== null };
		}
	`)

	got := runFunction(t.Context(), code, `{}`)
	if got.Error != "" {
		t.Fatalf("unexpected error: %s", got.Error)
	}

	if want := `{"source":null,"opened":false}`; got.Output != want {
		t.Errorf("Output = %s, want %s", got.Output, want)
	}

	if _, err := os.Stat(escape); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the function created %s in kumo's working directory (stat error %v)", escape, err)
	}
}

func TestRunFunction_QJSOnlyGlobalsAreRemoved(t *testing.T) {
	// typeof does not throw for an undeclared name.
	code := []byte(`
		function handler(event) {
			return {
				std: typeof std, os: typeof os, bjson: typeof bjson, print: typeof print,
				scriptArgs: typeof scriptArgs, setTimeout: typeof setTimeout,
				setInterval: typeof setInterval, clearTimeout: typeof clearTimeout,
				clearInterval: typeof clearInterval
			};
		}
	`)

	got := runFunction(t.Context(), code, `{}`)
	if got.Error != "" {
		t.Fatalf("unexpected error: %s", got.Error)
	}

	for _, name := range qjsOnlyGlobals {
		if !strings.Contains(got.Output, `"`+name+`":"undefined"`) {
			t.Errorf("%s is still defined: %s", name, got.Output)
		}
	}
}

func TestRunFunction_TimeoutCoversEveryPhase(t *testing.T) {
	tests := map[string]string{
		"top-level code": `for (;;) {} function handler(event) { return {}; }`,
		"handler":        `function handler(event) { for (;;) {} }`,
		"serialisation":  `function handler(event) { return { toJSON: function () { for (;;) {} } }; }`,
		"pending await":  `async function handler(event) { await new Promise(function () {}); return {}; }`,
	}

	compileBeforeTiming(t)

	for name, code := range tests {
		t.Run(name, func(t *testing.T) {
			start := time.Now()

			got := runFunctionWithin(t.Context(), shortRunTimeout, []byte(code), `{}`)
			if got.Error != errExecutionTimeout.Error() {
				t.Errorf("Error = %q, want %q", got.Error, errExecutionTimeout)
			}

			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Errorf("the run took %s after a %s timeout", elapsed, shortRunTimeout)
			}
		})
	}
}

func TestRunFunction_StopsWhenTheRequestIsCanceled(t *testing.T) {
	compileBeforeTiming(t)

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(shortRunTimeout, cancel)

	got := runFunction(ctx, []byte(`function handler(event) { for (;;) {} }`), `{}`)
	if got.Error != errExecutionCanceled.Error() {
		t.Errorf("Error = %q, want %q", got.Error, errExecutionCanceled)
	}
}

func TestRunFunction_AsyncHandler(t *testing.T) {
	t.Run("resolved", func(t *testing.T) {
		code := []byte(`
			async function handler(event) {
				const uri = await Promise.resolve(event.request.uri);
				return { uri: uri };
			}
		`)

		got := runFunction(t.Context(), code, `{"request":{"uri":"/async"}}`)
		if got.Error != "" {
			t.Fatalf("unexpected error: %s", got.Error)
		}

		if want := `{"uri":"/async"}`; got.Output != want {
			t.Errorf("Output = %s, want %s", got.Output, want)
		}
	})

	t.Run("rejected", func(t *testing.T) {
		code := []byte(`async function handler(event) { throw new Error("rejected by the handler"); }`)

		got := runFunction(t.Context(), code, `{}`)
		if !strings.Contains(got.Error, "rejected by the handler") {
			t.Errorf("Error = %q, want the rejection", got.Error)
		}

		if got.Output != "" {
			t.Errorf("Output = %q, want none", got.Output)
		}
	})
}

func TestRunFunction_MemoryLimit(t *testing.T) {
	t.Run("within the limit", func(t *testing.T) {
		code := []byte(`
			function handler(event) {
				const chunks = [];
				for (let i = 0; i < 4; i++) { chunks.push(new ArrayBuffer(8 << 20)); }
				return { chunks: chunks.length };
			}
		`)

		got := runFunction(t.Context(), code, `{}`)
		if got.Error != "" || got.Output != `{"chunks":4}` {
			t.Errorf("Output = %q, Error = %q; want 32 MiB to fit", got.Output, got.Error)
		}
	})

	t.Run("over the limit", func(t *testing.T) {
		// Many allocations below the limit, which qjs's own MemoryLimit
		// would let through.
		code := []byte(`
			function handler(event) {
				const chunks = [];
				for (;;) { chunks.push(new ArrayBuffer(8 << 20)); }
			}
		`)

		got := runFunction(t.Context(), code, `{}`)
		if !strings.Contains(got.Error, "out of memory") {
			t.Errorf("Error = %q, want out of memory", got.Error)
		}
	})
}

func TestRunFunction_WaitsAreStopped(t *testing.T) {
	compileBeforeTiming(t)

	// wazero sleeps for these in time.Sleep, out of reach of the deadline.
	tests := map[string]string{
		"os.sleep":      `async function handler(event) { const os = await import("qjs:os"); os.sleep(60000); return {}; }`,
		"os.setTimeout": `async function handler(event) { const os = await import("qjs:os"); await new Promise(function (r) { os.setTimeout(r, 60000); }); return {}; }`,
		// console.log calls toString from Go, and qjs turns a panic in a
		// Go callback into an exception the script could catch.
		"caught in a logged toString": `
			async function handler(event) {
				const os = await import("qjs:os");
				const sleeper = { toString: function () { os.sleep(60000); return "s"; } };
				try { console.log(sleeper); } catch (e) { return { caught: String(e) }; }
				return { caught: false };
			}
		`,
	}

	for name, code := range tests {
		t.Run(name, func(t *testing.T) {
			start := time.Now()

			got := runFunction(t.Context(), []byte(code), `{}`)
			if got.Error != errFunctionWaited.Error() {
				t.Errorf("Error = %q, want %q", got.Error, errFunctionWaited)
			}

			if elapsed := time.Since(start); elapsed > functionExecutionTimeout {
				t.Errorf("the run took %s", elapsed)
			}
		})
	}
}

func TestRunFunction_ConsoleLineIsTruncated(t *testing.T) {
	code := []byte(`function handler(event) { console.log("a".repeat(70000), "b"); console.log("dropped"); return {}; }`)

	got := runFunction(t.Context(), code, `{}`)
	if got.Error != "" {
		t.Fatalf("unexpected error: %s", got.Error)
	}

	if len(got.LogLines) != 1 {
		t.Fatalf("got %d lines, want 1: the second call comes after the byte cap", len(got.LogLines))
	}

	if len(got.LogLines[0]) != maxConsoleLogBytes {
		t.Errorf("line of %d bytes, want %d", len(got.LogLines[0]), maxConsoleLogBytes)
	}
}

func TestRunFunction_ConsoleConvertsNothingPastTheCap(t *testing.T) {
	// Each handler logs counted once the cap is reached, and returns how
	// many times its toString ran.
	tests := map[string]string{
		"spent by a nested log": `
			const filler = { toString: function () { console.log("b".repeat(70000)); return "x"; } };
			console.log(filler, counted);
			console.log(counted);
		`,
		"spent by the separator": `
			console.log("a".repeat(65535), counted);
		`,
	}

	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			code := []byte(`
				function handler(event) {
					let conversions = 0;
					const counted = { toString: function () { conversions++; return "counted"; } };
					` + body + `
					return { conversions: conversions };
				}
			`)

			got := runFunction(t.Context(), code, `{}`)
			if got.Output != `{"conversions":0}` {
				t.Errorf("Output = %q, Error = %q; want no conversion past the cap", got.Output, got.Error)
			}
		})
	}
}

func TestRunFunction_ConsoleNestedLogStaysWithinTheCap(t *testing.T) {
	code := []byte(`
		function handler(event) {
			const nested = { toString: function () { console.log("b".repeat(40000)); return "c".repeat(40000); } };
			console.log(nested);
			return {};
		}
	`)

	got := runFunction(t.Context(), code, `{}`)
	if got.Error != "" {
		t.Fatalf("unexpected error: %s", got.Error)
	}

	total := 0
	for _, line := range got.LogLines {
		total += len(line)
	}

	if total > maxConsoleLogBytes {
		t.Errorf("logged %d bytes, over the cap of %d", total, maxConsoleLogBytes)
	}
}
