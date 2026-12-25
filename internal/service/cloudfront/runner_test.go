package cloudfront

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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

func TestRunFunction_OutputIsIntactAfterManyAllocations(t *testing.T) {
	// The handler leaves holes in QuickJS's heap. A string that goes into
	// one of them is overwritten as soon as it is freed. The lengths cover
	// several of the allocator's size classes.
	for _, size := range []int{0, 100, 220, 300, 600, 2000, 8000} {
		t.Run(fmt.Sprintf("%d bytes", size), func(t *testing.T) {
			code := fmt.Sprintf(`
				function handler(event) {
					const headers = [];
					for (let i = 0; i < 200; i++) { headers.push({ key: "header-" + i, value: "v" + i }); }
					const kept = headers.filter(function (h, i) { return i %% 7 === 0; });
					return { kept: kept.length, pad: "x".repeat(%d), last: "\u00e9" };
				}
			`, size)

			got := runFunction(t.Context(), []byte(code), `{}`)
			if want := `{"kept":29,"pad":"` + strings.Repeat("x", size) + `","last":"é"}`; got.Output != want || got.Error != "" {
				t.Errorf("Output = %q, Error = %q; want %q", got.Output, got.Error, want)
			}
		})
	}
}

func TestRunFunction_OutputIgnoresAReplacedStringify(t *testing.T) {
	code := []byte(`JSON.stringify = function () { return "replaced"; }; function handler(event) { return { replaced: false }; }`)

	got := runFunction(t.Context(), code, `{}`)
	if got.Error != "" || got.Output != `{"replaced":false}` {
		t.Errorf("Output = %q, Error = %q", got.Output, got.Error)
	}
}

func TestRunFunction_EngineFailuresAreLoggedNotReturned(t *testing.T) {
	compileBeforeTiming(t)

	// std.exit closes the WebAssembly module under qjs, which panics with
	// a goroutine dump.
	tests := map[string]string{
		"in the handler":       `async function handler(event) { const std = await import("qjs:std"); std.exit(0); }`,
		"in a logged toString": `async function handler(event) { const std = await import("qjs:std"); console.log({ toString: function () { std.exit(0); } }); return {}; }`,
	}

	for name, code := range tests {
		t.Run(name, func(t *testing.T) {
			logs := captureDefaultLog(t)

			got := runFunction(t.Context(), []byte(code), `{}`)
			if got.Error != errFunctionEngine.Error() || got.Output != "" {
				t.Errorf("Output = %q, Error = %q; want only %q", got.Output, got.Error, errFunctionEngine)
			}

			if !strings.Contains(logs.String(), "exit_code(0)") {
				t.Errorf("kumo's log lacks the reason: %q", logs)
			}
		})
	}
}

func TestRunFunction_ConsoleGivesTheScriptNoHostDetails(t *testing.T) {
	// The function behind console.log calls Go through
	// Function.prototype.call, which lets a script change the arguments Go
	// gets. Each handler returns the exception this causes, if any.
	tests := map[string]string{
		"unknown IDs":       `function (self) { return Reflect.apply(this, self, [99, 98, 0, undefined, "x"]); }`,
		"unknown function":  `function (self, fn, ctx) { return Reflect.apply(this, self, [99, ctx, 0, undefined, "x"]); }`,
		"async":             `function (self, fn, ctx) { return Reflect.apply(this, self, [fn, ctx, 1, undefined, "x"]); }`,
		"too few arguments": `function (self) { return Reflect.apply(this, self, []); }`,
	}

	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			code := []byte(`
				Function.prototype.call = ` + call + `;
				function handler(event) {
					try { console.log("x"); } catch (e) { return { message: String(e), stack: String(e.stack) }; }
					return {};
				}
			`)

			got := runFunction(t.Context(), code, `{}`)
			if got.Error != "" {
				t.Errorf("Error = %q, want none", got.Error)
			}

			for _, detail := range []string{"goroutine", ".go:", "wasm"} {
				if strings.Contains(got.Output+got.Error, detail) {
					t.Errorf("the function sees %q: Output = %q, Error = %q", detail, got.Output, got.Error)
				}
			}
		})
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
			const os = await import("qjs:os");
			return { source: std.loadFile("runner.go"), opened: f !== null, made: os.mkdir("/") === 0 || os.mkdir("/dir") === 0 };
		}
	`)

	got := runFunction(t.Context(), code, `{}`)
	if got.Error != "" {
		t.Fatalf("unexpected error: %s", got.Error)
	}

	if want := `{"source":null,"opened":false,"made":false}`; got.Output != want {
		t.Errorf("Output = %s, want %s", got.Output, want)
	}

	if _, err := os.Stat(filepath.Dir(noFileSystem)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the function created %s (stat error %v)", filepath.Dir(noFileSystem), err)
	}

	if _, err := os.Stat(escape); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the function created %s in kumo's working directory (stat error %v)", escape, err)
	}
}

func TestRunFunction_NeedsNoTemporaryDirectory(t *testing.T) {
	// The Helm chart runs kumo with a read-only root file system, where
	// /tmp cannot be written.
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

	got := runFunction(t.Context(), []byte(`function handler(event) { return { ok: true }; }`), `{}`)
	if got.Error != "" || got.Output != `{"ok":true}` {
		t.Errorf("Output = %q, Error = %q", got.Output, got.Error)
	}
}

func TestRunFunction_ReleasesItsMemory(t *testing.T) {
	const runs = 60

	heapAfter := func(n int) uint64 {
		for range n {
			if got := runFunction(t.Context(), []byte(`function handler(event) { return {}; }`), `{}`); got.Error != "" {
				t.Fatalf("unexpected error: %s", got.Error)
			}
		}

		// Twice, so that memory freed by finalizers is collected too.
		runtime.GC()
		runtime.GC()

		var stats runtime.MemStats

		runtime.ReadMemStats(&stats)

		return stats.HeapAlloc
	}

	before := heapAfter(5)
	after := heapAfter(runs)

	// A runtime that is not closed leaves about 45 KB per run behind.
	if limit := before + runs*10<<10; after > limit {
		t.Errorf("the heap grew from %d to %d bytes over %d runs", before, after, runs)
	}
}

func TestRunFunction_EventIsOnlyTheHandlersArgument(t *testing.T) {
	tests := map[string]struct{ code, want string }{
		"not a global": {
			code: `function handler(e) { return { global: typeof event, uri: e.request.uri }; }`,
			want: `{"global":"undefined","uri":"/a"}`,
		},
		"not replaced by a top-level variable": {
			code: `var event = { request: { uri: "/other" } }; function handler(e) { return { uri: e.request.uri, global: typeof event }; }`,
			want: `{"uri":"/a","global":"object"}`,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := runFunction(t.Context(), []byte(tt.code), `{"request":{"uri":"/a"}}`)
			if got.Error != "" || got.Output != tt.want {
				t.Errorf("Output = %q, Error = %q; want %s", got.Output, got.Error, tt.want)
			}
		})
	}
}

func TestRunFunction_StackOverflowIsReported(t *testing.T) {
	tests := map[string]string{
		"deep":                 `function f(n) { return n ? 1 + f(n - 1) : 0; } function handler(event) { return { depth: f(1000) }; }`,
		"endless":              `function handler(event) { return handler(event) + 1; }`,
		"caught by the script": `function f() { return 1 + f(); } function handler(event) { try { f(); } catch (e) { return { caught: true }; } }`,
		// console.log calls toString from Go.
		"in a logged toString": `
			function f() { return 1 + f(); }
			function handler(event) {
				try { console.log({ toString: function () { return f(); } }); } catch (e) {}
				return {};
			}
		`,
	}

	for name, code := range tests {
		t.Run(name, func(t *testing.T) {
			got := runFunction(t.Context(), []byte(code), `{}`)
			if got.Error != errFunctionCrashed.Error() {
				t.Errorf("Output = %q, Error = %q; want %q", got.Output, got.Error, errFunctionCrashed)
			}
		})
	}
}

func TestRunFunction_StackOverflowInALoggedToStringStopsTheRun(t *testing.T) {
	// At these depths the script goes on in a damaged engine, and would
	// fail with an unrelated error or even succeed.
	for _, depth := range []int{271, 284, 320} {
		code := fmt.Sprintf(`
			function f(n) { return n ? 1 + f(n - 1) : 0; }
			function handler(e) { try { console.log({toString(){return "v"+f(%d)}}) } catch (x) {} return {ok:1}; }
		`, depth)

		got := runFunction(t.Context(), []byte(code), `{}`)
		if got.Error != errFunctionCrashed.Error() {
			t.Errorf("depth %d: Output = %q, Error = %q, LogLines = %q; want %q", depth, got.Output, got.Error, got.LogLines, errFunctionCrashed)
		}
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
				for (let i = 0; i < 4; i++) { chunks.push(new ArrayBuffer(2 << 20)); }
				return { chunks: chunks.length };
			}
		`)

		got := runFunction(t.Context(), code, `{}`)
		if got.Error != "" || got.Output != `{"chunks":4}` {
			t.Errorf("Output = %q, Error = %q; want 8 MiB to fit", got.Output, got.Error)
		}
	})

	t.Run("over the limit", func(t *testing.T) {
		// Many allocations below the limit, which qjs's own MemoryLimit
		// would let through.
		code := []byte(`
			function handler(event) {
				const chunks = [];
				for (;;) { chunks.push(new ArrayBuffer(1 << 20)); }
			}
		`)

		compileBeforeTiming(t)

		var before, after runtime.MemStats

		runtime.ReadMemStats(&before)

		got := runFunction(t.Context(), code, `{}`)

		runtime.ReadMemStats(&after)

		if !strings.Contains(got.Error, "out of memory") {
			t.Errorf("Error = %q, want out of memory", got.Error)
		}

		// The Helm chart limits kumo to 512 MiB, which several such runs
		// at once and the garbage they leave have to fit in.
		if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 48<<20 {
			t.Errorf("the run allocated %d MiB, want at most 48", allocated>>20)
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

func TestRunFunction_ConsoleAcceptsValuesWithoutAString(t *testing.T) {
	tests := map[string]string{
		"symbol":            `Symbol("x")`,
		"null prototype":    `Object.create(null)`,
		"throwing toString": `{ toString: function () { throw new Error("no string"); } }`,
	}

	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			code := []byte(`function handler(event) { console.log("before", ` + value + `, "after"); return { ok: true }; }`)

			got := runFunction(t.Context(), code, `{}`)
			if got.Error != "" || got.Output != `{"ok":true}` {
				t.Fatalf("Output = %q, Error = %q; want the handler to go on", got.Output, got.Error)
			}

			if want := "before " + consoleNoString + " after"; len(got.LogLines) != 1 || got.LogLines[0] != want {
				t.Errorf("LogLines = %q, want %q", got.LogLines, want)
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
