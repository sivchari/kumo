package sqs

import (
	"testing"
	"testing/synctest"
	"time"
)

// bubbleReceives are receives that run at once, inside a synctest bubble.
type bubbleReceives struct {
	name string
	// waits are their WaitTimeSeconds.
	waits []int
	// sendAfter is when a message is sent, zero for never.
	sendAfter time.Duration
	// took is when each receive returns, and got with how many messages.
	took []time.Duration
	got  []int
}

// The storage of kumo lives as long as the process, so what a receive inside a
// testing/synctest bubble leaves in it has to work outside of that bubble too.
// Each case also sends after the bubble, to the same queue.
func TestReceiveMessage_OutlivesABubble(t *testing.T) {
	t.Parallel()

	tests := []bubbleReceives{
		{name: "a short poll", waits: []int{0}, took: []time.Duration{0}, got: []int{0}},
		{name: "a long poll that times out", waits: []int{1}, took: []time.Duration{time.Second}, got: []int{0}},
		{
			name: "a long poll woken by a send", waits: []int{20}, sendAfter: time.Second,
			took: []time.Duration{time.Second}, got: []int{1},
		},
		{
			name: "a long poll still woken after another left", waits: []int{1, 20}, sendAfter: 5 * time.Second,
			took: []time.Duration{time.Second, 5 * time.Second}, got: []int{0, 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage("http://sqs.test")
			queueURL := mustCreateQueue(t, s, "outlives", nil)

			synctest.Test(t, func(t *testing.T) { tt.run(t, s, queueURL) })
			mustSend(t, s, queueURL)
		})
	}
}

func (tt *bubbleReceives) run(t *testing.T, s *MemoryStorage, queueURL string) {
	t.Helper()

	start := time.Now()
	done := make(chan struct{})

	for i, wait := range tt.waits {
		go func() {
			defer func() { done <- struct{}{} }()

			msgs, err := s.ReceiveMessage(t.Context(), queueURL, 1, 30, &wait)
			if took := time.Since(start); err != nil || len(msgs) != tt.got[i] || took != tt.took[i] {
				t.Errorf("ReceiveMessage(wait %ds) = %d messages, %v after %s, want %d after %s",
					wait, len(msgs), err, took, tt.got[i], tt.took[i])
			}
		}()
	}

	if tt.sendAfter > 0 {
		time.Sleep(tt.sendAfter)
		mustSend(t, s, queueURL)
	}

	for range tt.waits {
		<-done
	}
}

func mustSend(t *testing.T, s *MemoryStorage, queueURL string) {
	t.Helper()

	if _, err := s.SendMessage(t.Context(), queueURL, "body", 0, nil, "", ""); err != nil {
		t.Errorf("SendMessage() error = %v", err)
	}
}
