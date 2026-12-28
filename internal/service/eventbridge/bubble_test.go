package eventbridge

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/httpclient"
	"github.com/sivchari/kumo/internal/service"
)

// The turns of a rate limit taken outside a testing/synctest bubble lie decades
// ahead of the clock of one.
func TestDelivery_TurnTakenOutsideABubble(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	s.logger = slog.New(slog.DiscardHandler)
	log := &sendLog{status: http.StatusOK}
	s.destinationClient = log.client()

	putDestinationRule(t, s, "turn", "http://endpoint.test/turn", 1, &RetryPolicy{MaximumRetryAttempts: int32Ptr(0)})
	putManyEvents(t, s, "turn", 1)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if err := service.WaitContext(ctx, s.deliveries.Running()); err != nil {
		t.Fatalf("delivery outside the bubble: %v", err)
	}

	synctest.Test(t, func(t *testing.T) {
		putManyEvents(t, s, "turn", 1)
		time.Sleep(time.Minute)
		synctest.Wait()

		if got := len(log.times("/turn")); got != 2 {
			t.Errorf("requests = %d, want 2", got)
		}

		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
}

// A connection kept to an API destination from a delivery inside a
// testing/synctest bubble would keep that bubble from ending.
//
// Not parallel: the switch of the connections is that of the whole process.
func TestDelivery_LeavesNoConnectionInABubble(t *testing.T) {
	t.Cleanup(httpclient.UseConnectionsOnce())

	s := NewMemoryStorage()
	s.logger = slog.New(slog.DiscardHandler)
	requests := make(chan struct{}, 2)

	endpoint := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests <- struct{}{}
	}))
	t.Cleanup(endpoint.Close)

	putDestinationRule(t, s, "conn", endpoint.URL, 10, &RetryPolicy{MaximumRetryAttempts: int32Ptr(0)})

	synctest.Test(t, func(t *testing.T) {
		putManyEvents(t, s, "conn", 1)
	})

	putManyEvents(t, s, "conn", 1)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if err := service.WaitContext(ctx, s.deliveries.Running()); err != nil {
		t.Fatalf("delivery outside the bubble: %v", err)
	}

	if got := len(requests); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

// The client reports a transport that gave up waiting as a timeout, which is
// retried and written to the dead letter queue as one.
func TestTransportError_RequestTimedOut(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	endpoint := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	t.Cleanup(endpoint.Close)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := newDestinationClient().Do(req)
	if err == nil {
		_ = resp.Body.Close()

		t.Fatal("the request did not time out")
	}

	if got := transportError(err); got.Code != errorCodeTimeout || !got.Retryable {
		t.Errorf("failure of %v = (%s, retryable %v), want (%s, retryable true)", err, got.Code, got.Retryable, errorCodeTimeout)
	}
}

// The storage of kumo lives as long as the process, so what a delivery inside a
// testing/synctest bubble leaves in it has to work outside of that bubble too,
// and its waits have to end on the bubble's clock.
func TestDelivery_OutlivesABubble(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// rate is the InvocationRateLimitPerSecond of the destination.
		rate int32
	}{
		{name: "waiting for a retry"},
		{name: "waiting for a retry and the rate limit", rate: 10},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage()
			s.logger = slog.New(slog.DiscardHandler)
			log := &sendLog{status: http.StatusInternalServerError}
			s.destinationClient = log.client()

			putDestinationRule(t, s, "bubble", "http://endpoint.test/bubble", tt.rate, &RetryPolicy{MaximumRetryAttempts: int32Ptr(1)})

			synctest.Test(t, func(t *testing.T) {
				putManyEvents(t, s, "bubble", 2)
				time.Sleep(time.Minute)
				synctest.Wait()

				if got := len(log.times("/bubble")); got != 4 {
					t.Errorf("requests in the bubble = %d, want 4", got)
				}
			})

			putManyEvents(t, s, "bubble", 1)

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			if err := service.WaitContext(ctx, s.deliveries.Running()); err != nil {
				t.Fatalf("deliveries outside the bubble: %v", err)
			}

			if got := len(log.times("/bubble")); got != 6 {
				t.Errorf("requests = %d, want 6", got)
			}
		})
	}
}
