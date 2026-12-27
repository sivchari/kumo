package lambda

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// deleteFunction deletes fn through the handler.
func deleteFunction(t *testing.T, svc *Service, fn string) {
	t.Helper()

	rec := httptest.NewRecorder()
	svc.DeleteFunction(rec, httptest.NewRequestWithContext(t.Context(), http.MethodDelete,
		"/2015-03-31/functions/"+fn, http.NoBody))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("DeleteFunction(%q) = %d: %s", fn, rec.Code, rec.Body)
	}
}

// pollOnce polls next and disconnects without taking an invocation.
func pollOnce(t *testing.T, b *runtimeBroker, fn string) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := b.next(ctx, fn); err == nil {
		t.Fatal("next returned an invocation")
	}
}

// A function created again under the name of a deleted one is another
// function: a handler that polled for the old one does not back it.
func TestDeleteFunction_ForgetsTheRuntimeHandler(t *testing.T) {
	t.Parallel()

	svc := newInvokeTestService(t, "recreated", "")

	pollOnce(t, svc.broker, "recreated")

	if !svc.broker.registered("recreated") {
		t.Fatal("polling did not register the handler")
	}

	deleteFunction(t, svc, "recreated")

	if svc.broker.registered("recreated") {
		t.Error("handler is still registered after the delete")
	}

	pollOnce(t, svc.broker, "recreated")

	if !svc.broker.registered("recreated") {
		t.Error("a handler polling again did not register")
	}
}

// A handler that stays connected across a delete and create keeps serving.
func TestDeleteFunction_KeepsAWaitingHandler(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "waiting", "")
		ctx, cancel := context.WithCancel(t.Context())

		defer cancel()

		go func() {
			_, _ = svc.broker.next(ctx, "waiting")
		}()

		synctest.Wait()
		deleteFunction(t, svc, "waiting")

		if !svc.broker.registered("waiting") {
			t.Error("a handler that is polling is not registered")
		}

		cancel()
		synctest.Wait()

		if svc.broker.registered("waiting") {
			t.Error("handler is still registered after it disconnected")
		}
	})
}

// Events queued for a deleted function are not delivered, whether they wait
// behind a retry or for a handler to pick them up.
func TestDeleteFunction_DropsQueuedEvents(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "queued", "")

		var attempts atomic.Int32

		failing := delivererFunc(func([]byte) deliveryResult {
			attempts.Add(1)

			return asyncSystemError
		})

		svc.async.enqueue("queued", failing, []byte("first"))
		svc.async.enqueue("queued", failing, []byte("second"))
		synctest.Wait()

		deleteFunction(t, svc, "queued")
		time.Sleep(time.Hour)

		if got := attempts.Load(); got != 1 {
			t.Errorf("%d attempts, want only the one before the delete", got)
		}

		// A function of the same name starts with an empty queue of its own.
		delivered := make(chan string, 1)

		svc.async.enqueue("queued", delivererFunc(func(payload []byte) deliveryResult {
			delivered <- string(payload)

			return asyncDelivered
		}), []byte("third"))
		synctest.Wait()

		if len(delivered) != 1 {
			t.Error("an event queued after the delete was not delivered")
		}
	})
}

func TestDeleteFunction_EndsWaitsForAHandler(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "busy", "")
		pollOnce(t, svc.broker, "busy")

		rec := httptest.NewRecorder()
		done := make(chan struct{})
		start := time.Now()

		go func() {
			defer close(done)

			svc.Invoke(rec, invokeRequest(t, "busy", ""))
		}()

		synctest.Wait()
		deleteFunction(t, svc, "busy")
		<-done

		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("invocation ended %v after the delete", elapsed)
		}

		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want %d; body = %s", rec.Code, http.StatusBadGateway, rec.Body)
		}
	})
}
