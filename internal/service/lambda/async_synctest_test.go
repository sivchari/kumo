package lambda

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// scriptedDeliverer returns results[i] for the i-th attempt (the last result
// repeats) and records each attempt's time on the bubble's virtual clock.
type scriptedDeliverer struct {
	mu      sync.Mutex
	results []deliveryResult
	times   []time.Time
}

func (s *scriptedDeliverer) deliver(_ context.Context, _ string, _ []byte) deliveryResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	i := len(s.times)
	s.times = append(s.times, time.Now())

	return s.results[min(i, len(s.results)-1)]
}

func (s *scriptedDeliverer) attempts() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.times)
}

// gaps returns the intervals between consecutive attempts.
func (s *scriptedDeliverer) gaps() []time.Duration {
	times := s.attempts()
	gaps := make([]time.Duration, 0, max(len(times)-1, 0))

	for i := 1; i < len(times); i++ {
		gaps = append(gaps, times[i].Sub(times[i-1]))
	}

	return gaps
}

func TestAsyncDeliver_BackoffDoublesUpToCap(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		d := newAsyncDispatcher()
		deliverer := &scriptedDeliverer{results: []deliveryResult{
			asyncSystemError, asyncSystemError, asyncSystemError, asyncSystemError, asyncSystemError,
			asyncSystemError, asyncSystemError, asyncSystemError, asyncSystemError, asyncDelivered,
		}}

		d.deliver(t.Context(), "fn",
			&asyncEvent{deliverer: deliverer, payload: []byte(`{}`), deadline: time.Now().Add(d.maxEventAge)})

		want := []time.Duration{
			100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond,
			800 * time.Millisecond, 1600 * time.Millisecond, 3200 * time.Millisecond,
			asyncMaxBackoff, asyncMaxBackoff, asyncMaxBackoff,
		}

		if got := deliverer.gaps(); !slices.Equal(got, want) {
			t.Errorf("retry gaps = %v, want %v", got, want)
		}
	})
}

func TestAsyncDispatcher_NoDeliveryAfterMaxEventAge(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		d := newAsyncDispatcher()
		deliverer := &scriptedDeliverer{results: []deliveryResult{asyncSystemError}}

		d.enqueue("fn", deliverer, []byte(`{}`))

		time.Sleep(asyncMaxEventAge - time.Hour)
		synctest.Wait()

		if got := len(deliverer.attempts()); got < 2 {
			t.Fatalf("attempts within max event age = %d, want the event kept retrying", got)
		}

		time.Sleep(time.Hour + 2*asyncMaxBackoff)
		synctest.Wait()

		expired := len(deliverer.attempts())

		time.Sleep(time.Hour)
		synctest.Wait()

		if got := len(deliverer.attempts()); got != expired {
			t.Errorf("attempts after expiry grew from %d to %d, want the event dropped", expired, got)
		}

		d.close()
	})
}
