package lambda

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// slowDeliverer delivers an event after a delay, unless ctx ends first.
type slowDeliverer struct{ delay time.Duration }

func (d slowDeliverer) deliver(ctx context.Context, _ string, _ []byte) deliveryResult {
	select {
	case <-ctx.Done():
		return asyncSystemError
	case <-time.After(d.delay):
		return asyncDelivered
	}
}

// The dispatcher of kumo lives as long as the process, so what a drain inside a
// synctest bubble leaves in it has to work outside of that bubble too.
func TestAwait_OutlivesABubble(t *testing.T) {
	t.Parallel()

	d := newAsyncDispatcher()
	q := &asyncQueue{unsettled: 1, awaited: 1}
	d.queues["fn"] = q

	synctest.Test(t, func(t *testing.T) {
		go func() {
			time.Sleep(time.Second)
			d.settle(q, &asyncEvent{})
		}()

		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()

		start := time.Now()

		if err := d.await(ctx); err != nil || time.Since(start) != time.Second {
			t.Errorf("await() = %v after %s, want none after 1s", err, time.Since(start))
		}
	})

	d.mu.Lock()
	defer d.mu.Unlock()

	d.wakeLocked()
}

// An event that comes once the dispatcher has closed is never delivered, so the
// caller is told rather than left to report it as accepted.
func TestInvokeAsync_AfterClose(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage(defaultBaseURL)
	svc := New(storage, defaultBaseURL)

	if _, err := storage.CreateFunction(t.Context(), &CreateFunctionRequest{
		FunctionName: testFunctionName, Role: testRoleARN, InvokeEndpoint: "http://never-called.test/invoke",
	}); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if err := svc.InvokeAsync(t.Context(), testFunctionName, []byte(`{}`)); !errors.Is(err, errDispatcherClosed) {
		t.Errorf("InvokeAsync() = %v, want %v", err, errDispatcherClosed)
	}

	svc.async.mu.Lock()
	defer svc.async.mu.Unlock()

	if got := len(svc.async.queues); got != 0 {
		t.Errorf("queues = %d, want none", got)
	}
}

func TestDrain_AsyncQueue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		deliverer asyncDeliverer
		took      time.Duration
		wantErr   bool
		lost      int
	}{
		{name: "waits for the queued events", deliverer: slowDeliverer{delay: time.Second}, took: 2 * time.Second},
		{name: "gives up when its time ends", deliverer: slowDeliverer{delay: time.Hour}, took: 3 * time.Second, wantErr: true, lost: 2},
		{
			name:      "does not wait for a Runtime API handler",
			deliverer: &runtimeDeliverer{broker: newRuntimeBroker(), fn: "fn", timeout: time.Second},
			lost:      2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				svc := New(NewMemoryStorage("http://lambda.test"), "http://lambda.test")
				svc.async.enqueue("fn", tt.deliverer, []byte(`{}`))
				svc.async.enqueue("fn", tt.deliverer, []byte(`{}`))

				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()

				start := time.Now()
				err := svc.Drain(ctx)

				if took := time.Since(start); took != tt.took || (err != nil) != tt.wantErr {
					t.Errorf("Drain() = %v after %s, want error %t after %s", err, took, tt.wantErr, tt.took)
				}

				svc.async.close()

				// An emptied queue is retired.
				got := 0
				if q := svc.async.queues["fn"]; q != nil {
					got = q.unsettled
				}

				if got != tt.lost {
					t.Errorf("events left = %d, want %d", got, tt.lost)
				}
			})
		})
	}
}
