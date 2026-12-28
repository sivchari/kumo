package lambda

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// newTestDispatcher returns a dispatcher with short backoffs for tests.
func newTestDispatcher(t *testing.T) *asyncDispatcher {
	t.Helper()

	d := newAsyncDispatcher()
	d.initialBackoff = 5 * time.Millisecond
	d.maxBackoff = 20 * time.Millisecond

	t.Cleanup(d.close)

	return d
}

// waitFor polls cond until it returns true or five seconds pass.
func waitFor(t *testing.T, cond func() bool) bool {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}

		time.Sleep(10 * time.Millisecond)
	}

	return cond()
}

// An endpoint that answers with an error status is retried twice, then the
// event is dropped.
func TestAsyncDispatcher_FunctionErrorRetries(t *testing.T) {
	d := newTestDispatcher(t)

	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	d.enqueue("fn", &endpointDeliverer{client: d.client, endpoint: srv.URL, gate: d.gate("fn")}, []byte(`{}`))

	if !waitFor(t, func() bool { return attempts.Load() == 3 }) {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}

	// The event must be dropped after the final retry, not retried forever.
	time.Sleep(100 * time.Millisecond)

	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected exactly 3 attempts, got %d", got)
	}
}

// A synchronous invocation in flight against a wedged endpoint holds the gate
// of its function for good, which must not keep the server from stopping.
func TestAsyncDispatcher_CloseDoesNotWaitOnStuckGate(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		d := newAsyncDispatcher()

		gate := d.gate("fn")
		if !gate.acquire(t.Context()) {
			t.Fatal("failed to acquire gate")
		}

		d.enqueue("fn", &endpointDeliverer{client: d.client, endpoint: "http://never-called.invalid", gate: gate}, []byte(`{}`))
		synctest.Wait()

		start := time.Now()

		d.close()

		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("close waited %v for the gate", elapsed)
		}
	})
}

// An event there is no room for is refused, so that the caller sends it again.
func TestInvoke_EventRefusedWhenQueueIsFull(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "full", "http://never-called.invalid")

		// As a synchronous invocation in flight does.
		gate := svc.async.gate("full")
		if !gate.acquire(t.Context()) {
			t.Fatal("failed to acquire gate")
		}

		// The first event leaves the queue and waits for the gate; the others
		// fill the queue behind it.
		blocked := &endpointDeliverer{client: svc.async.client, endpoint: "http://never-called.invalid", gate: gate}
		svc.async.enqueue("full", blocked, []byte(`{}`))
		synctest.Wait()

		for range asyncQueueCapacity {
			svc.async.enqueue("full", blocked, []byte(`{}`))
		}

		rec := httptest.NewRecorder()
		svc.Invoke(rec, invokeRequest(t, "full", invocationEvent))
		expect(t, "invoke", rec, http.StatusTooManyRequests)

		svc.async.close()
	})
}

// TestAsyncDispatcher_RuntimeDeliveredAfterHandlerPollsLate reproduces the
// case the unbuffered channel dropped silently: the function is registered
// (so Invoke routes to the runtime path) but no handler is blocked in next
// when the event is queued. The event must survive the deliverer's timed-out
// first attempt (a system error) and be delivered once the handler resumes
// polling, instead of vanishing.
func TestAsyncDispatcher_RuntimeDeliveredAfterHandlerPollsLate(t *testing.T) {
	d := newTestDispatcher(t)
	broker := newRuntimeBroker()

	// Register the function (as broker.registered would report it) without
	// any goroutine blocked in next — mirrors a handler that polled once
	// before and is briefly not polling now.
	broker.get("fn")

	if !broker.registered("fn") {
		t.Fatal("expected function to be registered")
	}

	received := make(chan []byte, 1)

	deliverer := &runtimeDeliverer{broker: broker, fn: "fn", pickupTimeout: 20 * time.Millisecond}
	d.enqueue("fn", deliverer, []byte(`{"late":true}`))

	// Let the deliverer's first wait (and at least one retry) time out
	// before the handler starts polling.
	time.Sleep(80 * time.Millisecond)

	go func() {
		inv, err := broker.next(t.Context(), "fn")
		if err != nil {
			return
		}

		received <- inv.payload
		broker.respond("fn", inv.id, inv.payload, false)
	}()

	select {
	case got := <-received:
		if string(got) != `{"late":true}` {
			t.Fatalf("got payload %s, want %s", got, `{"late":true}`)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("event was never delivered after handler resumed polling")
	}
}

// TestAsyncDispatcher_RuntimeFunctionErrorOnResponseTimeout verifies that a
// handler that polls and takes an invocation but never responds (its
// function timed out) is treated as a function error with limited retries —
// not a system error retried for up to asyncMaxEventAge — matching AWS
// async invocation semantics for a function timeout.
func TestAsyncDispatcher_RuntimeFunctionErrorOnResponseTimeout(t *testing.T) {
	d := newTestDispatcher(t)
	broker := newRuntimeBroker()

	var attempts atomic.Int32

	ctx := t.Context()

	go func() {
		for {
			// Poll and take the invocation, then never respond — simulates a
			// handler whose function timed out after picking up the work.
			if _, err := broker.next(ctx, "fn"); err != nil {
				return
			}

			attempts.Add(1)
		}
	}()

	deliverer := &runtimeDeliverer{broker: broker, fn: "fn", timeout: 20 * time.Millisecond}
	d.enqueue("fn", deliverer, []byte(`{}`))

	if !waitFor(t, func() bool { return attempts.Load() == 3 }) {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}

	// The event must be dropped after the final retry (function-error
	// semantics), not retried for up to asyncMaxEventAge as a system error.
	time.Sleep(200 * time.Millisecond)

	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected exactly 3 attempts, got %d", got)
	}
}

// singleFlightServer is an InvokeEndpoint stand-in that fails the test the
// moment it observes two overlapping requests, mimicking a single-concurrency
// runtime such as the Lambda RIE.
type singleFlightServer struct {
	t        *testing.T
	inFlight atomic.Int32
	handled  atomic.Int32
	sleep    time.Duration
}

func (sfs *singleFlightServer) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	n := sfs.inFlight.Add(1)
	defer sfs.inFlight.Add(-1)

	if n > 1 {
		sfs.t.Errorf("endpoint saw %d overlapping requests, want at most 1", n)
	}

	time.Sleep(sfs.sleep)
	sfs.handled.Add(1)

	_, _ = w.Write([]byte(`{}`))
}

// newInvokeTestService returns a Service backed by an in-memory storage with
// fn already registered against endpoint as its InvokeEndpoint.
func newInvokeTestService(t *testing.T, fn, endpoint string) *Service {
	t.Helper()

	return newInvokeTestServiceMulti(t, map[string]string{fn: endpoint})
}

// newInvokeTestServiceMulti returns a Service backed by an in-memory storage
// with each function in endpoints already registered against its
// InvokeEndpoint.
func newInvokeTestServiceMulti(t *testing.T, endpoints map[string]string) *Service {
	t.Helper()

	storage := NewMemoryStorage(defaultBaseURL)
	svc := New(storage, defaultBaseURL)

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Fatalf("close service: %v", err)
		}
	})

	for fn, endpoint := range endpoints {
		if _, err := storage.CreateFunction(t.Context(), &CreateFunctionRequest{
			FunctionName:   fn,
			Role:           "arn:aws:iam::000000000000:role/test",
			InvokeEndpoint: endpoint,
		}); err != nil {
			t.Fatalf("create function %s: %v", fn, err)
		}
	}

	return svc
}

// invokeRequest builds an Invoke request for fn with the given invocation
// type ("" for RequestResponse).
func invokeRequest(t *testing.T, fn, invocationType string) *http.Request {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/2015-03-31/functions/"+fn+"/invocations", bytes.NewReader([]byte(`{}`)))
	if invocationType != "" {
		req.Header.Set("X-Amz-Invocation-Type", invocationType)
	}

	return req.WithContext(t.Context())
}

// TestInvoke_SyncAndAsyncSerializedPerFunction reproduces issue #859: a
// synchronous (RequestResponse) invoke and an asynchronous (Event) invoke
// against the same function's InvokeEndpoint must never be in flight at the
// same time, so a single-concurrency runtime (e.g. the Lambda RIE) never
// sees overlapping requests.
func TestInvoke_SyncAndAsyncSerializedPerFunction(t *testing.T) {
	t.Parallel()

	sfs := &singleFlightServer{t: t, sleep: 100 * time.Millisecond}
	srv := httptest.NewServer(sfs)
	t.Cleanup(srv.Close)

	svc := newInvokeTestService(t, "fn", srv.URL)

	var wg sync.WaitGroup

	syncRec := httptest.NewRecorder()

	wg.Go(func() {
		svc.Invoke(syncRec, invokeRequest(t, "fn", "RequestResponse"))
	})

	wg.Go(func() {
		asyncRec := httptest.NewRecorder()
		svc.Invoke(asyncRec, invokeRequest(t, "fn", "Event"))

		if asyncRec.Code != http.StatusAccepted {
			t.Errorf("async invoke status = %d, want %d", asyncRec.Code, http.StatusAccepted)
		}
	})

	wg.Wait()

	if syncRec.Code != http.StatusOK {
		t.Errorf("sync invoke status = %d, want %d, body %s", syncRec.Code, http.StatusOK, syncRec.Body.String())
	}

	// The sync invoke has already completed above; the async delivery may
	// still be draining, so wait for it to land too.
	if !waitFor(t, func() bool { return sfs.handled.Load() == 2 }) {
		t.Fatalf("expected 2 deliveries to the endpoint, got %d", sfs.handled.Load())
	}
}

// TestInvoke_DifferentFunctionsNotSerialized verifies that invocations
// targeting different functions are not gated against each other: two
// concurrent requests to two different functions' endpoints must be allowed
// to overlap.
func TestInvoke_DifferentFunctionsNotSerialized(t *testing.T) {
	t.Parallel()

	var (
		aStarted = make(chan struct{})
		bStarted = make(chan struct{})
		release  = make(chan struct{})
	)

	blocking := func(started chan struct{}) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release

			_, _ = w.Write([]byte(`{}`))
		}))
		t.Cleanup(srv.Close)

		return srv.URL
	}

	svc := newInvokeTestServiceMulti(t, map[string]string{"fn-a": blocking(aStarted), "fn-b": blocking(bStarted)})

	var wg sync.WaitGroup

	for _, fn := range []string{"fn-a", "fn-b"} {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			svc.Invoke(rec, invokeRequest(t, fn, "RequestResponse"))
			expect(t, fn, rec, http.StatusOK)
		})
	}

	// Both endpoints must be reached while the other request is in flight.
	for _, started := range []chan struct{}{aStarted, bStarted} {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Error("an endpoint never started, functions are wrongly serialized")
		}
	}

	close(release)
	wg.Wait()
}
