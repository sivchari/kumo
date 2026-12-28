package eventbridge

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/httpclient"
)

// Caps on the delivery attempts in flight, applied separately to API
// destinations and to AWS service targets. A target gets only a share of the
// total, so that one that hangs or keeps failing leaves slots for the others.
const (
	maxConcurrentAttempts          = 64
	maxConcurrentAttemptsPerTarget = 16
)

// deliveryTimeout bounds one attempt over HTTP.
const deliveryTimeout = 5 * time.Second

// maxDrainBytes bounds how much of an unread reply is consumed so that its
// connection can be reused.
const maxDrainBytes = 64 * 1024

// newDeliveryTransport returns a transport that keeps a connection open for
// every attempt that can be in flight, so that attempts reuse connections
// instead of each taking an ephemeral port, unless connections are used once.
func newDeliveryTransport() http.RoundTripper {
	transport := httpclient.NewTransport()
	transport.MaxIdleConns = maxConcurrentAttempts
	transport.MaxIdleConnsPerHost = maxConcurrentAttempts
	transport.MaxConnsPerHost = maxConcurrentAttempts

	return httpclient.NewSwitchableTransport(transport)
}

// newDestinationClient returns the client for API destinations. It follows no
// redirect: the credentials of the connection belong to the configured endpoint,
// and net/http would repeat its API key header to whatever host the reply names.
func newDestinationClient() *http.Client {
	return &http.Client{
		Timeout:       deliveryTimeout,
		Transport:     newDeliveryTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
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
	// slots is made for the first attempt that uses it and dropped with the
	// last of users: the throttle outlives a testing/synctest bubble, and a
	// channel made inside one cannot be used outside of it. Both are guarded
	// by throttle.mu.
	slots chan struct{}
	users int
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
// function that frees its slot. A rate above zero limits the attempts to that
// many per second. The wait ends with the error of ctx, or with that of check,
// which may be nil and is asked whether the delivery is still wanted.
func (t *throttle) acquire(ctx context.Context, target string, rate int32, check func() error) (func(), error) {
	own := t.of(target)
	slots := t.join(own)

	if !take(ctx, slots) {
		t.leave(own)

		return nil, waitError(ctx)
	}

	// The slots are given back unless the caller takes them over, also when
	// check panics.
	release := func() {
		<-slots
		t.leave(own)
	}
	handedOver := false

	defer func() {
		if !handedOver {
			release()
		}
	}()

	// An unwanted delivery must not use up a turn of the rate limit.
	if err := ask(check); err != nil {
		return nil, err
	}

	// The turn is awaited before taking a shared slot, so that a slow rate
	// limit holds back no other target.
	if !t.awaitTurn(ctx, own, rate) || !take(ctx, t.total) {
		return nil, waitError(ctx)
	}

	release = func() {
		<-t.total
		<-slots
		t.leave(own)
	}

	// The configuration may have changed during the wait.
	if err := ask(check); err != nil {
		return nil, err
	}

	handedOver = true

	return release, nil
}

// waitError is the error of a wait that the end of ctx cut short.
func waitError(ctx context.Context) error {
	return fmt.Errorf("eventbridge: wait for a delivery slot: %w", context.Cause(ctx))
}

// ask returns what check says, or nil without one.
func ask(check func() error) error {
	if check == nil {
		return nil
	}

	return check()
}

func (t *throttle) of(target string) *targetThrottle {
	t.mu.Lock()
	defer t.mu.Unlock()

	own, ok := t.targets[target]
	if !ok {
		own = &targetThrottle{}
		t.targets[target] = own
	}

	return own
}

// join returns the slots of own, which the caller uses until it calls leave.
func (t *throttle) join(own *targetThrottle) chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()

	if own.users == 0 {
		own.slots = make(chan struct{}, maxConcurrentAttemptsPerTarget)
	}

	own.users++

	return own.slots
}

func (t *throttle) leave(own *targetThrottle) {
	t.mu.Lock()
	defer t.mu.Unlock()

	own.users--
	if own.users == 0 {
		own.slots = nil
	}
}

// awaitTurn spaces the attempts to a target evenly at rate per second,
// reporting false when ctx ends first.
func (t *throttle) awaitTurn(ctx context.Context, own *targetThrottle, rate int32) bool {
	if rate <= 0 {
		return true
	}

	t.mu.Lock()

	now := time.Now()
	interval := time.Second / time.Duration(rate)

	// Only the holders of the slots take turns, so one further ahead than all of
	// them can reach was taken on another clock: that outside of a
	// testing/synctest bubble is decades ahead of the one inside.
	turn := own.next
	if turn.Before(now) || turn.Sub(now) > maxConcurrentAttemptsPerTarget*interval {
		turn = now
	}

	own.next = turn.Add(interval)

	t.mu.Unlock()

	// No timer for a turn that has come: the race detector of Go 1.26 can crash
	// when the goroutines of a testing/synctest bubble run expired ones at once.
	wait := turn.Sub(now)
	if wait <= 0 {
		return ctx.Err() == nil
	}

	select {
	case <-time.After(wait):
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
