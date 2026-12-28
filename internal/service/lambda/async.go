package lambda

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/httpclient"
	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
)

const (
	// asyncQueueCapacity bounds each function's event queue. Enqueue never
	// blocks the Invoke handler; events beyond this are refused.
	asyncQueueCapacity = 1024

	// asyncInitialBackoff is the first retry delay after a delivery failure.
	asyncInitialBackoff = 100 * time.Millisecond

	// asyncMaxBackoff caps the exponential backoff between retries.
	asyncMaxBackoff = 5 * time.Second

	// asyncMaxEventAge is how long an event is retried after a system error
	// (endpoint unreachable) before it is dropped, mirroring Lambda's
	// default maximum event age for asynchronous invocation.
	asyncMaxEventAge = 6 * time.Hour

	// asyncMaxFunctionErrorRetries is the number of retries after the
	// endpoint responds with an error status, mirroring Lambda's default
	// of two retry attempts on function errors.
	asyncMaxFunctionErrorRetries = 2
)

// asyncDeliverer delivers one queued event to its execution target. It
// reports whether the attempt succeeded, failed as a function error (limited
// retries), or failed as a system error (retried until the event's
// deadline), mirroring AWS async invocation semantics. Implementations:
// endpointDeliverer (InvokeEndpoint) and runtimeDeliverer (Runtime API).
type asyncDeliverer interface {
	deliver(ctx context.Context, functionName string, payload []byte) deliveryResult
}

// asyncEvent is one queued asynchronous (InvocationType: Event) invocation.
type asyncEvent struct {
	deliverer asyncDeliverer
	payload   []byte
	deadline  time.Time
	// maxRetries is the number of retries after a function error; nil selects
	// the default.
	maxRetries *int
	// dropped is closed when the function is deleted; nil never is.
	dropped <-chan struct{}
}

// eventOption changes how one event is delivered.
type eventOption func(*asyncEvent)

// withSettings bounds the retries and the age of an event by settings; what
// they leave unset keeps the default.
func withSettings(settings FunctionEventInvokeSettings) eventOption {
	return func(ev *asyncEvent) {
		ev.maxRetries = settings.MaximumRetryAttempts

		if age := settings.MaximumEventAgeInSeconds; age != nil {
			ev.deadline = time.Now().Add(time.Duration(*age) * time.Second)
		}
	}
}

// asyncQueue holds the events of one function. The counts are guarded by the
// dispatcher's mu.
type asyncQueue struct {
	events chan *asyncEvent
	// removed is closed when the function is deleted.
	removed chan struct{}
	// unsettled counts the events neither delivered nor dropped, and awaited
	// those of them that can still be delivered once the server has stopped
	// listening.
	unsettled, awaited int
}

// asyncDispatcher queues Event invocations per function and delivers them in
// FIFO order via each event's asyncDeliverer (InvokeEndpoint or Runtime API).
// Delivery is retried with exponential backoff, so a 202 from Invoke means
// "accepted for delivery" rather than "attempted once" (issue #803).
//
// A dispatcher lives as long as the process, which may use it inside a
// testing/synctest bubble and outside of it. So it keeps no channel or goroutine
// made in a bubble, and no goroutine blocks on a channel made outside of one.
type asyncDispatcher struct {
	// client calls InvokeEndpoints, for synchronous invocations too.
	client *http.Client

	// ctx ends when the dispatcher closes.
	ctx    context.Context
	cancel context.CancelFunc

	initialBackoff time.Duration
	maxBackoff     time.Duration
	maxEventAge    time.Duration

	// drains are the drain goroutines.
	drains service.Group

	mu sync.Mutex
	// queues holds the queues that have a drain goroutine.
	queues map[string]*asyncQueue
	gates  map[string]invokeGate
	// settled, when await asked for it, is closed once the counts of a queue
	// go down. It is made on demand, not kept: a channel made outside of a
	// testing/synctest bubble stops the bubble's clock, and one made inside
	// must not outlive it.
	settled chan struct{}
}

func newAsyncDispatcher() *asyncDispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	// A context makes its channel on first use, which may be inside a bubble.
	ctx.Done()

	return &asyncDispatcher{
		client:         &http.Client{Transport: httpclient.NewSwitchableTransport(httpclient.NewTransport())},
		ctx:            ctx,
		cancel:         cancel,
		initialBackoff: asyncInitialBackoff,
		maxBackoff:     asyncMaxBackoff,
		maxEventAge:    asyncMaxEventAge,
		queues:         make(map[string]*asyncQueue),
		gates:          make(map[string]invokeGate),
	}
}

// gate returns (creating if needed) the semaphore that serializes every
// InvokeEndpoint HTTP call for functionName, synchronous and asynchronous
// alike, so a single-concurrency endpoint (e.g. the Lambda RIE) never
// receives two overlapping requests (issue #859). The dispatcher's own mu
// only guards the lookup/creation below; it is never held while a caller
// blocks on the returned gate.
func (d *asyncDispatcher) gate(functionName string) invokeGate {
	d.mu.Lock()
	defer d.mu.Unlock()

	g, ok := d.gates[functionName]
	if !ok {
		g = newInvokeGate()
		d.gates[functionName] = g
	}

	return g
}

// invokeGate is a binary semaphore that serializes InvokeEndpoint HTTP calls
// for one function across the synchronous and asynchronous invoke paths; its
// copies share it. Acquisition is context-aware: a caller gives up waiting when
// its context is done instead of blocking forever on a peer that never releases
// the gate. This matters most for the async drain goroutine, whose delivery
// context is canceled when the dispatcher closes — without that, a stuck
// synchronous invoke holding the gate would prevent asyncDispatcher.close from
// ever returning.
type invokeGate struct{ *gateState }

type gateState struct {
	mu sync.Mutex
	// slot has room for the holder of the gate. It is made for the first that
	// holds or awaits the gate and dropped with the last of users: a channel
	// made inside a testing/synctest bubble cannot be used outside of it.
	slot  chan struct{}
	users int
}

func newInvokeGate() invokeGate {
	return invokeGate{&gateState{}}
}

// acquire blocks until the gate is free or ctx is done, reporting which.
func (g *gateState) acquire(ctx context.Context) bool {
	select {
	case g.join() <- struct{}{}:
		return true
	case <-ctx.Done():
		g.leave()

		return false
	}
}

// release frees the gate for the next acquirer.
func (g *gateState) release() {
	g.mu.Lock()
	slot := g.slot
	g.mu.Unlock()

	<-slot
	g.leave()
}

// held reports whether the gate is held.
func (g *gateState) held() bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	return len(g.slot) > 0
}

// join returns the slot, which the caller uses until it calls leave.
func (g *gateState) join() chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.users == 0 {
		g.slot = make(chan struct{}, 1)
	}

	g.users++

	return g.slot
}

func (g *gateState) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.users--
	if g.users == 0 {
		g.slot = nil
	}
}

// errDispatcherClosed reports an event that came after the dispatcher closed,
// and so is lost.
var errDispatcherClosed = errors.New("lambda: async dispatcher closed")

// ErrAsyncQueueFull reports an asynchronous invocation that was refused because
// too many are waiting for the function. The event is the caller's to send
// again or to give up.
var ErrAsyncQueueFull = errors.New("lambda: async invoke queue full")

// enqueueResult says whether the dispatcher took an event.
type enqueueResult int

const (
	// enqueueTaken: the event is queued, or there is nothing to run for it.
	enqueueTaken enqueueResult = iota
	// enqueueFull: the queue of the function has no room.
	enqueueFull
	// enqueueClosed: the dispatcher has closed, so the event is lost.
	enqueueClosed
)

// err returns the error that reports r, or nil.
func (r enqueueResult) err() error {
	switch r {
	case enqueueFull:
		return ErrAsyncQueueFull
	case enqueueClosed:
		return errDispatcherClosed
	case enqueueTaken:
	}

	return nil
}

// enqueue places an event on the function's FIFO queue without blocking the
// caller. The drain goroutine for the function is started on first use.
func (d *asyncDispatcher) enqueue(
	functionName string, deliverer asyncDeliverer, payload []byte, options ...eventOption,
) enqueueResult {
	payloadCopy := make([]byte, len(payload))
	copy(payloadCopy, payload)

	ev := &asyncEvent{
		deliverer: deliverer,
		payload:   payloadCopy,
		deadline:  time.Now().Add(d.maxEventAge),
	}

	for _, option := range options {
		option(ev)
	}

	// Held until the event is sent, so that the queue is not retired meanwhile.
	d.mu.Lock()
	defer d.mu.Unlock()

	// close counts what is queued once it holds mu, so an event that comes after
	// it ended d.ctx is logged here.
	if d.ctx.Err() != nil {
		slog.Error("async invoke events lost at shutdown", "function", functionName, "events", 1)

		return enqueueClosed
	}

	q, ok := d.queues[functionName]
	if !ok {
		q = &asyncQueue{
			events:  make(chan *asyncEvent, asyncQueueCapacity),
			removed: make(chan struct{}),
		}
		d.queues[functionName] = q
		d.drains.Go(func() {
			d.drain(functionName, q)
		})
	}

	ev.dropped = q.removed

	// A copy: the caller may queue one deliverer for several events.
	if e, ok := deliverer.(*endpointDeliverer); ok {
		gated := *e
		gated.dropped = ev.dropped
		ev.deliverer = &gated
	}

	// Counted under the lock the drain goroutine settles under, so that the
	// event cannot settle first.
	select {
	case q.events <- ev:
		q.unsettled++

		if !needsListener(deliverer) {
			q.awaited++
		}
	default:
		// The caller is told, and reports what becomes of the event.
		return enqueueFull
	}

	return enqueueTaken
}

// forget drops the events queued for a deleted function. An attempt that is
// under way runs to its end but is not retried.
func (d *asyncDispatcher) forget(functionName string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if q, ok := d.queues[functionName]; ok {
		close(q.removed)
		delete(d.queues, functionName)
		d.wakeLocked()
	}
}

// needsListener reports whether deliverer reaches its target through kumo's own
// listener, as a Runtime API handler does.
func needsListener(deliverer asyncDeliverer) bool {
	_, ok := deliverer.(*runtimeDeliverer)

	return ok
}

// settle records that an event of q was delivered or dropped.
func (d *asyncDispatcher) settle(q *asyncQueue, ev *asyncEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()

	q.unsettled--

	if !needsListener(ev.deliverer) {
		q.awaited--
	}

	d.wakeLocked()
}

// wakeLocked makes await count again. d.mu must be held.
func (d *asyncDispatcher) wakeLocked() {
	if d.settled != nil {
		close(d.settled)
		d.settled = nil
	}
}

// pending returns the number of events await waits for and, if there are any,
// the channel that is closed when that number may have changed.
func (d *asyncDispatcher) pending() (int, <-chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()

	awaited := 0
	for _, q := range d.queues {
		awaited += q.awaited
	}

	if awaited > 0 && d.settled == nil {
		d.settled = make(chan struct{})
	}

	return awaited, d.settled
}

// await waits until no queued event is left that can be delivered without
// kumo's listener. It returns an error if some are when ctx ends.
func (d *asyncDispatcher) await(ctx context.Context) error {
	for {
		awaited, settled := d.pending()
		if awaited == 0 {
			return nil
		}

		select {
		case <-settled:
		case <-ctx.Done():
			return fmt.Errorf("%d asynchronous invocations were not delivered: %w", awaited, ctx.Err())
		}
	}
}

// close stops all drain goroutines and waits for them to exit, for no longer
// than service.CloseTimeout. In-flight requests are aborted through each drain
// goroutine's context. The events still queued are lost, which it logs.
func (d *asyncDispatcher) close() {
	d.cancel()

	ctx, cancel := context.WithTimeout(context.Background(), service.CloseTimeout)
	defer cancel()

	if err := service.WaitContext(ctx, d.drains.Running()); err != nil {
		slog.Warn("lambda: async deliveries did not stop in time", "error", err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	for functionName, q := range d.queues {
		if q.unsettled > 0 {
			slog.Error("async invoke events lost at shutdown", "function", functionName, "events", q.unsettled)
		}
	}
}

// drain delivers queued events one at a time until none is left. Head-of-line
// blocking is deliberate: it preserves per-function delivery order.
func (d *asyncDispatcher) drain(functionName string, q *asyncQueue) {
	// Lifecycle context for this goroutine's deliveries, canceled when the
	// dispatcher closes so in-flight requests are aborted. Created here and
	// passed down instead of being stored on the dispatcher.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Not a goroutine that waits for d.ctx: the clock of a bubble does not move
	// while one of it waits for a channel made outside.
	stop := context.AfterFunc(d.ctx, cancel)
	defer stop()

	for d.ctx.Err() == nil {
		select {
		case <-q.removed:
			return
		case ev := <-q.events:
			if !d.deliver(ctx, functionName, ev) {
				d.settle(q, ev)
			}
		default:
			if d.retire(functionName, q) {
				return
			}
		}
	}
}

// retire removes q if it is empty, so that no drain goroutine waits for a next
// event: it would keep a bubble from ending.
func (d *asyncDispatcher) retire(functionName string, q *asyncQueue) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(q.events) > 0 {
		return false
	}

	// forget may have removed it, and a new one may be there by now.
	if d.queues[functionName] == q {
		delete(d.queues, functionName)
	}

	return true
}

// deliveryResult classifies one delivery attempt.
type deliveryResult int

const (
	// asyncDelivered: the deliverer accepted the event.
	asyncDelivered deliveryResult = iota
	// asyncFunctionError: the target responded with an error.
	asyncFunctionError
	// asyncSystemError: the target could not be reached.
	asyncSystemError
	// asyncPermanentFailure: the event can never be delivered (e.g. bad endpoint URL).
	asyncPermanentFailure
)

// deliver hands the event to its deliverer, retrying failures until the event
// is delivered, exhausts its function-error retries, expires, or its function
// is deleted. It reports whether it gave the event up because ctx ended. A panic
// drops the event only, so that the ones queued behind it are still delivered.
func (d *asyncDispatcher) deliver(ctx context.Context, functionName string, ev *asyncEvent) (abandoned bool) {
	defer panics.Recover("lambda: async invoke panicked, event dropped", "function", functionName)

	backoff := d.initialBackoff
	functionErrorRetries := 0

	maxRetries := asyncMaxFunctionErrorRetries
	if ev.maxRetries != nil {
		maxRetries = *ev.maxRetries
	}

	for {
		select {
		case <-ev.dropped:
			return false
		default:
		}

		// Also before the first attempt: an event may age while it waits for
		// the ones ahead of it.
		if time.Now().After(ev.deadline) {
			slog.Error("async invoke dropped, event expired", "function", functionName)

			return false
		}

		switch ev.deliverer.deliver(ctx, functionName, ev.payload) {
		case asyncDelivered, asyncPermanentFailure:
			return false
		case asyncFunctionError:
			if functionErrorRetries >= maxRetries {
				slog.Error("async invoke dropped after function error retries",
					"function", functionName, "retries", functionErrorRetries)

				return false
			}

			functionErrorRetries++
		case asyncSystemError:
		}

		select {
		case <-ctx.Done():
			return true
		case <-ev.dropped:
			return false
		case <-time.After(backoff):
		}

		backoff = min(backoff*2, d.maxBackoff)
	}
}

// endpointDeliverer delivers an event by POSTing it to a function's
// InvokeEndpoint. Counterpart of runtimeDeliverer (runtime.go) for functions
// backed by a Runtime API handler.
type endpointDeliverer struct {
	client   *http.Client
	endpoint string
	// traceHeader is the X-Amzn-Trace-Id of the event's caller, or empty.
	traceHeader string

	// gate serializes this attempt's HTTP call against every other
	// InvokeEndpoint call (sync or async) for the same function; see
	// asyncDispatcher.gate.
	gate invokeGate
	// dropped is closed when the function is deleted; nil never is.
	dropped <-chan struct{}
}

// setEndpointHeaders sets the headers of a call to an InvokeEndpoint, which
// takes the trace header where the Lambda RIE reads it.
func setEndpointHeaders(req *http.Request, traceHeader string) {
	req.Header.Set("Content-Type", "application/json")

	if traceHeader != "" {
		req.Header.Set(headerTraceID, traceHeader)
	}
}

// deliver performs a single delivery attempt.
func (e *endpointDeliverer) deliver(ctx context.Context, functionName string, payload []byte) deliveryResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(payload))
	if err != nil {
		slog.Error("async invoke failed to create request", "function", functionName, "error", err)

		return asyncPermanentFailure
	}

	setEndpointHeaders(req, e.traceHeader)

	if !e.gate.acquire(ctx) {
		// The dispatcher is shutting down (or the event's own context was
		// canceled): give up waiting on a peer holding the gate rather than
		// blocking asyncDispatcher.close forever.
		return asyncSystemError
	}

	// The function may have been deleted while this attempt waited its turn.
	select {
	case <-e.dropped:
		e.gate.release()

		return asyncPermanentFailure
	default:
	}

	status, functionError, err := e.post(req)
	if err != nil {
		slog.Warn("async invoke attempt failed, will retry", "function", functionName, "error", err)

		return asyncSystemError
	}

	// As with Invoke, an endpoint may report a failed function with 200 and the
	// header alone.
	if status >= http.StatusBadRequest || functionError != "" {
		slog.Warn("async invoke returned an error",
			"function", functionName, "status", status, "functionError", functionError)

		return asyncFunctionError
	}

	return asyncDelivered
}

// post sends req and returns the status of the reply and its function error
// header. It releases the gate the caller acquired, also when the call panics:
// a gate that stays held stalls every later invocation of the function.
func (e *endpointDeliverer) post(req *http.Request) (status int, functionError string, err error) {
	defer e.gate.release()

	resp, err := e.client.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("failed to call the invoke endpoint: %w", err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode, resp.Header.Get(headerFunctionError), nil
}
