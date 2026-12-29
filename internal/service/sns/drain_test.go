package sns

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const (
	drainTopicARN = "arn:aws:sns:us-east-1:000000000000:drained"
	drainPayload  = "secret-payload"
	lostLog       = "deliveries to http endpoints lost at shutdown"
)

// delayedEndpoint answers every POST after delay, unless the request is
// cancelled first: with 503 the first failures times, with 200 afterwards.
type delayedEndpoint struct {
	delay    time.Duration
	failures int32
	attempts atomic.Int32
}

func (e *delayedEndpoint) RoundTrip(req *http.Request) (*http.Response, error) {
	status := http.StatusOK
	if e.attempts.Add(1) <= e.failures {
		status = http.StatusServiceUnavailable
	}

	select {
	case <-req.Context().Done():
		return nil, fmt.Errorf("request cancelled: %w", context.Cause(req.Context()))
	case <-time.After(e.delay):
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: http.NoBody}, nil
	}
}

// lockedLog is a log that deliveries write to from their own goroutines.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	// A Buffer's Write returns no error.
	n, _ := l.buf.Write(p)

	return n, nil
}

// lines returns the lines logged so far that contain substr.
func (l *lockedLog) lines(substr string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	var lines []string

	for line := range strings.Lines(l.buf.String()) {
		if strings.Contains(line, substr) {
			lines = append(lines, line)
		}
	}

	return lines
}

// captureLog makes the default logger write to the returned log for the rest of
// the test, which therefore may not run in parallel.
func captureLog(t *testing.T) *lockedLog {
	t.Helper()

	log := &lockedLog{}
	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return log
}

// newDrainStore returns a storage that posts to endpoint. Like the storage of
// kumo, it is made outside of any synctest bubble.
func newDrainStore(endpoint *delayedEndpoint) *MemoryStorage {
	store := NewMemoryStorage("")
	store.http.client = &http.Client{Timeout: httpDeliveryTimeout, Transport: endpoint}

	return store
}

// enqueueForDrain queues a message whose dead-letter move, when moved is not
// nil, counts itself there.
func enqueueForDrain(store *MemoryStorage, moved *atomic.Int32) {
	header := http.Header{}
	header.Set(headerTopicARN, drainTopicARN)

	req := httpRequest{url: "http://endpoint.test/", header: header, body: []byte(drainPayload)}

	if moved != nil {
		header.Set(headerSubscriptionARN, drainTopicARN+":sub")

		req.deadLetter = func() { moved.Add(1) }
	}

	store.http.enqueue("sub", req)
}

// drainCase drains, within 3s, two messages queued for one endpoint.
type drainCase struct {
	name       string
	endpoint   *delayedEndpoint
	retryDelay time.Duration
	took       time.Duration
	wantErr    bool
	attempts   int32
	// lost is what the log of a topic's lost messages says, empty for none.
	lost string
}

func TestDrain_HTTPDeliveries(t *testing.T) {
	tests := []drainCase{
		{
			name:     "waits for the queued messages",
			endpoint: &delayedEndpoint{delay: time.Second},
			took:     2 * time.Second,
			attempts: 2,
		},
		{
			name:     "gives up on a hung endpoint when its time ends",
			endpoint: &delayedEndpoint{delay: time.Hour},
			took:     3 * time.Second,
			wantErr:  true,
			attempts: 1,
			lost:     "messages=2",
		},
		{
			name:       "retries while there is time",
			endpoint:   &delayedEndpoint{failures: 1},
			retryDelay: 100 * time.Millisecond,
			took:       100 * time.Millisecond,
			attempts:   3,
		},
		{
			// Each message is retried once, after 1s; the next retry would be
			// too late, and leaves the rest of the time to the message behind.
			name:       "stops retrying near the deadline",
			endpoint:   &delayedEndpoint{failures: 100},
			retryDelay: time.Second,
			took:       2 * time.Second,
			attempts:   4,
			lost:       "messages=2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := captureLog(t)
			store := newDrainStore(tt.endpoint)
			store.http.retryDelay = tt.retryDelay

			synctest.Test(t, func(t *testing.T) { tt.run(t, New(store)) })
			checkLostLog(t, log, tt.lost)
		})
	}
}

// run drains and closes svc, inside a synctest bubble.
func (tt drainCase) run(t *testing.T, svc *Service) {
	t.Helper()

	store, ok := svc.storage.(*MemoryStorage)
	if !ok {
		t.Fatalf("storage is %T", svc.storage)
	}

	enqueueForDrain(store, nil)
	enqueueForDrain(store, nil)
	synctest.Wait()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	start := time.Now()
	err := svc.Drain(ctx)

	if took := time.Since(start); took != tt.took || (err != nil) != tt.wantErr {
		t.Errorf("Drain() = %v after %s, want error %t after %s", err, took, tt.wantErr, tt.took)
	}

	if err := svc.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	if got := tt.endpoint.attempts.Load(); got != tt.attempts {
		t.Errorf("attempts = %d, want %d", got, tt.attempts)
	}
}

// What a drain cannot deliver is moved while the queues are still open.
func TestDrain_MovesUndeliveredMessagesToTheDeadLetterQueue(t *testing.T) {
	tests := []struct {
		name       string
		endpoint   *delayedEndpoint
		retryDelay time.Duration
		took       time.Duration
	}{
		{name: "endpoint that does not answer", endpoint: &delayedEndpoint{delay: time.Hour}, took: 2800 * time.Millisecond},
		{name: "endpoint failing until no retry is left", endpoint: &delayedEndpoint{failures: 100}, retryDelay: time.Second, took: 2 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := captureLog(t)
			store := newDrainStore(tt.endpoint)
			store.http.retryDelay = tt.retryDelay

			var moved atomic.Int32

			synctest.Test(t, func(t *testing.T) {
				enqueueForDrain(store, &moved)
				enqueueForDrain(store, &moved)
				synctest.Wait()

				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()

				start := time.Now()
				if err := store.Drain(ctx); err != nil || time.Since(start) != tt.took {
					t.Errorf("Drain() = %v after %s, want none after %s", err, time.Since(start), tt.took)
				}

				if err := store.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}
			})

			if got := moved.Load(); got != 2 {
				t.Errorf("moved = %d, want 2", got)
			}

			checkLostLog(t, log, "")
		})
	}
}

// checkLostLog checks that the log names the topic with the count want, once,
// or reports nothing lost when want is empty, and never holds a payload.
func checkLostLog(t *testing.T, log *lockedLog, want string) {
	t.Helper()

	lost := log.lines(lostLog)

	switch {
	case want == "" && len(lost) != 0:
		t.Errorf("lost = %q, want none", lost)
	case want != "" && (len(lost) != 1 || !strings.Contains(lost[0], "topicArn="+drainTopicARN+" "+want)):
		t.Errorf("lost = %q, want one line for the topic with %s", lost, want)
	}

	if leaked := log.lines(drainPayload); len(leaked) != 0 {
		t.Errorf("log holds a payload: %q", leaked)
	}
}

// A publish still running once SNS is closed has nothing left to send it.
func TestEnqueue_AfterCloseIsLost(t *testing.T) {
	log := captureLog(t)
	endpoint := &delayedEndpoint{}
	store := newDrainStore(endpoint)

	synctest.Test(t, func(t *testing.T) {
		if err := New(store).Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		enqueueForDrain(store, nil)
		synctest.Wait()

		if got := endpoint.attempts.Load(); got != 0 {
			t.Errorf("attempts = %d, want none", got)
		}
	})

	checkLostLog(t, log, "messages=1")
}
