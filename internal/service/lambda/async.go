package lambda

import (
	"bytes"
	"context"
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
	// blocks the Invoke handler; events beyond this are dropped and logged.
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
	// dropped is closed when the function is deleted; nil never is.
	dropped <-chan struct{}
}

// asyncQueue holds the events of one function.
type asyncQueue struct {
	events chan *asyncEvent
	// removed is closed when the function is deleted.
	removed chan struct{}
}

// asyncDispatcher queues Event invocations per function and delivers them in
// FIFO order via each event's asyncDeliverer (InvokeEndpoint or Runtime API).
// Delivery is retried with exponential backoff, so a 202 from Invoke means
// "accepted for delivery" rather than "attempted once" (issue #803).
type asyncDispatcher struct {
	// client calls InvokeEndpoints, for synchronous invocations too.
	client *http.Client
	done   chan struct{}
	wg     sync.WaitGroup

	initialBackoff time.Duration
	maxBackoff     time.Duration
	maxEventAge    time.Duration

	mu     sync.Mutex
	queues map[string]*asyncQueue
	gates  map[string]invokeGate
}

func newAsyncDispatcher() *asyncDispatcher {
	return &asyncDispatcher{
		client:         &http.Client{Transport: httpclient.NewTransport()},
		done:           make(chan struct{}),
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

// invokeGate is a binary semaphore (a capacity-1 channel) that serializes
// InvokeEndpoint HTTP calls for one function across the synchronous and
// asynchronous invoke paths. Acquisition is context-aware: a caller gives up
// waiting when its context is done instead of blocking forever on a peer
// that never releases the gate. This matters most for the async drain
// goroutine, whose delivery context is canceled when the dispatcher closes —
// without that, a stuck synchronous invoke holding the gate would prevent
// asyncDispatcher.close from ever returning.
type invokeGate chan struct{}

func newInvokeGate() invokeGate {
	return make(invokeGate, 1)
}

// acquire blocks until the gate is free or ctx is done, reporting which.
func (g invokeGate) acquire(ctx context.Context) bool {
	select {
	case g <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// release frees the gate for the next acquirer.
func (g invokeGate) release() {
	<-g
}

// enqueue places an event on the function's FIFO queue without blocking the
// caller. The drain goroutine for the function is started on first use.
func (d *asyncDispatcher) enqueue(functionName string, deliverer asyncDeliverer, payload []byte) {
	payloadCopy := make([]byte, len(payload))
	copy(payloadCopy, payload)

	ev := &asyncEvent{
		deliverer: deliverer,
		payload:   payloadCopy,
		deadline:  time.Now().Add(d.maxEventAge),
	}

	d.mu.Lock()

	q, ok := d.queues[functionName]
	if !ok {
		q = &asyncQueue{
			events:  make(chan *asyncEvent, asyncQueueCapacity),
			removed: make(chan struct{}),
		}
		d.queues[functionName] = q

		d.wg.Go(func() {
			d.drain(functionName, q)
		})
	}

	ev.dropped = q.removed
	d.mu.Unlock()

	// A copy: the caller may queue one deliverer for several events.
	if e, ok := deliverer.(*endpointDeliverer); ok {
		gated := *e
		gated.dropped = ev.dropped
		ev.deliverer = &gated
	}

	select {
	case q.events <- ev:
	default:
		slog.Error("async invoke queue full, event dropped", "function", functionName)
	}
}

// forget drops the events queued for a deleted function. An attempt that is
// under way runs to its end but is not retried.
func (d *asyncDispatcher) forget(functionName string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if q, ok := d.queues[functionName]; ok {
		close(q.removed)
		delete(d.queues, functionName)
	}
}

// close stops all drain goroutines and waits for them to exit, for no longer
// than service.CloseTimeout. In-flight requests are aborted through each drain
// goroutine's context.
func (d *asyncDispatcher) close() {
	close(d.done)

	ctx, cancel := context.WithTimeout(context.Background(), service.CloseTimeout)
	defer cancel()

	if err := service.WaitContext(ctx, &d.wg); err != nil {
		slog.Warn("lambda: async deliveries did not stop in time", "error", err)
	}
}

// drain delivers queued events one at a time. Head-of-line blocking is
// deliberate: it preserves per-function delivery order.
func (d *asyncDispatcher) drain(functionName string, q *asyncQueue) {
	// Lifecycle context for this goroutine's deliveries, canceled when the
	// dispatcher closes so in-flight requests are aborted. Created here and
	// passed down instead of being stored on the dispatcher.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		select {
		case <-d.done:
			cancel()
		case <-ctx.Done():
		}
	}()

	for {
		select {
		case <-d.done:
			return
		case <-q.removed:
			return
		case ev := <-q.events:
			d.deliver(ctx, functionName, ev)
		}
	}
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
// is deleted. A panic drops the event only, so that the ones queued behind it
// are still delivered.
func (d *asyncDispatcher) deliver(ctx context.Context, functionName string, ev *asyncEvent) {
	defer panics.Recover("lambda: async invoke panicked, event dropped", "function", functionName)

	backoff := d.initialBackoff
	functionErrorRetries := 0

	for {
		select {
		case <-ev.dropped:
			return
		default:
		}

		switch ev.deliverer.deliver(ctx, functionName, ev.payload) {
		case asyncDelivered, asyncPermanentFailure:
			return
		case asyncFunctionError:
			if functionErrorRetries >= asyncMaxFunctionErrorRetries {
				slog.Error("async invoke dropped after function error retries",
					"function", functionName, "retries", functionErrorRetries)

				return
			}

			functionErrorRetries++
		case asyncSystemError:
			if time.Now().After(ev.deadline) {
				slog.Error("async invoke dropped, event expired", "function", functionName)

				return
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ev.dropped:
			return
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

	// gate serializes this attempt's HTTP call against every other
	// InvokeEndpoint call (sync or async) for the same function; see
	// asyncDispatcher.gate.
	gate invokeGate
	// dropped is closed when the function is deleted; nil never is.
	dropped <-chan struct{}
}

// deliver performs a single delivery attempt.
func (e *endpointDeliverer) deliver(ctx context.Context, functionName string, payload []byte) deliveryResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(payload))
	if err != nil {
		slog.Error("async invoke failed to create request", "function", functionName, "error", err)

		return asyncPermanentFailure
	}

	req.Header.Set("Content-Type", "application/json")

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

	status, err := e.post(req)
	if err != nil {
		slog.Warn("async invoke attempt failed, will retry", "function", functionName, "error", err)

		return asyncSystemError
	}

	if status >= http.StatusBadRequest {
		slog.Warn("async invoke returned error status", "function", functionName, "status", status)

		return asyncFunctionError
	}

	return asyncDelivered
}

// post sends req and returns the status of the reply. It releases the gate the
// caller acquired, also when the call panics: a gate that stays held stalls
// every later invocation of the function.
func (e *endpointDeliverer) post(req *http.Request) (int, error) {
	defer e.gate.release()

	resp, err := e.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to call the invoke endpoint: %w", err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode, nil
}
