package lambda

import (
	"context"
	"io"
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

// The server waits for a response request it has already accepted, so the
// invocation has to wait for it too.
func TestServiceStop_DeliversAResponseInFlight(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "waiting", "")
		svc.broker.get("waiting")

		body, upload := io.Pipe()

		go func() {
			inv, err := svc.broker.next(t.Context(), "waiting")
			if err != nil {
				t.Errorf("next: %v", err)

				return
			}

			svc.RuntimeResponse(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost,
				"/_runtime/waiting/2018-06-01/runtime/invocation/"+inv.id+"/response", body))
		}()

		rec := httptest.NewRecorder()
		done := make(chan struct{})

		go func() {
			defer close(done)

			svc.Invoke(rec, invokeRequest(t, "waiting", ""))
		}()

		// The handler has the invocation and is still sending its response.
		synctest.Wait()
		stopBackgroundWork(svc)
		synctest.Wait()

		if _, err := io.WriteString(upload, `{"handled":true}`); err != nil {
			t.Fatalf("send response: %v", err)
		}

		if err := upload.Close(); err != nil {
			t.Fatalf("end response: %v", err)
		}

		<-done

		if got := rec.Body.String(); rec.Code != http.StatusOK || got != `{"handled":true}` {
			t.Errorf("invoke = %d %s, want 200 with the handler's response", rec.Code, got)
		}
	})
}

func TestServiceStop_EndsWaitingInvocations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		pickedUp bool
		want     time.Duration
	}{
		{name: "no handler has picked it up", pickedUp: false, want: 0},
		{name: "the handler has not responded", pickedUp: true, want: runtimeStopGrace},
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

				if elapsed := time.Since(start); elapsed != tt.want {
					t.Errorf("invocation ended %v after Stop, want %v", elapsed, tt.want)
				}

				if rec.Code != http.StatusBadGateway {
					t.Errorf("status = %d, want %d; body = %s", rec.Code, http.StatusBadGateway, rec.Body)
				}
			})
		})
	}
}
