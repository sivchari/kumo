package lambda

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// runtimePickupTimeout bounds how long an invocation waits to be picked up by
// a polling handler. It is a kumo-side limit with no AWS counterpart; once a
// handler has the invocation, the function's own Timeout applies instead.
const runtimePickupTimeout = 30 * time.Second

// defaultFunctionTimeout is Lambda's default function timeout, used when a
// function has no Timeout configured.
const defaultFunctionTimeout = 3 * time.Second

// runtimeStopGrace is how long, once kumo is shutting down, an invocation a
// handler has taken still waits for its response. It is enough for a response
// that is being sent, and short enough that shutdown stays quick when none is.
const runtimeStopGrace = time.Second

// errRuntimeNoPoller is returned when no handler polls next and picks up an
// invocation within the pickup timeout — nobody ever started the work, which
// AWS treats as a system-level delivery failure (retried with backoff).
var errRuntimeNoPoller = errors.New("no runtime handler available to poll the invocation")

// errRuntimeResponseTimeout is returned when a handler polled next and took
// the invocation but never posted a response or error before the function's
// timeout — the function timed out, which AWS treats as a function error
// (limited retries).
var errRuntimeResponseTimeout = errors.New("runtime handler did not respond before the function timeout")

// errRuntimeStopped ends the waits on handlers when kumo shuts down.
var errRuntimeStopped = errors.New("lambda: kumo is shutting down")

// errRuntimeFunctionDeleted ends the wait for a handler to pick up an
// invocation of a function that has been deleted.
var errRuntimeFunctionDeleted = errors.New("lambda: function deleted before a handler picked up the invocation")

// runtimeBroker bridges kumo invocations to handlers that speak the AWS
// Lambda Runtime API (lambda.Start). A handler polls next for its function;
// kumo hands it queued invocations and collects the responses.
type runtimeBroker struct {
	mu    sync.Mutex
	funcs map[string]*funcRuntime

	// stopped is closed by stop.
	stopped  chan struct{}
	stopOnce sync.Once
}

type funcRuntime struct {
	invocations chan *runtimeInvocation

	mu sync.Mutex
	// pending holds the attempt in progress of each request ID.
	pending map[string]*runtimeInvocation

	// The fields below are guarded by runtimeBroker.mu.

	// polling counts the handlers waiting in next.
	polling int
	// answerBy maps each invocation a handler holds to the deadline it was
	// given. Past that, the handler counts as gone.
	answerBy map[string]time.Time
	// forgotten is set when the function is deleted and cleared when a handler
	// polls, takes an invocation or answers one.
	forgotten bool
	// deleted is closed, and replaced, when the function is deleted.
	deleted chan struct{}
}

// busy reports whether a handler holds an invocation it can still answer. The
// caller must hold runtimeBroker.mu.
func (fr *funcRuntime) busy() bool {
	now := time.Now()

	maps.DeleteFunc(fr.answerBy, func(_ string, deadline time.Time) bool { return !now.Before(deadline) })

	return len(fr.answerBy) > 0
}

type runtimeInvocation struct {
	id      string
	payload []byte

	// timeout is the function's execution timeout. The handler that picks
	// up the invocation is given a deadline this far in the future.
	timeout time.Duration

	// functionARN is the ARN the handler is told it was invoked as: it ends in
	// the version or alias the caller named, if any.
	functionARN string

	// attemptID is new for every hand over. id and traceHeader are too unless
	// the caller sets them, as it does for the attempts to deliver one event.
	attemptID   string
	traceHeader string

	// earlier holds the attempt IDs of the attempts to deliver the event made
	// before this one.
	earlier []string

	// clientContext is the JSON of the caller's client context, or empty.
	clientContext string

	// results receives the handler's answer, which counts only once a handler
	// has taken this attempt. taken and takenAt are guarded by funcRuntime.mu.
	results chan runtimeResult
	taken   bool
	takenAt time.Time
}

// errInvalidInvocationID is the error of an answer that names an attempt which
// was never one of the request.
const errInvalidInvocationID = "InvalidInvocationId"

// maxClientContextLength is the limit on the base64 text of a client context.
const maxClientContextLength = 3583

// decodeClientContext returns the JSON a runtime is given for the
// X-Amz-Client-Context of an invocation. It reports false if encoded is not a
// base64-encoded JSON object within the length limit.
// https://docs.aws.amazon.com/lambda/latest/api/API_Invoke.html#API_Invoke_RequestParameters
func decodeClientContext(encoded string) (string, bool) {
	if encoded == "" {
		return "", true
	}

	if len(encoded) > maxClientContextLength {
		return "", false
	}

	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(encoded, "="))
	if err != nil {
		return "", false
	}

	var compact bytes.Buffer
	if json.Compact(&compact, decoded) != nil || compact.Bytes()[0] != '{' {
		return "", false
	}

	return compact.String(), true
}

// newTraceHeader returns an X-Ray tracing header for an invocation. kumo does
// not trace, so it never says that the request was sampled.
func newTraceHeader() string {
	var id [20]byte

	_, _ = rand.Read(id[:]) // never fails

	return fmt.Sprintf("Root=1-%08x-%x;Parent=%x;Sampled=0", time.Now().Unix(), id[:12], id[12:])
}

type runtimeResult struct {
	payload []byte
	errored bool
	// duration is how long the handler took from taking the invocation.
	duration time.Duration
}

func newRuntimeBroker() *runtimeBroker {
	return &runtimeBroker{
		funcs:   make(map[string]*funcRuntime),
		stopped: make(chan struct{}),
	}
}

// stop ends every wait for a handler, current and future.
func (b *runtimeBroker) stop() {
	b.stopOnce.Do(func() { close(b.stopped) })
}

// registered reports whether the function is backed by a Runtime API handler:
// one is polling for it or processing an invocation now, or has polled since it
// was last deleted.
func (b *runtimeBroker) registered(fn string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	fr, ok := b.funcs[fn]

	return ok && (!fr.forgotten || fr.polling > 0 || fr.busy())
}

// forget drops the registration of a deleted function and ends the waits for a
// handler to pick up its invocations. A handler that is polling or processing
// one stays.
func (b *runtimeBroker) forget(fn string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	fr, ok := b.funcs[fn]
	if !ok {
		return
	}

	fr.forgotten = true
	close(fr.deleted)
	fr.deleted = make(chan struct{})
}

// get returns (creating if needed) the per-function runtime state.
func (b *runtimeBroker) get(fn string) *funcRuntime {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.getLocked(fn)
}

func (b *runtimeBroker) getLocked(fn string) *funcRuntime {
	fr, ok := b.funcs[fn]
	if !ok {
		fr = &funcRuntime{
			invocations: make(chan *runtimeInvocation),
			pending:     make(map[string]*runtimeInvocation),
			answerBy:    make(map[string]time.Time),
			deleted:     make(chan struct{}),
		}
		b.funcs[fn] = fr
	}

	return fr
}

// target returns the state an invocation of fn is handed to and the channel
// that is closed if fn is deleted meanwhile.
func (b *runtimeBroker) target(fn string) (*funcRuntime, <-chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()

	fr := b.getLocked(fn)

	return fr, fr.deleted
}

// startPolling records a handler waiting in next, which registers the function.
func (b *runtimeBroker) startPolling(fr *funcRuntime) {
	b.mu.Lock()
	defer b.mu.Unlock()

	fr.polling++
	fr.forgotten = false
}

// stopPolling records that a handler left next, holding inv unless it is nil.
func (b *runtimeBroker) stopPolling(fr *funcRuntime, inv *runtimeInvocation) {
	b.mu.Lock()
	defer b.mu.Unlock()

	fr.polling--

	if inv == nil {
		return
	}

	// Drops the invocations no handler answered in time.
	fr.busy()
	fr.answerBy[inv.id] = time.Now().Add(inv.timeout)
	fr.forgotten = false
}

// answered records a handler's answer. The handler polls next, so it registers
// the function until it does.
func (b *runtimeBroker) answered(fr *funcRuntime, id string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if _, ok := fr.answerBy[id]; ok {
		delete(fr.answerBy, id)
		fr.forgotten = false
	}
}

// functionTimeout returns fn's configured execution timeout.
func functionTimeout(fn *Function) time.Duration {
	if fn.Timeout <= 0 {
		return defaultFunctionTimeout
	}

	return time.Duration(fn.Timeout) * time.Second
}

// invoke hands an invocation to a polling handler and waits for its
// response. It waits up to pickupTimeout for a handler to take the
// invocation from next, then up to timeout (the function's execution
// timeout, also reported to the handler as its deadline) for a
// response/error. Callers that want async (fire-and-forget-but-not-really)
// semantics should queue a runtimeDeliverer on the asyncDispatcher instead
// of calling invoke directly — see invokeViaRuntime.
func (b *runtimeBroker) invoke(ctx context.Context, fn string, payload []byte, pickupTimeout, timeout time.Duration) (runtimeResult, error) {
	return b.handOver(ctx, fn, &runtimeInvocation{payload: payload, timeout: timeout}, pickupTimeout)
}

// handOver is invoke for an invocation the caller has described. It assigns the
// attempt ID, and the request ID and the trace header if inv has none.
func (b *runtimeBroker) handOver(ctx context.Context, fn string, inv *runtimeInvocation, pickupTimeout time.Duration) (runtimeResult, error) {
	fr, deleted := b.target(fn)
	inv.id = cmp.Or(inv.id, uuid.New().String())
	inv.attemptID = uuid.New().String()
	inv.traceHeader = cmp.Or(inv.traceHeader, newTraceHeader())

	resCh := make(chan runtimeResult, 1)
	inv.results = resCh

	fr.mu.Lock()
	fr.pending[inv.id] = inv
	fr.mu.Unlock()

	defer func() {
		fr.mu.Lock()
		delete(fr.pending, inv.id)
		fr.mu.Unlock()
	}()

	select {
	case fr.invocations <- inv:
	case <-b.stopped:
		return runtimeResult{}, errRuntimeStopped
	case <-deleted:
		return runtimeResult{}, errRuntimeFunctionDeleted
	case <-ctx.Done():
		return runtimeResult{}, fmt.Errorf("invocation canceled: %w", ctx.Err())
	case <-time.After(pickupTimeout):
		return runtimeResult{}, errRuntimeNoPoller
	}

	select {
	case res := <-resCh:
		return res, nil
	case <-b.stopped:
		return awaitResponseInFlight(ctx, resCh)
	case <-ctx.Done():
		return runtimeResult{}, fmt.Errorf("invocation canceled: %w", ctx.Err())
	case <-time.After(inv.timeout):
		return runtimeResult{}, errRuntimeResponseTimeout
	}
}

// awaitResponseInFlight waits runtimeStopGrace for a response the server may
// already be receiving: a shutting down server finishes such a request.
func awaitResponseInFlight(ctx context.Context, resCh <-chan runtimeResult) (runtimeResult, error) {
	select {
	case res := <-resCh:
		return res, nil
	case <-ctx.Done():
		return runtimeResult{}, fmt.Errorf("invocation canceled: %w", ctx.Err())
	case <-time.After(runtimeStopGrace):
		return runtimeResult{}, errRuntimeStopped
	}
}

// runtimeDeliverer delivers an event by handing it to a Runtime API handler
// through runtimeBroker's synchronous path — the async queue itself now
// provides the asynchrony, so the deliverer only ever waits for one poll/
// response round trip per attempt. Counterpart of endpointDeliverer
// (async.go) for functions backed by an InvokeEndpoint.
type runtimeDeliverer struct {
	broker *runtimeBroker
	fn     string

	// functionARN is the ARN of what the event was sent to.
	functionARN string

	// requestID and traceHeader are those of the event: every attempt to
	// deliver it has them.
	requestID, traceHeader string

	// timeout is the function's execution timeout: how long one delivery
	// attempt waits for the handler's response once it has picked up the
	// event. Zero means defaultFunctionTimeout.
	timeout time.Duration

	// pickupTimeout bounds how long one delivery attempt waits for a handler
	// to pick up the event. Zero means runtimePickupTimeout; tests inject a
	// short value so retry scenarios don't need to wait out the real 30s
	// default.
	pickupTimeout time.Duration

	// attemptIDs are those of the attempts made so far, one at a time.
	attemptIDs []string
}

// deliver hands the event to a polling handler and waits for its response.
// errRuntimeResponseTimeout means a handler took the invocation but never
// responded — the function itself timed out, so this is a function error
// with limited retries, matching AWS async semantics. Any other failure
// (nobody polled, context canceled, ...) means the work was never picked up,
// so it is a system error retried with backoff until the event's deadline. A
// handler-reported error is likewise a function error.
func (r *runtimeDeliverer) deliver(ctx context.Context, _ string, payload []byte) deliveryResult {
	pickupTimeout := r.pickupTimeout
	if pickupTimeout == 0 {
		pickupTimeout = runtimePickupTimeout
	}

	timeout := r.timeout
	if timeout == 0 {
		timeout = defaultFunctionTimeout
	}

	inv := &runtimeInvocation{
		id: r.requestID, traceHeader: r.traceHeader,
		payload: payload, timeout: timeout, functionARN: r.functionARN, earlier: r.attemptIDs,
	}

	res, err := r.broker.handOver(ctx, r.fn, inv, pickupTimeout)
	r.attemptIDs = append(r.attemptIDs, inv.attemptID)

	if err != nil {
		if errors.Is(err, errRuntimeResponseTimeout) {
			return asyncFunctionError
		}

		return asyncSystemError
	}

	if res.errored {
		return asyncFunctionError
	}

	return asyncDelivered
}

// next blocks until an invocation is queued for the function, ctx is done or
// the broker is stopped.
func (b *runtimeBroker) next(ctx context.Context, fn string) (*runtimeInvocation, error) {
	fr := b.get(fn)

	b.startPolling(fr)

	var taken *runtimeInvocation
	defer func() { b.stopPolling(fr, taken) }()

	select {
	case taken = <-fr.invocations:
		fr.mu.Lock()
		taken.taken = true
		taken.takenAt = time.Now()
		fr.mu.Unlock()

		return taken, nil
	case <-b.stopped:
		return nil, errRuntimeStopped
	case <-ctx.Done():
		return nil, fmt.Errorf("next canceled: %w", ctx.Err())
	}
}

// otherAttempt reports whether attemptID names an attempt other than the one in
// progress of the request, and if so whether it is an earlier one of the event.
//
// A handler may leave attemptID empty. Its answer then counts as that of the
// attempt in progress, even if it comes late from an earlier one: the two can't
// be told apart.
func (b *runtimeBroker) otherAttempt(fn, id, attemptID string) (other, earlier bool) {
	fr := b.get(fn)

	fr.mu.Lock()
	defer fr.mu.Unlock()

	inv := fr.pending[id]
	if inv == nil || attemptID == "" || inv.attemptID == attemptID {
		return false, false
	}

	return true, slices.Contains(inv.earlier, attemptID)
}

// respond delivers a handler's result to the waiting invoker. A result that
// arrives before a handler has taken the attempt in progress answers an earlier
// one and is dropped.
func (b *runtimeBroker) respond(fn, id string, payload []byte, errored bool) {
	fr := b.get(fn)

	b.answered(fr, id)

	var (
		ch       chan runtimeResult
		duration time.Duration
	)

	fr.mu.Lock()
	if inv := fr.pending[id]; inv != nil && inv.taken {
		ch, duration = inv.results, time.Since(inv.takenAt)
	}
	fr.mu.Unlock()

	if ch != nil {
		ch <- runtimeResult{payload: payload, errored: errored, duration: duration}
	}
}

// ---- Runtime API HTTP handlers ----
//
// These implement the subset of the AWS Lambda Runtime API that lambda.Start
// uses, under /_runtime/{functionName}/2018-06-01/runtime/... . A handler is
// pointed at kumo with AWS_LAMBDA_RUNTIME_API=<host>/_runtime/{functionName}.

// RuntimeNext handles GET .../runtime/invocation/next (long-poll).
func (s *Service) RuntimeNext(w http.ResponseWriter, r *http.Request) {
	fn := runtimeFunctionName(r.URL.Path)
	if fn == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	inv, err := s.broker.next(r.Context(), fn)
	if errors.Is(err, errRuntimeStopped) {
		// Returning without a reply would send a 200, which the handler takes
		// for an invocation.
		writeFunctionError(w, ErrServiceException, err.Error(), http.StatusServiceUnavailable)

		return
	}

	if err != nil {
		// Client (handler) disconnected.
		return
	}

	// As on AWS, the deadline is when the function times out: its Timeout
	// counted from the moment the handler picks up the invocation.
	// https://docs.aws.amazon.com/lambda/latest/dg/runtimes-api.html#runtimes-api-next
	deadline := time.Now().Add(inv.timeout).UnixMilli()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Lambda-Runtime-Aws-Request-Id", inv.id)
	w.Header().Set("Lambda-Runtime-Deadline-Ms", strconv.FormatInt(deadline, 10))
	w.Header().Set("Lambda-Runtime-Invoked-Function-Arn", inv.functionARN)
	w.Header().Set("Lambda-Runtime-Invocation-Id", inv.attemptID)
	w.Header().Set("Lambda-Runtime-Trace-Id", inv.traceHeader)

	if inv.clientContext != "" {
		w.Header().Set("Lambda-Runtime-Client-Context", inv.clientContext)
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(inv.payload)
}

// RuntimeResponse handles POST .../runtime/invocation/{requestId}/response.
func (s *Service) RuntimeResponse(w http.ResponseWriter, r *http.Request) {
	s.runtimeResult(w, r, false)
}

// RuntimeError handles POST .../runtime/invocation/{requestId}/error.
func (s *Service) RuntimeError(w http.ResponseWriter, r *http.Request) {
	s.runtimeResult(w, r, true)
}

func (s *Service) runtimeResult(w http.ResponseWriter, r *http.Request, errored bool) {
	fn := runtimeFunctionName(r.URL.Path)
	id := runtimeRequestID(r.URL.Path)

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "failed to read body", http.StatusBadRequest)

		return
	}

	// https://docs.aws.amazon.com/lambda/latest/dg/runtimes-api.html#runtimes-api-response
	other, earlier := s.broker.otherAttempt(fn, id, r.Header.Get("Lambda-Runtime-Invocation-Id"))

	switch {
	case !other:
		s.broker.respond(fn, id, body, errored)
	case earlier:
		// Lambda documents InvalidInvocationId here, but it resets the
		// environment of an attempt that timed out, so a late answer doesn't
		// reach it. kumo leaves the process running, and runtime clients, Go's
		// among them, exit on anything but 202: nothing would poll again.
		slog.Warn("lambda: dropped the late answer of an earlier attempt", "function", fn, "requestId", id)
	default:
		writeFunctionError(w, errInvalidInvocationID,
			"Invocation ID does not match the active invocation", http.StatusBadRequest)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte(`{"status":"OK"}`))
}

// RuntimeInitError handles POST .../runtime/init/error (best-effort).
func (s *Service) RuntimeInitError(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte(`{"status":"OK"}`))
}

// runtimeFunctionName extracts {functionName} from a /_runtime/{fn}/... path.
func runtimeFunctionName(path string) string {
	return segmentAfter(path, "_runtime")
}

// runtimeRequestID extracts {requestId} from a .../invocation/{id}/... path.
func runtimeRequestID(path string) string {
	return segmentAfter(path, "invocation")
}

func segmentAfter(path, marker string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		if p == marker && i+1 < len(parts) {
			return parts[i+1]
		}
	}

	return ""
}
