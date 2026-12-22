package eventbridge

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

// Caps on the delivery attempts in flight. A target gets only a share of the
// total, so that one that hangs or keeps failing leaves slots for the others.
const (
	maxConcurrentAttempts          = 64
	maxConcurrentAttemptsPerTarget = 16
)

// maxDrainBytes bounds how much of an unread reply is consumed so that its
// connection can be reused.
const maxDrainBytes = 64 * 1024

// newDeliveryTransport returns a transport that keeps a connection open for
// every attempt that can be in flight, so that attempts reuse connections
// instead of each taking an ephemeral port.
func newDeliveryTransport() *http.Transport {
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	}

	transport.MaxIdleConns = maxConcurrentAttempts
	transport.MaxIdleConnsPerHost = maxConcurrentAttempts
	transport.MaxConnsPerHost = maxConcurrentAttempts

	return transport
}

// drain consumes what is left of a reply; closing an unread one costs its
// connection.
func drain(body io.Reader) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainBytes))
}

// defaultInvocationRate is the number of requests per second an API
// destination takes when it names none, which is also AWS's default quota.
const defaultInvocationRate = 300

// throttle bounds the delivery attempts in flight, in total and per target,
// and paces the attempts to a rate-limited target.
type throttle struct {
	total chan struct{}

	mu      sync.Mutex
	targets map[string]*targetThrottle
}

// targetThrottle is the part of throttle that belongs to one target.
type targetThrottle struct {
	slots chan struct{}
	// next is the earliest time the rate limit lets another attempt start. It
	// is guarded by throttle.mu.
	next time.Time
}

func newThrottle() *throttle {
	return &throttle{
		total:   make(chan struct{}, maxConcurrentAttempts),
		targets: make(map[string]*targetThrottle),
	}
}

// acquire waits until a delivery to target may be attempted and returns the
// function that frees its slot, or false when ctx ends first. A rate above zero
// limits the attempts to that many per second.
func (t *throttle) acquire(ctx context.Context, target string, rate int32) (func(), bool) {
	own := t.of(target)
	if !take(ctx, own.slots) {
		return nil, false
	}

	// The turn is awaited before taking a shared slot, so that a slow rate
	// limit holds back no other target.
	if !t.awaitTurn(ctx, own, rate) || !take(ctx, t.total) {
		<-own.slots

		return nil, false
	}

	return func() {
		<-t.total
		<-own.slots
	}, true
}

func (t *throttle) of(target string) *targetThrottle {
	t.mu.Lock()
	defer t.mu.Unlock()

	own, ok := t.targets[target]
	if !ok {
		own = &targetThrottle{slots: make(chan struct{}, maxConcurrentAttemptsPerTarget)}
		t.targets[target] = own
	}

	return own
}

// awaitTurn spaces the attempts to a target evenly at rate per second,
// reporting false when ctx ends first.
func (t *throttle) awaitTurn(ctx context.Context, own *targetThrottle, rate int32) bool {
	if rate <= 0 {
		return true
	}

	t.mu.Lock()

	now := time.Now()

	turn := own.next
	if turn.Before(now) {
		turn = now
	}

	own.next = turn.Add(time.Second / time.Duration(rate))

	t.mu.Unlock()

	select {
	case <-time.After(turn.Sub(now)):
		return true
	case <-ctx.Done():
		return false
	}
}

// take occupies one of the slots, reporting false when ctx ends first.
func take(ctx context.Context, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}
