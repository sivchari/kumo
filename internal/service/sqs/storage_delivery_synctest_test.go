package sqs

import (
	"context"
	"errors"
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

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "redelivery.fifo", map[string]string{attrFifoQueue: attrValueTrue})
		sent := []string{"1", "2", "3"}

		mustSendFIFO(t, s, queueURL, sent...)

		// The first message becomes visible last.
		for i, msg := range mustReceiveBatch(t, s, queueURL, 30) {
			if err := s.ChangeMessageVisibility(context.Background(), queueURL, msg.ReceiptHandle, 15-5*i); err != nil {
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
}

// A receiver waiting on a queue that is deleted must not take over another queue
// created under the same name.
func TestMemoryStorage_LongPollEndsOnDeleteQueue(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "longpoll-delete", nil)
		results := startLongPoller(s, queueURL, 20)

		synctest.Wait()

		time.Sleep(3 * time.Second)

		if err := s.DeleteQueue(context.Background(), queueURL); err != nil {
			t.Fatalf("DeleteQueue: %v", err)
		}

		mustCreateQueue(t, s, "longpoll-delete", nil)

		res := <-results
		if !errors.Is(res.err, ErrQueueDoesNotExist) || res.elapsed != 3*time.Second {
			t.Fatalf("long poll: got %d messages, err=%v after %v, want %v after 3s", len(res.msgs), res.err, res.elapsed, ErrQueueDoesNotExist)
		}
	})
}

// A client that has gone away must not take a message into flight, also when it
// leaves after a send has already woken its long poll.
func TestMemoryStorage_CancelledReceiverTakesNoMessage(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "cancelled", nil)
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan error, 1)

		go func() {
			_, err := s.ReceiveMessage(ctx, queueURL, 1, 0, new(20))
			result <- err
		}()

		synctest.Wait()

		// Holding the lock keeps the woken receiver from looking at the queue
		// until its client is gone.
		s.mu.Lock()
		qd := s.Queues[queueURL]
		qd.enqueueLocked(buildMessage("body", time.Now(), 0, nil, "", "", ""))
		qd.broadcastLocked()
		cancel()
		s.mu.Unlock()

		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled ReceiveMessage: err = %v, want %v", err, context.Canceled)
		}

		got := mustReceive(t, s, queueURL, 0)
		if len(got) != 1 || got[0].ReceiveCount != 1 {
			t.Fatalf("next receive: got %d messages, want the message, received once", len(got))
		}
	})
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
