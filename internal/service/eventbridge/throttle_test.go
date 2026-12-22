package eventbridge

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// gatedPublisher fails every publish to a topic that is not healthy, holding
// each one until the gate opens, and records how many are in flight at once.
type gatedPublisher struct {
	healthy string
	gate    chan struct{}
	// done is closed once want publishes have returned.
	done chan struct{}
	want int

	mu       sync.Mutex
	inFlight int
	peak     int
	returned int
	served   int
}

func (p *gatedPublisher) Publish(ctx context.Context, topicARN, _ string) error {
	if topicARN == p.healthy {
		p.mu.Lock()
		defer p.mu.Unlock()

		p.served++

		return nil
	}

	p.mu.Lock()
	p.inFlight++
	p.peak = max(p.peak, p.inFlight)
	p.mu.Unlock()

	select {
	case <-p.gate:
	case <-ctx.Done():
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.inFlight--

	p.returned++
	if p.returned == p.want {
		close(p.done)
	}

	return errTargetDown
}

func (p *gatedPublisher) counts() (inFlight, peak, served int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.inFlight, p.peak, p.served
}

// putThrottleRule targets each topic with one rule matching source.
func putThrottleRule(t *testing.T, s *MemoryStorage, source string, policy *RetryPolicy, topics ...string) {
	t.Helper()

	for i, topic := range topics {
		name := fmt.Sprintf("%s-%d", source, i)

		if _, err := s.PutRule(context.Background(), &PutRuleRequest{Name: name, EventPattern: `{"source":["` + source + `"]}`}); err != nil {
			t.Fatalf("PutRule: %v", err)
		}

		if _, err := s.PutTargets(context.Background(), "", name, []TargetInput{{ID: testTargetID1, Arn: topic, RetryPolicy: policy}}); err != nil {
			t.Fatalf("PutTargets: %v", err)
		}
	}
}

func putManyEvents(t *testing.T, s *MemoryStorage, source string, n int) {
	t.Helper()

	entries := make([]PutEventsRequestEntry, n)
	for i := range entries {
		entries[i] = PutEventsRequestEntry{Source: source, DetailType: testDetailTypeOrder, Detail: `{}`}
	}

	if _, err := s.PutEvents(context.Background(), entries); err != nil {
		t.Fatalf("PutEvents: %v", err)
	}
}

func TestDelivery_PeakConcurrency(t *testing.T) {
	t.Parallel()

	const (
		events  = 1000
		retries = 2
	)

	tests := []struct {
		name    string
		targets int
		want    int
	}{
		{name: "one target gets its share", targets: 1, want: maxConcurrentAttemptsPerTarget},
		{name: "many targets share the total", targets: 8, want: maxConcurrentAttempts},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage()
				s.logger = slog.New(slog.DiscardHandler)

				publisher := &gatedPublisher{
					gate: make(chan struct{}),
					done: make(chan struct{}),
					want: events * (retries + 1) * tt.targets,
				}
				s.SetSNSPublisher(publisher)

				topics := make([]string, tt.targets)
				for i := range topics {
					topics[i] = fmt.Sprintf("%s-%d", testSNSTopicARN, i)
				}

				putThrottleRule(t, s, "peak", &RetryPolicy{MaximumRetryAttempts: int32Ptr(retries)}, topics...)

				// PutEvents returns although no delivery can finish yet.
				putManyEvents(t, s, "peak", events)
				synctest.Wait()

				if inFlight, _, _ := publisher.counts(); inFlight != tt.want {
					t.Errorf("attempts in flight = %d, want %d", inFlight, tt.want)
				}

				close(publisher.gate)
				<-publisher.done

				if _, peak, _ := publisher.counts(); peak != tt.want {
					t.Errorf("peak attempts in flight = %d, want %d", peak, tt.want)
				}
			})
		})
	}
}

// failingEndpoint is an HTTP endpoint that fails every request and counts the
// requests and the connections that carried them.
type failingEndpoint struct {
	server *httptest.Server
	// done is closed once want requests have arrived.
	done chan struct{}
	want int32

	requests    atomic.Int32
	connections atomic.Int32
}

func newFailingEndpoint(t *testing.T, want int32) *failingEndpoint {
	t.Helper()

	e := &failingEndpoint{done: make(chan struct{}), want: want}
	e.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		// A reply with a body is reusable only once the client has read it.
		_, _ = w.Write([]byte(`{"message":"down"}`))

		if e.requests.Add(1) == e.want {
			close(e.done)
		}
	}))
	e.server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			e.connections.Add(1)
		}
	}
	e.server.Start()
	t.Cleanup(e.server.Close)

	return e
}

// putDestinationRule targets an API destination for endpoint with a rule
// matching source.
func putDestinationRule(t *testing.T, s *MemoryStorage, source, endpoint string, policy *RetryPolicy) {
	t.Helper()

	dest, err := s.CreateAPIDestination(context.Background(), &CreateAPIDestinationRequest{
		Name:                         source,
		InvocationEndpoint:           endpoint,
		HTTPMethod:                   http.MethodPost,
		InvocationRateLimitPerSecond: 10000,
	})
	if err != nil {
		t.Fatalf("CreateAPIDestination: %v", err)
	}

	putThrottleRule(t, s, source, policy, dest.Arn)
}

func TestDelivery_ReusesConnections(t *testing.T) {
	t.Parallel()

	const (
		events  = 200
		retries = 1
	)

	s := NewMemoryStorage()
	s.logger = slog.New(slog.DiscardHandler)

	t.Cleanup(func() { _ = s.Close() })

	endpoint := newFailingEndpoint(t, events*(retries+1))

	putDestinationRule(t, s, "reuse", endpoint.server.URL, &RetryPolicy{MaximumRetryAttempts: int32Ptr(retries)})
	putManyEvents(t, s, "reuse", events)
	<-endpoint.done

	// The transport may finish dialing a spare connection, so the bound is its
	// per-host limit rather than the number of attempts in flight.
	if got := endpoint.connections.Load(); got > maxConcurrentAttempts {
		t.Errorf("%d requests opened %d connections, want at most %d", endpoint.requests.Load(), got, maxConcurrentAttempts)
	}
}

func TestDelivery_HangingTargetDoesNotStarveOthers(t *testing.T) {
	t.Parallel()

	const events = 1000

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		s.logger = slog.New(slog.DiscardHandler)

		publisher := &gatedPublisher{healthy: testSNSTopicARN + "-healthy", gate: make(chan struct{})}
		s.SetSNSPublisher(publisher)

		putThrottleRule(t, s, "starve", nil, testSNSTopicARN+"-hanging", publisher.healthy)
		putManyEvents(t, s, "starve", events)
		synctest.Wait()

		inFlight, _, served := publisher.counts()
		if served != events {
			t.Errorf("healthy target received %d events, want %d", served, events)
		}

		if inFlight != maxConcurrentAttemptsPerTarget {
			t.Errorf("hanging target holds %d attempts, want %d", inFlight, maxConcurrentAttemptsPerTarget)
		}

		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
}
