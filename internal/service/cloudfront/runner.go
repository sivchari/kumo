package cloudfront

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fastschema/qjs"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// runFunctionResult mirrors the AWS TestFunction response: stdout-like
// log lines from console.log calls, the JSON-serialised return value
// of the handler (FunctionOutput), and any error message from the JS
// runtime.
type runFunctionResult struct {
	LogLines []string
	Output   string
	Error    string
}

const (
	// functionExecutionTimeout caps one TestFunction run, from
	// evaluating the source to serialising the result. Real CloudFront
	// enforces about 1ms; kumo gives orders of magnitude more so test
	// events with deliberate work still complete, while runaway loops
	// still terminate.
	functionExecutionTimeout = 5 * time.Second

	// functionMemoryLimit caps the WebAssembly memory of one run, which
	// holds the whole QuickJS heap. CloudFront allows a function 2 MB,
	// but QuickJS accounts memory differently, so kumo leaves room for
	// any function that fits on CloudFront and still stops a runaway one
	// before it exhausts kumo's memory.
	functionMemoryLimit = 64 << 20

	// maxConcurrentFunctionRuns bounds how many runs, and so how many
	// functionMemoryLimit heaps, can be live at once.
	maxConcurrentFunctionRuns = 4
)

// maxConsoleLogLines and maxConsoleLogBytes bound the console buffer.
// Without these a handler can do `for (;;) console.log(big_string)` and
// balloon kumo's heap before the execution timeout fires (timeouts only
// stop the VM, they don't reclaim what the buffer already accumulated).
const (
	maxConsoleLogLines = 1024
	maxConsoleLogBytes = 64 * 1024
)

// qjsOnlyGlobals are the globals qjs adds that CloudFront Functions do
// not have: the qjs:std, qjs:os and qjs:bjson modules, timers, and the
// print and scriptArgs helpers. Removing them makes a function that
// relies on them fail as it would on CloudFront. They are not what keeps
// the host out of reach: a function can still import("qjs:std"), which
// is why newFunctionRuntime gives the runtime no file system.
var qjsOnlyGlobals = []string{
	"std", "os", "bjson", "print", "scriptArgs",
	"setTimeout", "setInterval", "clearTimeout", "clearInterval",
}

var (
	errExecutionTimeout      = errors.New("execution timeout")
	errExecutionCanceled     = errors.New("execution canceled")
	errMissingFunctionHandle = errors.New("function did not define a global `handler(event)`")
	errFunctionWaited        = errors.New("function tried to sleep or wait for a timer, which CloudFront Functions do not support")
)

var functionRunSlots = make(chan struct{}, maxConcurrentFunctionRuns)

var (
	quickJSCompiled  atomic.Bool
	quickJSCompileMu sync.Mutex
)

// compileQuickJS compiles the QuickJS module once per process, before
// any run's deadline starts, so the first TestFunction does not spend
// its budget on compilation. qjs keeps the compiled module and the
// runtime config of this first call, CloseOnContextDone included, for
// every later runtime. A failure is not remembered: the next run tries
// again.
func compileQuickJS() error {
	if quickJSCompiled.Load() {
		return nil
	}

	quickJSCompileMu.Lock()
	defer quickJSCompileMu.Unlock()

	if quickJSCompiled.Load() {
		return nil
	}

	// Without the listener factory of newFunctionRuntime: a factory in
	// the context would make wazero compile all of QuickJS for listeners.
	_, cleanup, err := startQuickJS(context.Background())
	if err != nil {
		return err
	}

	cleanup()
	quickJSCompiled.Store(true)

	return nil
}

// runFunction evaluates code with the given event JSON and returns the
// captured output. The contract matches CloudFront Functions: the
// script must define `function handler(event)`, which may be async,
// the event is the parsed eventJSON, and the handler's return value is
// JSON-serialised into FunctionOutput. console.log calls accumulate
// into LogLines. The run stops when ctx is done or after
// functionExecutionTimeout.
func runFunction(ctx context.Context, code []byte, eventJSON string) runFunctionResult {
	return runFunctionWithin(ctx, functionExecutionTimeout, code, eventJSON)
}

func runFunctionWithin(parent context.Context, timeout time.Duration, code []byte, eventJSON string) (result runFunctionResult) {
	if err := compileQuickJS(); err != nil {
		return runFunctionResult{Error: err.Error()}
	}

	select {
	case functionRunSlots <- struct{}{}:
		defer func() { <-functionRunSlots }()
	case <-parent.Done():
		return runFunctionResult{Error: errExecutionCanceled.Error()}
	}

	// A wait cancels the run with errFunctionWaited as the cause, so the
	// run fails even if the script catches the exception qjs makes of it.
	waitCtx, stopForWait := context.WithCancelCause(parent)
	defer stopForWait(nil)

	execCtx, cancel := context.WithTimeout(waitCtx, timeout)
	defer cancel()

	logs := &console{}

	defer recoverRunFunction(execCtx, &result, &logs)

	rt, cleanup, err := newFunctionRuntime(execCtx, func() { stopForWait(errFunctionWaited) })
	if err != nil {
		return failedRun(execCtx, logs, err)
	}
	defer cleanup()

	ctx := rt.Context()

	if err := removeQJSOnlyGlobals(ctx); err != nil {
		return failedRun(execCtx, logs, err)
	}

	logs = installConsole(ctx)

	if err := installEvent(ctx, eventJSON); err != nil {
		return failedRun(execCtx, logs, err)
	}

	encoded, err := evaluateFunction(ctx, code)
	if err != nil {
		return failedRun(execCtx, logs, err)
	}

	if errors.Is(context.Cause(execCtx), errFunctionWaited) {
		return failedRun(execCtx, logs, errFunctionWaited)
	}

	return runFunctionResult{LogLines: logs.lines(), Output: encoded}
}

// newFunctionRuntime starts a QuickJS runtime for one run, bound to
// execCtx, that calls onWait and stops the run when it would block in
// WASI poll_oneoff (see noWaitListeners).
func newFunctionRuntime(execCtx context.Context, onWait func()) (*qjs.Runtime, func(), error) {
	// qjs instantiates its WASI host module with this context, and wazero
	// compiles that module with the context's listeners.
	return startQuickJS(experimental.WithFunctionListenerFactory(execCtx, noWaitListeners(onWait)))
}

// noWaitListeners stops a run that calls WASI poll_oneoff, which is how
// qjs:os's sleep and timers wait; the module stays importable even with
// the globals removed. wazero serves the wait with time.Sleep, which
// neither the run's deadline nor the request can interrupt, so a long
// sleep would hold a run slot for as long as it asks. CloudFront
// Functions have no timers and run synchronously to completion, and a
// run that does neither never calls poll_oneoff.
func noWaitListeners(onWait func()) experimental.FunctionListenerFactory {
	return experimental.FunctionListenerFactoryFunc(func(def api.FunctionDefinition) experimental.FunctionListener {
		if def.ModuleName() != "wasi_snapshot_preview1" || def.Name() != "poll_oneoff" {
			return nil
		}

		return experimental.FunctionListenerFunc(func(context.Context, api.Module, api.FunctionDefinition, []uint64, experimental.StackIterator) {
			// onWait ends the run's context, which matters when the wait
			// comes from a Go callback such as console.log: qjs turns a
			// panic there into an exception the script could catch.
			// Elsewhere wazero turns the panic into the call's error, and
			// qjs that into a panic that recoverRunFunction reports.
			onWait()
			panic(errFunctionWaited)
		})
	})
}

// startQuickJS starts a QuickJS runtime bound to ctx. The runtime's file
// system is a path that does not exist, inside a directory created for
// this run, so the script can neither read nor create files (qjs would
// otherwise mount kumo's working directory read-write). Its stdout and
// stderr are discarded. The returned cleanup closes the runtime and
// removes the directory.
func startQuickJS(ctx context.Context) (*qjs.Runtime, func(), error) {
	dir, err := os.MkdirTemp("", "kumo-cloudfront-function-")
	if err != nil {
		return nil, nil, fmt.Errorf("create function sandbox: %w", err)
	}

	rt, err := qjs.New(qjs.Option{
		// qjs instantiates the module with this context, which is how
		// the capped allocator reaches wazero.
		Context:            experimental.WithMemoryAllocator(ctx, cappedMemoryAllocator),
		CloseOnContextDone: true,
		CWD:                filepath.Join(dir, "no-file-system"),
		Stdout:             io.Discard,
		Stderr:             io.Discard,
	})
	if err != nil {
		_ = os.RemoveAll(dir)

		return nil, nil, fmt.Errorf("create qjs runtime: %w", err)
	}

	cleanup := func() {
		// Closing a runtime whose module wazero already closed, because
		// the run's context ended, panics inside qjs; the run's result
		// stands.
		defer func() { _ = recover() }()
		defer func() { _ = os.RemoveAll(dir) }()

		rt.Close()
	}

	return rt, cleanup, nil
}

// cappedMemory backs a run's WebAssembly memory and refuses to grow it
// past functionMemoryLimit. The module's malloc then fails and QuickJS
// throws "out of memory". qjs's own MemoryLimit does not bound the heap:
// in this build it refuses only a single allocation larger than the
// limit, and many smaller ones pass.
type cappedMemory struct {
	buf []byte
}

var cappedMemoryAllocator = experimental.MemoryAllocatorFunc(func(capacity, _ uint64) experimental.LinearMemory {
	return &cappedMemory{buf: make([]byte, 0, min(capacity, functionMemoryLimit))}
})

func (m *cappedMemory) Reallocate(size uint64) []byte {
	if size > functionMemoryLimit {
		return nil
	}

	if size <= uint64(cap(m.buf)) {
		m.buf = m.buf[:size]

		return m.buf
	}

	grown := make([]byte, size, min(max(size, 2*uint64(cap(m.buf))), functionMemoryLimit))
	copy(grown, m.buf)
	m.buf = grown

	return m.buf
}

func (m *cappedMemory) Free() { m.buf = nil }

func removeQJSOnlyGlobals(ctx *qjs.Context) error {
	src := "delete globalThis." + strings.Join(qjsOnlyGlobals, "; delete globalThis.") + ";"

	value, err := ctx.Eval("kumo-sandbox.js", qjs.Code(src))
	if err != nil {
		return fmt.Errorf("prepare function sandbox: %w", err)
	}

	value.Free()

	return nil
}

// evaluateFunction runs the source, calls handler(event), waits for the
// handler's promise if it returned one, and serialises the result.
func evaluateFunction(ctx *qjs.Context, code []byte) (string, error) {
	value, err := ctx.Eval("cloudfront-function.js", qjs.Code(string(code)))
	if err != nil {
		return "", fmt.Errorf("evaluate function source: %w", err)
	}

	if value != nil {
		value.Free()
	}

	handler := ctx.Global().GetPropertyStr("handler")
	defer handler.Free()

	if !handler.IsFunction() {
		return "", errMissingFunctionHandle
	}

	ev := ctx.Global().GetPropertyStr("event")
	defer ev.Free()

	out, err := ctx.Invoke(handler, ctx.Global(), ev)
	if err != nil {
		return "", fmt.Errorf("invoke function handler: %w", err)
	}

	if out.IsPromise() {
		// Await takes ownership of the promise and returns the settled
		// value, or the rejection as an error.
		if out, err = out.Await(); err != nil {
			return "", fmt.Errorf("invoke function handler: %w", err)
		}
	}

	defer out.Free()

	return encodeReturn(out)
}

// failedRun reports err, or what stopped the script when that was a
// wait (without the stack traces wazero and qjs wrap it in) or the end
// of the run's context.
func failedRun(execCtx context.Context, logs *console, err error) runFunctionResult {
	if errors.Is(err, errFunctionWaited) {
		err = errFunctionWaited
	} else if ctxErr := runContextError(execCtx); ctxErr != nil {
		err = ctxErr
	}

	return runFunctionResult{LogLines: logs.lines(), Error: err.Error()}
}

func runContextError(execCtx context.Context) error {
	switch {
	case errors.Is(context.Cause(execCtx), errFunctionWaited):
		return errFunctionWaited
	case errors.Is(execCtx.Err(), context.DeadlineExceeded):
		return errExecutionTimeout
	case execCtx.Err() != nil:
		return errExecutionCanceled
	default:
		return nil
	}
}

// recoverRunFunction turns a panic from qjs, which is how it reports a
// module that wazero closed when the run's context ended, into the
// run's error.
func recoverRunFunction(execCtx context.Context, result *runFunctionResult, logs **console) {
	if recovered := recover(); recovered != nil {
		err, ok := recovered.(error)
		if !ok {
			err = fmt.Errorf("%v", recovered)
		}

		*result = failedRun(execCtx, *logs, err)
	}
}

// console accumulates log/info/warn/error lines, with both line-count
// and byte-total caps so a misbehaving (or hostile) handler can't fill
// kumo's heap by spamming console output before the execution timeout
// fires. Once either cap is hit, further calls become no-ops.
type console struct {
	buf       []string
	totalSize int
}

func (c *console) lines() []string { return append([]string(nil), c.buf...) }

func (c *console) emit(args []*qjs.Value) {
	// a.String() can run the script's toString, which can log in turn,
	// so the budget is read again after every conversion, and no
	// argument is converted once the budget is spent.
	var line strings.Builder

	for i, a := range args {
		if i > 0 && line.Len() < c.remaining() {
			line.WriteByte(' ')
		}

		if c.full() || line.Len() >= c.remaining() {
			break
		}

		part := a.String()
		if room := c.remaining() - line.Len(); len(part) > room {
			part = part[:max(room, 0)]
		}

		line.WriteString(part)
	}

	if c.full() {
		return
	}

	// Truncate an oversize line rather than drop it: that makes
	// debugging an over-logging script easier than a silent miss.
	out := line.String()
	if len(out) > c.remaining() {
		out = out[:c.remaining()]
	}

	c.buf = append(c.buf, out)
	c.totalSize += len(out)
}

func (c *console) remaining() int { return maxConsoleLogBytes - c.totalSize }

func (c *console) full() bool {
	return len(c.buf) >= maxConsoleLogLines || c.totalSize >= maxConsoleLogBytes
}

// installConsole exposes a console.log/info/warn/error global. The four
// share the same accumulator — real CloudFront Functions only have
// console.log, but accepting the others avoids spurious failures from
// scripts that lifted from a Node.js codebase.
func installConsole(ctx *qjs.Context) *console {
	c := &console{}

	emit := func(this *qjs.This) (*qjs.Value, error) {
		c.emit(this.Args())

		return this.Context().NewUndefined(), nil
	}

	cons := ctx.NewObject()
	for _, name := range []string{"log", "info", "warn", "error"} {
		cons.SetPropertyStr(name, ctx.Function(emit))
	}

	ctx.Global().SetPropertyStr("console", cons)

	return c
}

// installEvent decodes the JSON event into a JS object and binds it
// to the global `event` name.
func installEvent(ctx *qjs.Context, eventJSON string) error {
	if strings.TrimSpace(eventJSON) == "" {
		ctx.Global().SetPropertyStr("event", ctx.NewNull())

		return nil
	}

	var parsed any
	if err := json.Unmarshal([]byte(eventJSON), &parsed); err != nil {
		return fmt.Errorf("invalid event JSON: %w", err)
	}

	ctx.Global().SetPropertyStr("event", ctx.ParseJSON(eventJSON))

	return nil
}

// encodeReturn serialises the handler's return value back into JSON
// the way CloudFront returns FunctionOutput.
func encodeReturn(v *qjs.Value) (string, error) {
	if v == nil || v.IsUndefined() || v.IsNull() {
		return "", nil
	}

	out, err := v.JSONStringify()
	if err != nil {
		return "", fmt.Errorf("failed to encode handler return: %w", err)
	}

	return out, nil
}
