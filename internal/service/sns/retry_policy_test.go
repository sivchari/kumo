package sns

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// Which policy applies, and the waits of its phases.
func TestEffectiveRetryPolicy_Waits(t *testing.T) {
	t.Parallel()

	const (
		ms    = time.Millisecond
		s     = time.Second
		topic = `{"http":{"defaultHealthyRetryPolicy":{"numRetries":1}}}`
		own   = `{"healthyRetryPolicy":{"numRetries":2}}`
	)

	tests := []struct {
		name                string
		subscription, topic string
		want                []time.Duration
	}{
		{name: "no policy", want: []time.Duration{100 * ms, 200 * ms, 400 * ms}},
		{name: "subscription over topic", subscription: own, topic: topic, want: []time.Duration{100 * ms, 200 * ms}},
		{name: "topic default", subscription: `{}`, topic: topic, want: []time.Duration{100 * ms}},
		{
			name: "overrides disabled", subscription: own,
			topic: `{"http":{"defaultHealthyRetryPolicy":{"numRetries":1},"disableSubscriptionOverrides":true}}`,
			want:  []time.Duration{100 * ms},
		},
		{
			name: "phases",
			subscription: `{"healthyRetryPolicy":{"minDelayTarget":1,"maxDelayTarget":5,"numRetries":6,` +
				`"numNoDelayRetries":1,"numMinDelayRetries":1,"numMaxDelayRetries":1}}`,
			want: []time.Duration{0, s, s, 3 * s, 5 * s, 5 * s},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			policy := effectiveRetryPolicy(tt.subscription, tt.topic)

			var got []time.Duration

			for n := range policy.retries(httpDeliveryRetries) {
				got = append(got, policy.wait(n, policy.retries(httpDeliveryRetries), httpRetryBaseDelay))
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("waits = %v, want %v", got, tt.want)
			}
		})
	}
}

// Closing does not sit out a long wait for a retry.
func TestClose_CutsARetryWaitShort(t *testing.T) {
	store := newDrainStore(&delayedEndpoint{failures: 100})
	store.http.retryDelay = time.Minute

	synctest.Test(t, func(t *testing.T) {
		enqueueForDrain(store, nil)
		synctest.Wait()

		start := time.Now()

		if err := New(store).Close(); err != nil {
			t.Fatal(err)
		}

		if took := time.Since(start); took > httpPauseStep {
			t.Errorf("Close() took %s", took)
		}
	})
}
