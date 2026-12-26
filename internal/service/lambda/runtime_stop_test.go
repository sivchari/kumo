package lambda

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// stopBackgroundWork does to svc what the server does before it stops
// accepting requests.
func stopBackgroundWork(svc any) {
	if starter, ok := svc.(service.Starter); ok {
		starter.Stop()
	}
}

// An idle handler keeps a long poll open for as long as it runs, so a server
// that waits for it never gets to close its services.
func TestServiceStop_LetsTheServerShutDownDuringAPoll(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage(defaultBaseURL), defaultBaseURL)

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})

	polling := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(polling)
		svc.RuntimeNext(w, r)
	}))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		srv.URL+"/_runtime/fn/2018-06-01/runtime/invocation/next", http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	status := make(chan int, 1)

	go func() {
		resp, err := srv.Client().Do(req)
		if err != nil {
			status <- 0

			return
		}

		_ = resp.Body.Close()
		status <- resp.StatusCode
	}()

	<-polling

	stopBackgroundWork(svc)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if err := srv.Config.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	// A 200 would be an invocation to the handler.
	if got := <-status; got != http.StatusServiceUnavailable {
		t.Errorf("poll status = %d, want %d", got, http.StatusServiceUnavailable)
	}
}

func TestServiceStop_EndsWaitingInvocations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		pickedUp bool
	}{
		{name: "no handler has picked it up", pickedUp: false},
		{name: "the handler has not responded", pickedUp: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				svc := newInvokeTestService(t, "waiting", "")
				// A function that has been polled is backed by the Runtime API.
				svc.broker.get("waiting")

				if tt.pickedUp {
					startPoller(t, svc.broker, "waiting", 0, -1)
				}

				rec := httptest.NewRecorder()
				done := make(chan struct{})
				start := time.Now()

				go func() {
					defer close(done)

					svc.Invoke(rec, invokeRequest(t, "waiting", ""))
				}()

				synctest.Wait()
				stopBackgroundWork(svc)
				<-done

				if elapsed := time.Since(start); elapsed != 0 {
					t.Errorf("invocation ended %v after Stop", elapsed)
				}

				if rec.Code != http.StatusBadGateway {
					t.Errorf("status = %d, want %d; body = %s", rec.Code, http.StatusBadGateway, rec.Body)
				}
			})
		})
	}
}
