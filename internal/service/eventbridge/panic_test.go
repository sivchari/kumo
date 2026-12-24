package eventbridge

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// panickingPublisher panics on its first failures calls and counts them all.
type panickingPublisher struct {
	failures int32
	calls    atomic.Int32
}

func (p *panickingPublisher) Publish(context.Context, string, string) error {
	if p.calls.Add(1) <= p.failures {
		panic("publisher bug")
	}

	return nil
}

func TestDeliver_PanicReleasesItsSlot(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()

		// Were a panic to keep its slot, the last event would never be sent.
		publisher := &panickingPublisher{failures: maxConcurrentAttemptsPerTarget}
		s.SetSNSPublisher(publisher)

		putThrottleRule(t, s, "panic", nil, testSNSTopicARN)
		putManyEvents(t, s, "panic", maxConcurrentAttemptsPerTarget+1)
		synctest.Wait()

		if got := publisher.calls.Load(); got != maxConcurrentAttemptsPerTarget+1 {
			t.Errorf("publishes = %d, want %d", got, maxConcurrentAttemptsPerTarget+1)
		}

		if err := s.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
}

func TestThrottleAcquire_FailingCheckReleasesTheSlots(t *testing.T) {
	t.Parallel()

	// The first call of the check is made with the target slot held, the second
	// one with both slots held.
	tests := []struct {
		name   string
		on     int
		panics bool
	}{
		{name: "error before the wait for a turn", on: 1},
		{name: "error after it", on: 2},
		{name: "panic before the wait for a turn", on: 1, panics: true},
		{name: "panic after it", on: 2, panics: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			limits := newThrottle()
			calls := 0
			check := func() error {
				calls++

				switch {
				case calls != tt.on:
					return nil
				case tt.panics:
					panic("check bug")
				default:
					return errDeliveryAbandoned
				}
			}

			func() {
				defer func() {
					if got := recover() != nil; got != tt.panics {
						t.Errorf("acquire panicked = %t, want %t", got, tt.panics)
					}
				}()

				_, _ = limits.acquire(t.Context(), "target", 0, check)
			}()

			if own, total := len(limits.of("target").slots), len(limits.total); own != 0 || total != 0 {
				t.Errorf("slots held = %d of the target and %d in total, want none", own, total)
			}
		})
	}
}
