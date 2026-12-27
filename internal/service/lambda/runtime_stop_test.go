package lambda

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// A server that stops ends the polls, so an invocation that waits to be picked
// up never will be.
func TestRuntimeBroker_StopEndsTheWaitForAPoller(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		stop, cancel := context.WithCancel(t.Context())
		defer cancel()

		time.AfterFunc(time.Second, cancel)

		start := time.Now()

		_, err := newRuntimeBroker().invoke(service.WithStop(t.Context(), stop), "stopping", nil,
			runtimePickupTimeout, defaultFunctionTimeout)
		if !errors.Is(err, errRuntimeNoPoller) {
			t.Errorf("invoke() error = %v, want %v", err, errRuntimeNoPoller)
		}

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("returned after %s, want 1s", elapsed)
		}
	})
}

// A handler waiting for an invocation is told that kumo stops: it would take a
// 200 for an invocation.
func TestRuntimeNext_StopAnswersUnavailable(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := New(NewMemoryStorage(""), "")

		stop, cancel := context.WithCancel(t.Context())
		defer cancel()

		time.AfterFunc(time.Second, cancel)

		req := httptest.NewRequestWithContext(service.WithStop(t.Context(), stop), http.MethodGet,
			"/_runtime/stopping/2018-06-01/runtime/invocation/next", http.NoBody)
		rec := httptest.NewRecorder()
		start := time.Now()

		s.RuntimeNext(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("returned after %s, want 1s", elapsed)
		}
	})
}
