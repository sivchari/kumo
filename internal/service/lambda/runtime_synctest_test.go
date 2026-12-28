package lambda

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

// startPoller has a handler pick up the next invocation for fn and never
// respond.
func startPoller(t *testing.T, b *runtimeBroker, fn string) {
	t.Helper()

	go func() {
		_, _ = b.next(t.Context(), fn)
	}()
}

func TestRuntimeBrokerInvoke_NoPollerAfterPickupTimeout(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := newRuntimeBroker()
		start := time.Now()

		_, err := b.invoke(t.Context(), "fn", []byte(`{}`), runtimePickupTimeout, defaultFunctionTimeout)

		if !errors.Is(err, errRuntimeNoPoller) {
			t.Fatalf("err = %v, want %v", err, errRuntimeNoPoller)
		}

		if elapsed := time.Since(start); elapsed != runtimePickupTimeout {
			t.Errorf("returned after %v, want %v", elapsed, runtimePickupTimeout)
		}
	})
}

func TestRuntimeNext_DeadlineIsPickupTimePlusDefaultTimeout(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := New(NewMemoryStorage(defaultBaseURL), defaultBaseURL)

		t.Cleanup(func() {
			if err := svc.Close(); err != nil {
				t.Errorf("close service: %v", err)
			}
		})

		const pickupDelay = 10 * time.Second

		timeout := functionTimeout(&Function{})

		go func() {
			_, _ = svc.broker.invoke(t.Context(), "fn", []byte(`{}`), runtimePickupTimeout, timeout)
		}()

		time.Sleep(pickupDelay)

		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/_runtime/fn/2018-06-01/runtime/invocation/next", nil)

		svc.RuntimeNext(rec, req)

		deadlineMs, err := strconv.ParseInt(rec.Header().Get("Lambda-Runtime-Deadline-Ms"), 10, 64)
		if err != nil {
			t.Fatalf("parse deadline header: %v", err)
		}

		// The deadline counts from pickup (after the pickup delay), not from
		// when the invocation was queued.
		if want := time.Now().Add(timeout).UnixMilli(); deadlineMs != want {
			t.Errorf("deadline = %d, want %d (pickup time + %v)", deadlineMs, want, timeout)
		}

		svc.broker.respond("fn", rec.Header().Get("Lambda-Runtime-Aws-Request-Id"), []byte(`{}`), false)
	})
}
