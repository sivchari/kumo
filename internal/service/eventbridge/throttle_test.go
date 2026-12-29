package eventbridge

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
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

	for batch := range slices.Chunk(entries, maxEntries) {
		if _, err := s.PutEvents(context.Background(), batch); err != nil {
			t.Fatalf("PutEvents: %v", err)
		}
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

func TestDelivery_HangingDestinationsDoNotHoldUpServices(t *testing.T) {
	t.Parallel()

	const (
		destinations = 8
		events       = 100
	)

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		s.logger = slog.New(slog.DiscardHandler)
		s.destinationClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()

			return nil, req.Context().Err()
		})}

		publisher := &gatedPublisher{healthy: testSNSTopicARN, gate: make(chan struct{})}
		s.SetSNSPublisher(publisher)

		// More hanging destinations than it takes to use up their slots.
		for i := range destinations {
			source := fmt.Sprintf("hang-%d", i)
			putDestinationRule(t, s, source, "http://endpoint.test/"+source, defaultInvocationRate, nil)
			putManyEvents(t, s, source, events)
		}

		// Past the rate limit's turns, so that the destinations hold every slot
		// they can.
		time.Sleep(time.Second)
		synctest.Wait()

		putThrottleRule(t, s, "healthy", nil, testSNSTopicARN)

		start := time.Now()

		putManyEvents(t, s, "healthy", events)
		synctest.Wait()

		if _, _, served := publisher.counts(); served != events {
			t.Errorf("SNS target received %d events after %s, want %d", served, time.Since(start), events)
		}

		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
}

// roundTripFunc is a transport that replies without a network, which lets a
// test drive HTTP deliveries on a fake clock.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// sendLog records when each request left, by the path it was sent to.
type sendLog struct {
	status int

	mu   sync.Mutex
	sent map[string][]time.Time
}

func (l *sendLog) client() *http.Client {
	l.sent = make(map[string][]time.Time)

	return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		l.mu.Lock()
		defer l.mu.Unlock()

		l.sent[req.URL.Path] = append(l.sent[req.URL.Path], time.Now())

		return &http.Response{StatusCode: l.status, Header: http.Header{}, Body: http.NoBody}, nil
	})}
}

func (l *sendLog) times(path string) []time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()

	return slices.Clone(l.sent[path])
}

func TestDelivery_InvocationRateLimit(t *testing.T) {
	t.Parallel()

	const (
		events  = 40
		retries = 2
		rate    = 10
	)

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		s.logger = slog.New(slog.DiscardHandler)
		log := &sendLog{status: http.StatusInternalServerError}
		s.destinationClient = log.client()

		putDestinationRule(t, s, "paced", "http://endpoint.test/paced", rate, &RetryPolicy{MaximumRetryAttempts: int32Ptr(retries)})
		putManyEvents(t, s, "paced", events)

		// Long enough on the fake clock for every attempt to have had its turn.
		time.Sleep(events * (retries + 1) * time.Second)
		synctest.Wait()

		sent := log.times("/paced")
		if len(sent) != events*(retries+1) {
			t.Fatalf("requests = %d, want %d", len(sent), events*(retries+1))
		}

		for i := 1; i < len(sent); i++ {
			if gap := sent[i].Sub(sent[i-1]); gap < time.Second/rate {
				t.Fatalf("request %d left %s after the one before, want at least %s", i, gap, time.Second/rate)
			}
		}
	})
}

// sentMessage is a message a queueLog was asked to send.
type sentMessage struct {
	queueARN, body, groupID string
	attributes              map[string]MessageAttribute
}

// queueLog is a QueueSender that accepts every message and keeps it.
type queueLog struct {
	mu       sync.Mutex
	messages []sentMessage
}

func (l *queueLog) SendMessage(_ context.Context, queueARN, body, groupID string, attributes map[string]MessageAttribute) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.messages = append(l.messages, sentMessage{queueARN: queueARN, body: body, groupID: groupID, attributes: attributes})

	return nil
}

func (l *queueLog) all() []sentMessage {
	l.mu.Lock()
	defer l.mu.Unlock()

	return slices.Clone(l.messages)
}

// putSlowRule targets an API destination that takes one request a second, with
// events that expire after maxAge seconds going to a dead-letter queue.
func putSlowRule(t *testing.T, s *MemoryStorage, source string, maxAge int32) {
	t.Helper()

	ctx := context.Background()

	dest, err := s.CreateAPIDestination(ctx, &CreateAPIDestinationRequest{
		Name: source, ConnectionArn: testConnection(t, s, source), HTTPMethod: http.MethodPost,
		InvocationEndpoint: "http://endpoint.test/" + source, InvocationRateLimitPerSecond: 1,
	})
	if err != nil {
		t.Fatalf("CreateAPIDestination: %v", err)
	}

	if _, err := s.PutRule(ctx, &PutRuleRequest{Name: source, EventPattern: `{"source":["` + source + `"]}`}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	target := TargetInput{
		ID:               testTargetID1,
		Arn:              dest.Arn,
		RetryPolicy:      &RetryPolicy{MaximumEventAgeInSeconds: int32Ptr(maxAge)},
		DeadLetterConfig: &DeadLetterConfig{Arn: "arn:aws:sqs:us-east-1:000000000000:dlq"},
	}
	if _, err := s.PutTargets(ctx, "", source, []TargetInput{target}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}
}

func TestDelivery_EventExpiresWhileWaiting(t *testing.T) {
	t.Parallel()

	const (
		events = 100
		maxAge = 60
		// One attempt a second leaves a turn at every second up to the maximum age.
		inTime = maxAge + 1
	)

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		s.logger = slog.New(slog.DiscardHandler)
		sends := &sendLog{status: http.StatusOK}
		s.destinationClient = sends.client()
		deadLetters := &queueLog{}
		s.SetQueueSender(deadLetters)

		putSlowRule(t, s, "slow", maxAge)

		start := time.Now()

		putManyEvents(t, s, "slow", events)
		s.deliveries.Wait()

		sent := sends.times("/slow")
		if len(sent) != inTime {
			t.Errorf("requests = %d, want %d", len(sent), inTime)
		}

		for _, at := range sent {
			if age := at.Sub(start); age > maxAge*time.Second {
				t.Errorf("an event was sent at age %s, past the maximum of %ds", age, maxAge)
			}
		}

		expired := deadLetters.all()
		if len(expired) != events-inTime {
			t.Fatalf("dead-lettered events = %d, want %d", len(expired), events-inTime)
		}

		for name, want := range map[string]string{
			"EXHAUSTED_RETRY_CONDITION": conditionMaximumEventAge,
			"ERROR_CODE":                ErrorCodeThrottling,
		} {
			if got := expired[0].attributes[name].StringValue; got != want {
				t.Errorf("dead-letter attribute %s = %q, want %q", name, got, want)
			}
		}
	})
}

func TestThrottle_RateWaitHoldsNoSharedSlot(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		limits := newThrottle()
		ctx, cancel := context.WithCancel(context.Background())

		// Enough rate-limited targets to use up the shared slots, were the
		// waiting attempts to hold them.
		for i := range maxConcurrentAttempts / maxConcurrentAttemptsPerTarget * 2 {
			for range maxConcurrentAttemptsPerTarget {
				go func() {
					if release, err := limits.acquire(ctx, fmt.Sprintf("paced-%d", i), 1, nil); err == nil {
						release()
					}
				}()
			}
		}

		synctest.Wait()

		start := time.Now()

		release, err := limits.acquire(ctx, "unlimited", 0, nil)
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}

		release()

		if waited := time.Since(start); waited != 0 {
			t.Errorf("unlimited target waited %s", waited)
		}

		cancel()
		synctest.Wait()
	})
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
// testConnection creates a connection named name and returns its ARN.
func testConnection(t *testing.T, s *MemoryStorage, name string) string {
	t.Helper()

	conn, err := s.CreateConnection(context.Background(), &CreateConnectionRequest{
		Name: name, AuthorizationType: authorizationAPIKey,
	})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}

	return conn.Arn
}

func putDestinationRule(t *testing.T, s *MemoryStorage, source, endpoint string, rate int32, policy *RetryPolicy) {
	t.Helper()

	dest, err := s.CreateAPIDestination(context.Background(), &CreateAPIDestinationRequest{
		Name:                         source,
		ConnectionArn:                testConnection(t, s, source),
		InvocationEndpoint:           endpoint,
		HTTPMethod:                   http.MethodPost,
		InvocationRateLimitPerSecond: rate,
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

	putDestinationRule(t, s, "reuse", endpoint.server.URL, 10000, &RetryPolicy{MaximumRetryAttempts: int32Ptr(retries)})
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
