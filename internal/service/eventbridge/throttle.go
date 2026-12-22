package eventbridge

import (
	"context"
	"sync"
)

// Caps on the delivery attempts in flight. A target gets only a share of the
// total, so that one that hangs or keeps failing leaves slots for the others.
const (
	maxConcurrentAttempts          = 64
	maxConcurrentAttemptsPerTarget = 16
)

// throttle bounds the delivery attempts in flight, in total and per target.
type throttle struct {
	total chan struct{}

	mu      sync.Mutex
	targets map[string]chan struct{}
}

func newThrottle() *throttle {
	return &throttle{
		total:   make(chan struct{}, maxConcurrentAttempts),
		targets: make(map[string]chan struct{}),
	}
}

// acquire waits for a slot to attempt a delivery to target and returns the
// function that frees it, or false when ctx ends first.
func (t *throttle) acquire(ctx context.Context, target string) (func(), bool) {
	own := t.slotsOf(target)
	if !take(ctx, own) {
		return nil, false
	}

	if !take(ctx, t.total) {
		<-own

		return nil, false
	}

	return func() {
		<-t.total
		<-own
	}, true
}

func (t *throttle) slotsOf(target string) chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()

	slots, ok := t.targets[target]
	if !ok {
		slots = make(chan struct{}, maxConcurrentAttemptsPerTarget)
		t.targets[target] = slots
	}

	return slots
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
