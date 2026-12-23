package sqs

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

const testGroupID = "g"

// mustSendFIFO sends each body to one message group, the body doubling as the
// deduplication ID.
func mustSendFIFO(t *testing.T, s *MemoryStorage, queueURL string, bodies ...string) {
	t.Helper()

	for _, body := range bodies {
		if _, err := s.SendMessage(context.Background(), queueURL, body, 0, nil, testGroupID, body); err != nil {
			t.Fatalf("SendMessage(%q): %v", body, err)
		}
	}
}

// mustReceiveBatch receives up to ten messages without waiting.
func mustReceiveBatch(t *testing.T, s *MemoryStorage, queueURL string, visibilityTimeout int) []*Message {
	t.Helper()

	msgs, err := s.ReceiveMessage(context.Background(), queueURL, 10, visibilityTimeout, new(0))
	if err != nil {
		t.Fatalf("ReceiveMessage: %v", err)
	}

	return msgs
}

func messageBodies(msgs []*Message) []string {
	bodies := make([]string, len(msgs))
	for i, msg := range msgs {
		bodies[i] = msg.Body
	}

	return bodies
}

func TestMemoryStorage_FIFORedeliveryKeepsOrder(t *testing.T) {
	t.Parallel()

	sent := []string{"1", "2", "3"}

	tests := []struct {
		name string
		// timeouts are the visibility timeouts set on the received messages.
		timeouts []int
	}{
		{name: "expire together", timeouts: []int{5, 5, 5}},
		{name: "middle expires last", timeouts: []int{5, 10, 5}},
		{name: "first expires first", timeouts: []int{5, 10, 15}},
		{name: "first expires last", timeouts: []int{15, 10, 5}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				queueURL := mustCreateQueue(t, s, "redelivery.fifo", map[string]string{attrFifoQueue: attrValueTrue})

				mustSendFIFO(t, s, queueURL, sent...)

				for i, msg := range mustReceiveBatch(t, s, queueURL, 30) {
					if err := s.ChangeMessageVisibility(context.Background(), queueURL, msg.ReceiptHandle, tt.timeouts[i]); err != nil {
						t.Fatalf("ChangeMessageVisibility: %v", err)
					}
				}

				// Each receive in between requeues what has expired by then.
				for range 3 {
					time.Sleep(5 * time.Second)

					if got := messageBodies(mustReceiveBatch(t, s, queueURL, 1)); len(got) > 0 && !slices.IsSorted(got) {
						t.Fatalf("redelivered %v, want send order", got)
					}
				}

				time.Sleep(5 * time.Second)

				if got := messageBodies(mustReceiveBatch(t, s, queueURL, 30)); !slices.Equal(got, sent) {
					t.Fatalf("redelivered %v, want %v", got, sent)
				}
			})
		})
	}
}

func TestMemoryStorage_DeadLetterMovesKeepOrder(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		dlqURL := mustCreateQueue(t, s, "order-dlq.fifo", map[string]string{attrFifoQueue: attrValueTrue})
		queueURL := mustCreateQueue(t, s, "order-source.fifo", map[string]string{
			attrFifoQueue:          attrValueTrue,
			queueAttrRedrivePolicy: `{"deadLetterTargetArn":"` + queueARN("order-dlq.fifo") + `","maxReceiveCount":1}`,
		})
		sent := []string{"1", "2", "3", "4", "5"}

		mustSendFIFO(t, s, queueURL, sent...)
		mustReceiveBatch(t, s, queueURL, 5)
		time.Sleep(5 * time.Second)
		mustReceiveBatch(t, s, queueURL, 5)

		if got := messageBodies(mustReceiveBatch(t, s, dlqURL, 30)); !slices.Equal(got, sent) {
			t.Fatalf("dead letter queue delivered %v, want %v", got, sent)
		}
	})
}
