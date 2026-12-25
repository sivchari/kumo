package cloudfront

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/fastschema/qjs"
	"github.com/google/uuid"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// runFunctionResult is what one run produced: stdout-like log lines
// from console.log calls, the JSON-serialised return value of the
// handler (functionOutput turns it into FunctionOutput), and any error
// message from the JS runtime.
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
	// any function that fits on CloudFront. It must stay well below
	// kumo's own memory: growing the memory copies it, so a run can leave
	// twice the limit as garbage, and maxConcurrentFunctionRuns runs do
	// so at once.
	functionMemoryLimit = 16 << 20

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

// consoleNoString is logged for a value that has no string form, such as
// a symbol or an object whose toString throws.
const consoleNoString = "[value without a string form]"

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
	errFunctionEngine        = errors.New("the run failed inside the JavaScript engine; kumo's log has the reason")
	errFunctionCrashed       = errors.New("function crashed the JavaScript engine, most likely with a stack overflow: kumo has room for about 200 nested calls")
)

var functionRunSlots = make(chan struct{}, maxConcurrentFunctionRuns)

var (
	quickJSCompiled  atomic.Bool
	quickJSCompileMu sync.Mutex

	// waitlessWASI is the WASI module of every run, set by
	// compileQuickJS (see newWaitlessWASI).
	waitlessWASI api.Module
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

	wasi, err := newWaitlessWASI(context.Background())
	if err != nil {
		return err
	}

	waitlessWASI = wasi

	_, cleanup, err := startQuickJS(context.Background(), &console{})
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
// JSON-serialised into Output. console.log calls accumulate
// into LogLines. The run stops when ctx is done or after
// functionExecutionTimeout.
func runFunction(ctx context.Context, code []byte, eventJSON string) runFunctionResult {
	return runFunctionWithin(ctx, functionExecutionTimeout, code, eventJSON)
}

func runFunctionWithin(parent context.Context, timeout time.Duration, code []byte, eventJSON string) runFunctionResult {
	logs := &console{}

	if err := compileQuickJS(); err != nil {
		return failedRun(parent, logs, &engineError{err})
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

	rt, cleanup, err := newFunctionRuntime(execCtx, logs, func() { stopForWait(errFunctionWaited) })
	if err != nil {
		return failedRun(execCtx, logs, &engineError{err})
	}
	defer cleanup()

	result := runInRuntime(execCtx, rt, logs, code, eventJSON)
	if stackOverflowed(rt) {
		// Whatever the script did after that, it did in a damaged engine.
		return runFunctionResult{LogLines: result.LogLines, Error: errFunctionCrashed.Error()}
	}

	return result
}

func runInRuntime(execCtx context.Context, rt *qjs.Runtime, logs *console, code []byte, eventJSON string) (result runFunctionResult) {
	defer recoverRunFunction(execCtx, &result, logs)

	ctx := rt.Context()

	if err := removeQJSOnlyGlobals(ctx); err != nil {
		return failedRun(execCtx, logs, err)
	}

	installConsole(rt, logs)

	event, err := parseEvent(ctx, eventJSON)
	if err != nil {
		return failedRun(execCtx, logs, err)
	}

	// Taken before the script runs, which could replace it.
	stringify, err := ctx.Eval("kumo-stringify.js", qjs.Code("JSON.stringify"))
	if err != nil {
		return failedRun(execCtx, logs, fmt.Errorf("prepare function result encoder: %w", err))
	}

	encoded, err := evaluateFunction(ctx, code, event, stringify)
	if err != nil {
		return failedRun(execCtx, logs, err)
	}

	if errors.Is(context.Cause(execCtx), errFunctionWaited) {
		return failedRun(execCtx, logs, errFunctionWaited)
	}

	return runFunctionResult{LogLines: logs.lines(), Output: encoded}
}

// newFunctionRuntime starts a QuickJS runtime for one run, bound to
// execCtx, that logs to logs, and that calls onWait and stops the run when
// it would block in WASI poll_oneoff (see newWaitlessWASI).
func newFunctionRuntime(execCtx context.Context, logs *console, onWait func()) (*qjs.Runtime, func(), error) {
	return startQuickJS(context.WithValue(execCtx, onWaitKey{}, onWait), logs)
}

// onWaitKey is the context key of a run's onWait function.
type onWaitKey struct{}

// newWaitlessWASI returns WASI with a poll_oneoff that stops the run.
// That is how qjs:os's sleep and timers wait; the module stays importable
// even with the globals removed. wazero serves the wait with time.Sleep,
// which neither the run's deadline nor the request can interrupt, so a
// long sleep would hold a run slot for as long as it asks. CloudFront
// Functions have no timers and run synchronously to completion, and a run
// that does neither never calls poll_oneoff.
//
// The module keeps no state of its own, so all runs share it. A wazero
// function listener could stop the wait too, but wazero compiles
// listener code for every runtime and never releases it.
func newWaitlessWASI(ctx context.Context) (api.Module, error) {
	runtime := wazero.NewRuntime(ctx)

	builder := runtime.NewHostModuleBuilder(wasi_snapshot_preview1.ModuleName)
	wasi_snapshot_preview1.NewFunctionExporter().ExportFunctions(builder)

	i32 := api.ValueTypeI32
	builder.NewFunctionBuilder().
		WithGoFunction(api.GoFunc(stopWaitingRun), []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32}).
		Export("poll_oneoff")

	compiled, err := builder.Compile(ctx)
	if err != nil {
		return nil, fmt.Errorf("compile WASI module: %w", err)
	}

	// Not builder.Instantiate or runtime.Module: they return a wrapper
	// that wazero does not accept from an import resolver.
	wasi, err := runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		return nil, fmt.Errorf("instantiate WASI module: %w", err)
	}

	return wasi, nil
}

func stopWaitingRun(ctx context.Context, _ []uint64) {
	// onWait ends the run's context, which matters when the wait comes
	// from the toString of a logged value: consoleString recovers a panic
	// there and the script would go on. Elsewhere wazero turns the
	// panic into the call's error, and qjs that into a panic that
	// recoverRunFunction reports.
	if onWait, ok := ctx.Value(onWaitKey{}).(func()); ok {
		onWait()
	}

	panic(errFunctionWaited)
}

// noFileSystem is the root of every run's file system: a path that does
// not exist, in a directory that does not exist either and has a random
// name. A script can neither read nor create files there, not even the
// root itself (qjs would otherwise mount kumo's working directory
// read-write), and kumo needs no writable directory for it.
var noFileSystem = filepath.Join(os.TempDir(), "kumo-no-file-system-"+uuid.NewString(), "root")

// startQuickJS starts a QuickJS runtime bound to ctx, without a file
// system, with its stdout and stderr discarded, and with console calls
// going to logs. The returned cleanup closes the runtime.
func startQuickJS(ctx context.Context, logs *console) (*qjs.Runtime, func(), error) {
	rt, err := qjs.New(qjs.Option{
		// qjs instantiates the module with this context, which is how
		// the capped allocator and the WASI module reach wazero.
		Context: experimental.WithImportResolver(
			experimental.WithMemoryAllocator(ctx, cappedMemoryAllocator), resolveFunctionImport),
		CloseOnContextDone: true,
		CWD:                noFileSystem,
		ProxyFunction:      logs.call,
		Stdout:             io.Discard,
		Stderr:             io.Discard,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create qjs runtime: %w", err)
	}

	return rt, func() { closeQuickJS(rt) }, nil
}

// resolveFunctionImport gives QuickJS waitlessWASI in place of the WASI
// module qjs creates. Its other import comes from qjs.
func resolveFunctionImport(name string) api.Module {
	if name == wasi_snapshot_preview1.ModuleName {
		return waitlessWASI
	}

	return nil
}

// closeQuickJS releases everything qjs.New created. qjs's own Close
// closes only the QuickJS module and leaves the wazero runtime with the
// host modules qjs compiles for every runtime; they would stay in the
// compilation cache the runtimes share for as long as kumo runs. qjs does
// not expose the wazero runtime, so it is read from the unexported field.
// Closing it closes the QuickJS module as well.
func closeQuickJS(rt *qjs.Runtime) {
	field := reflect.ValueOf(rt).Elem().FieldByName("wrt")
	if field.IsValid() && field.Type() == reflect.TypeFor[wazero.Runtime]() {
		// The run's context may have ended, which must not stop this.
		_ = (*(*wazero.Runtime)(unsafe.Pointer(field.UnsafeAddr()))).Close(context.Background()) //nolint:gosec // G103: the field's type is checked above

		return
	}

	// Another version of qjs. Its Close panics when wazero already closed
	// the module because the run's context ended; the run's result stands.
	defer func() { _ = recover() }()

	rt.Close()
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
// handler's promise if it returned one, and serialises the result with
// stringify.
func evaluateFunction(ctx *qjs.Context, code []byte, event, stringify *qjs.Value) (string, error) {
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

	out, err := ctx.Invoke(handler, ctx.Global(), event)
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

	return encodeReturn(ctx, stringify, out)
}

// failedRun reports err, or what stopped the script when that was a wait
// or the end of the run's context. An engineError goes to kumo's log and is
// reported as a fixed message.
func failedRun(execCtx context.Context, logs *console, err error) runFunctionResult {
	var engineErr *engineError

	if errors.Is(err, errFunctionWaited) {
		err = errFunctionWaited
	} else if ctxErr := runContextError(execCtx); ctxErr != nil {
		err = ctxErr
	} else if errors.As(err, &engineErr) {
		slog.Error("a CloudFront function run failed inside the JavaScript engine", "error", engineErr.err)

		err = engineErr.public()
	}

	return runFunctionResult{LogLines: logs.lines(), Error: err.Error()}
}

// engineError is a failure of qjs or wazero rather than an exception of the
// script. Its message is for kumo's log only: qjs puts a goroutine dump
// with the paths of kumo's build into it.
type engineError struct{ err error }

func (e *engineError) Error() string { return e.err.Error() }

func (e *engineError) Unwrap() error { return e.err }

// public is what the caller of TestFunction gets to see.
func (e *engineError) public() error {
	if isWasmTrap(e.err) {
		return errFunctionCrashed
	}

	return errFunctionEngine
}

// The lowest KiB of the stack in qjs v0.0.6's QuickJS build, whose 64 KiB
// stack ends at 165408, the initial value of its stack pointer. It stays
// zero until a run has all but used up the stack.
const (
	stackGuardStart = 165408 - 64<<10
	stackGuardSize  = 1 << 10
)

// stackOverflowed reports whether the run reached the end of QuickJS's
// stack. This build does not check for it, and its constants lie below the
// stack, so deep recursion overwrites them: the script then traps, fails
// with an unrelated error or returns a wrong result
// (https://github.com/fastschema/qjs/issues/47). The memory of a run whose
// context ended is gone; that run failed anyway.
func stackOverflowed(rt *qjs.Runtime) bool {
	guard, err := rt.Mem().Read(stackGuardStart, stackGuardSize)

	return err == nil && slices.ContainsFunc(guard, func(b byte) bool { return b != 0 })
}

// isWasmTrap reports whether err is a WebAssembly trap. wazero keeps the
// type of its trap errors internal, which leaves their message to tell
// them by.
func isWasmTrap(err error) bool {
	return strings.Contains(err.Error(), "wasm error: ")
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
// WebAssembly call that failed, for example because wazero closed the
// module when the run's context ended, into the run's error.
func recoverRunFunction(execCtx context.Context, result *runFunctionResult, logs *console) {
	if recovered := recover(); recovered != nil {
		err, ok := recovered.(error)
		if !ok {
			err = fmt.Errorf("%v", recovered)
		}

		*result = failedRun(execCtx, logs, &engineError{err})
	}
}

// console accumulates log/info/warn/error lines, with both line-count
// and byte-total caps so a misbehaving (or hostile) handler can't fill
// kumo's heap by spamming console output before the execution timeout
// fires. Once either cap is hit, further calls become no-ops.
type console struct {
	rt        *qjs.Runtime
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

		part := consoleString(a)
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

// consoleString converts a logged value the way String(value) does, but
// gives consoleNoString where that would throw: a log call should not
// fail the function. qjs reports the exception as a panic and clears it.
// A run that ended or overflowed its stack meanwhile still fails.
func consoleString(v *qjs.Value) (s string) {
	defer func() {
		if recover() != nil {
			s = consoleNoString
		}
	}()

	return v.String()
}

func (c *console) remaining() int { return maxConsoleLogBytes - c.totalSize }

func (c *console) full() bool {
	return len(c.buf) >= maxConsoleLogLines || c.totalSize >= maxConsoleLogBytes
}

// installConsole exposes a console.log/info/warn/error global that writes
// to c. Real CloudFront Functions only have console.log, but accepting the
// others avoids spurious failures from scripts that lifted from a Node.js
// codebase.
func installConsole(rt *qjs.Runtime, c *console) {
	c.rt = rt

	ctx := rt.Context()
	cons := ctx.NewObject()

	for _, name := range []string{"log", "info", "warn", "error"} {
		// The zeros are IDs for qjs's own host function; see call.
		cons.SetPropertyStr(name, ctx.Call("QJS_CreateFunctionProxy", ctx.Raw(), 0, 0, 0))
	}

	ctx.Global().SetPropertyStr("console", cons)
}

// qjsProxyArgs is how many arguments QJS_CreateFunctionProxy's JavaScript
// function passes to the host function before those of the script. qjs
// checks that they are there.
const qjsProxyArgs = 4

// call is the host function behind console.log and its aliases. It replaces
// qjs's own, which finds the Go function to call by the IDs in its first
// arguments and gives the script a goroutine dump when that panics. A
// script can cause this, because the arguments go through
// Function.prototype.call, which it can replace. The console is the only Go
// function here, so call needs no IDs, and a script that changes the
// arguments only changes what it logs.
func (c *console) call(_ context.Context, module api.Module, _ uint32, _ uint64, argc, argv uint32) uint64 {
	args := make([]*qjs.Value, 0, max(argc, qjsProxyArgs)-qjsProxyArgs)

	for i := uint32(qjsProxyArgs); i < argc; i++ {
		raw, ok := module.Memory().ReadUint64Le(argv + i*8)
		if !ok {
			break
		}

		args = append(args, c.rt.Context().NewValue(qjs.NewHandle(c.rt, raw)))
	}

	c.emit(args)

	return c.rt.Context().NewUndefined().Raw()
}

// parseEvent decodes the JSON event into a JS value. The script sees it
// only as the handler's argument, never as a global.
func parseEvent(ctx *qjs.Context, eventJSON string) (*qjs.Value, error) {
	if strings.TrimSpace(eventJSON) == "" {
		return ctx.NewNull(), nil
	}

	var parsed any
	if err := json.Unmarshal([]byte(eventJSON), &parsed); err != nil {
		return nil, fmt.Errorf("invalid event JSON: %w", err)
	}

	return ctx.ParseJSON(eventJSON), nil
}

// encodeReturn serialises the handler's return value back into JSON with
// stringify, the script's JSON.stringify. qjs's own JSONStringify reads the
// string after freeing it, so once a script has used the heap the result
// can come back corrupted or empty
// (https://github.com/fastschema/qjs/issues/44).
func encodeReturn(ctx *qjs.Context, stringify, v *qjs.Value) (string, error) {
	if v == nil || v.IsUndefined() || v.IsNull() {
		return "", nil
	}

	encoded, err := ctx.Invoke(stringify, ctx.NewUndefined(), v)
	if err != nil {
		return "", fmt.Errorf("failed to encode handler return: %w", err)
	}
	defer encoded.Free()

	return encoded.String(), nil
}
