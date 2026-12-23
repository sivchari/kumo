package sqs

import (
	"context"
	"errors"
	"fmt"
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

func TestMemoryStorage_MessageTimerOverridesQueueDelay(t *testing.T) {
	t.Parallel()

	const queueDelay = 30

	tests := []struct {
		name      string
		timer     *int
		wantAfter time.Duration
	}{
		{name: "none", wantAfter: queueDelay * time.Second},
		{name: "explicit zero", timer: new(0)},
		{name: "shorter", timer: new(5), wantAfter: 5 * time.Second},
		{name: "longer", timer: new(60), wantAfter: 60 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				queueURL := mustCreateQueue(t, s, "timer", map[string]string{queueAttrDelaySeconds: "30"})

				if _, err := s.SendMessage(context.Background(), queueURL, "body", 0, nil, "", "", WithMessageTimer(tt.timer)); err != nil {
					t.Fatalf("SendMessage: %v", err)
				}

				if tt.wantAfter > 0 {
					time.Sleep(tt.wantAfter - time.Second)

					if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
						t.Fatalf("received %d messages before the delay ran out, want 0", len(got))
					}

					time.Sleep(time.Second)
				}

				if got := mustReceive(t, s, queueURL, 0); len(got) != 1 {
					t.Fatalf("received %d messages after %v, want 1", len(got), tt.wantAfter)
				}
			})
		})
	}
}

func TestMemoryStorage_ReceiveVisibilityTimeout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		timeout     *int
		hiddenAfter time.Duration
	}{
		{name: "none", hiddenAfter: 30 * time.Second},
		{name: "explicit zero", timeout: new(0)},
		{name: "requested", timeout: new(5), hiddenAfter: 5 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				ctx := context.Background()
				queueURL := mustCreateQueue(t, s, "receive-timeout", nil)

				if _, err := s.SendMessage(ctx, queueURL, "body", 0, nil, "", ""); err != nil {
					t.Fatalf("SendMessage: %v", err)
				}

				first, err := s.ReceiveMessage(ctx, queueURL, 1, 0, new(0), WithVisibilityTimeout(tt.timeout))
				if err != nil || len(first) != 1 {
					t.Fatalf("ReceiveMessage: got %d messages, err=%v, want 1", len(first), err)
				}

				if tt.hiddenAfter > 0 {
					time.Sleep(tt.hiddenAfter - time.Second)

					if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
						t.Fatalf("received %d messages inside the visibility timeout, want 0", len(got))
					}

					time.Sleep(time.Second)
				}

				if got := mustReceive(t, s, queueURL, 0); len(got) != 1 {
					t.Fatalf("received %d messages after %v, want 1", len(got), tt.hiddenAfter)
				}
			})
		})
	}
}

func TestMemoryStorage_MessageTimerRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		seconds int
		refused bool
	}{
		{name: "negative", seconds: -1, refused: true},
		{name: "minimum", seconds: 0},
		{name: "maximum", seconds: 900},
		{name: "over maximum", seconds: 901, refused: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage("http://localhost:4566")
			queueURL := mustCreateQueue(t, s, "timer-range", nil)

			_, err := s.SendMessage(context.Background(), queueURL, "body", 0, nil, "", "", WithMessageTimer(&tt.seconds))

			var qErr *QueueError
			if refused := errors.As(err, &qErr) && qErr.Code == errCodeInvalidParameterValue; refused != tt.refused {
				t.Fatalf("SendMessage with DelaySeconds %d: err = %v, want refused = %t", tt.seconds, err, tt.refused)
			}
		})
	}
}

func TestMemoryStorage_FIFOMessageTimer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "timer.fifo", map[string]string{
			attrFifoQueue:         attrValueTrue,
			queueAttrDelaySeconds: "30",
		})

		_, err := s.SendMessage(ctx, queueURL, "refused", 0, nil, testGroupID, "dedup", WithMessageTimer(new(5)))

		var qErr *QueueError
		if !errors.As(err, &qErr) || qErr.Code != errCodeInvalidParameterValue {
			t.Fatalf("SendMessage with a message timer: err = %v, want %s", err, errCodeInvalidParameterValue)
		}

		// The refused send must leave its deduplication ID unused, and a timer
		// of 0 must leave the queue's delay in force.
		sent, err := s.SendMessage(ctx, queueURL, "accepted", 0, nil, testGroupID, "dedup", WithMessageTimer(new(0)))
		if err != nil {
			t.Fatalf("SendMessage with a timer of 0: %v", err)
		}

		time.Sleep(29 * time.Second)

		if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
			t.Fatalf("received %d messages inside the queue delay, want 0", len(got))
		}

		time.Sleep(time.Second)

		if got := mustReceive(t, s, queueURL, 0); len(got) != 1 || got[0].MessageID != sent.MessageID {
			t.Fatalf("received %d messages after the queue delay, want message %s", len(got), sent.MessageID)
		}
	})
}

func TestMemoryStorage_LongPollEndsOnDeleteQueue(t *testing.T) {
	t.Parallel()

	for _, recreate := range []bool{false, true} {
		t.Run(fmt.Sprintf("recreate=%t", recreate), func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				queueURL := mustCreateQueue(t, s, "longpoll-delete", nil)

				results := startLongPollers(s, queueURL, 1)

				synctest.Wait()

				time.Sleep(3 * time.Second)

				if err := s.DeleteQueue(context.Background(), queueURL); err != nil {
					t.Fatalf("DeleteQueue: %v", err)
				}

				if recreate {
					mustCreateQueue(t, s, "longpoll-delete", nil)
				}

				res := <-results
				if !errors.Is(res.err, ErrQueueDoesNotExist) || res.elapsed != 3*time.Second {
					t.Fatalf("long poll: got %d messages, err=%v after %v, want %v after 3s", len(res.msgs), res.err, res.elapsed, ErrQueueDoesNotExist)
				}
			})
		})
	}
}

// A receiver that wakes only after its queue was replaced must not take over the
// new one.
func TestMemoryStorage_LongPollDoesNotMoveToRecreatedQueue(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()
	queueURL := mustCreateQueue(t, s, "replaced", nil)

	var polled *QueueData

	if _, _, _, err := s.receiveMessagesLocked(queueURL, 1, 0, pollingQueue(&polled)); err != nil {
		t.Fatalf("receiveMessagesLocked: %v", err)
	}

	if err := s.DeleteQueue(ctx, queueURL); err != nil {
		t.Fatalf("DeleteQueue: %v", err)
	}

	mustCreateQueue(t, s, "replaced", nil)

	if _, err := s.SendMessage(ctx, queueURL, "for the new queue", 0, nil, "", ""); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	msgs, _, _, err := s.receiveMessagesLocked(queueURL, 1, 0, pollingQueue(&polled))
	if !errors.Is(err, ErrQueueDoesNotExist) {
		t.Fatalf("receiveMessagesLocked: got %d messages, err=%v, want %v", len(msgs), err, ErrQueueDoesNotExist)
	}
}

// The queue delay is retroactive on a FIFO queue and not on a standard one.
func TestMemoryStorage_ChangedQueueDelay(t *testing.T) {
	t.Parallel()

	const changedAfter = 10 * time.Second

	tests := []struct {
		name          string
		fifo          bool
		delay         string
		newDelay      string
		wantVisibleAt time.Duration
	}{
		{name: "fifo shortened", fifo: true, delay: "30", newDelay: "15", wantVisibleAt: 15 * time.Second},
		{name: "fifo shortened past", fifo: true, delay: "30", newDelay: "0", wantVisibleAt: changedAfter},
		{name: "fifo extended", fifo: true, delay: "30", newDelay: "60", wantVisibleAt: 60 * time.Second},
		{name: "standard shortened", delay: "30", newDelay: "0", wantVisibleAt: 30 * time.Second},
		{name: "standard extended", delay: "30", newDelay: "60", wantVisibleAt: 30 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				ctx := context.Background()
				name, attrs, groupID := "redelay", map[string]string{queueAttrDelaySeconds: tt.delay}, ""

				if tt.fifo {
					name, groupID = name+fifoQueueNameSuffix, testGroupID
					attrs[attrFifoQueue] = attrValueTrue
				}

				queueURL := mustCreateQueue(t, s, name, attrs)
				start := time.Now()

				if _, err := s.SendMessage(ctx, queueURL, "body", 0, nil, groupID, groupID); err != nil {
					t.Fatalf("SendMessage: %v", err)
				}

				time.Sleep(changedAfter)

				if err := s.SetQueueAttributes(ctx, queueURL, map[string]string{queueAttrDelaySeconds: tt.newDelay}); err != nil {
					t.Fatalf("SetQueueAttributes: %v", err)
				}

				for len(mustReceive(t, s, queueURL, 0)) == 0 {
					time.Sleep(time.Second)
				}

				if got := time.Since(start); got != tt.wantVisibleAt {
					t.Fatalf("message visible after %v, want %v", got, tt.wantVisibleAt)
				}
			})
		})
	}
}

func TestMemoryStorage_LongPollWakesOnFIFODelayChange(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "redelay-poll.fifo", map[string]string{
			attrFifoQueue:         attrValueTrue,
			queueAttrDelaySeconds: "900",
		})

		mustSendFIFO(t, s, queueURL, "body")

		results := startLongPollers(s, queueURL, 1)

		synctest.Wait()

		time.Sleep(3 * time.Second)

		if err := s.SetQueueAttributes(context.Background(), queueURL, map[string]string{queueAttrDelaySeconds: "0"}); err != nil {
			t.Fatalf("SetQueueAttributes: %v", err)
		}

		res := mustReceiveResult(t, results)
		if len(res.msgs) != 1 || res.elapsed != 3*time.Second {
			t.Fatalf("long poll: got %d messages after %v, want 1 after 3s", len(res.msgs), res.elapsed)
		}
	})
}

// A client that has gone away must not take a message into flight, also when it
// leaves after a send has already woken its long poll.
func TestMemoryStorage_CancelledReceiverTakesNoMessage(t *testing.T) {
	t.Parallel()

	for _, woken := range []bool{false, true} {
		t.Run(fmt.Sprintf("woken=%t", woken), func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				queueURL := mustCreateQueue(t, s, "cancelled", nil)
				ctx, cancel := context.WithCancel(context.Background())
				result := make(chan error, 1)
				receive := func() {
					_, err := s.ReceiveMessage(ctx, queueURL, 1, 0, new(20))
					result <- err
				}

				if woken {
					go receive()

					synctest.Wait()
				}

				// Holding the lock keeps a woken receiver from looking at the
				// queue until its client is gone.
				s.mu.Lock()
				qd := s.Queues[queueURL]
				qd.enqueueLocked(buildMessage("body", time.Now(), 0, nil, "", "", ""))
				qd.broadcastLocked()
				cancel()
				s.mu.Unlock()

				if !woken {
					receive()
				}

				if err := <-result; !errors.Is(err, context.Canceled) {
					t.Fatalf("cancelled ReceiveMessage: err = %v, want %v", err, context.Canceled)
				}

				got := mustReceive(t, s, queueURL, 0)
				if len(got) != 1 || got[0].ReceiveCount != 1 {
					t.Fatalf("next receive: got %d messages, want the message, received once", len(got))
				}
			})
		})
	}
}

// A RedrivePolicy outlives its dead letter queue. Messages past
// maxReceiveCount then have nowhere to go and must stay receivable.
func TestMemoryStorage_MissingDeadLetterQueueKeepsMessage(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		dlqURL := mustCreateQueue(t, s, "gone-dlq", nil)
		policy := map[string]string{queueAttrRedrivePolicy: `{"deadLetterTargetArn":"` + queueARN("gone-dlq") + `","maxReceiveCount":1}`}
		queueURL := mustCreateQueue(t, s, "gone-source", policy)

		if err := s.DeleteQueue(ctx, dlqURL); err != nil {
			t.Fatalf("DeleteQueue: %v", err)
		}

		sent, err := s.SendMessage(ctx, queueURL, "kept", 0, nil, "", "")
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		for receive := range 3 {
			got := mustReceiveWithVisibility(t, s, queueURL, 5)
			if got.MessageID != sent.MessageID {
				t.Fatalf("receive %d: got message %s, want %s", receive, got.MessageID, sent.MessageID)
			}

			time.Sleep(5 * time.Second)
		}

		// Once the dead letter queue exists again the redrive resumes.
		dlqURL = mustCreateQueue(t, s, "gone-dlq", nil)

		if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
			t.Fatalf("source queue delivered %d messages, want 0", len(got))
		}

		if got := mustReceive(t, s, dlqURL, 0); len(got) != 1 || got[0].MessageID != sent.MessageID {
			t.Fatalf("dead letter queue delivered %d messages, want message %s", len(got), sent.MessageID)
		}
	})
}

// A FIFO dead letter queue restarts a message's enqueue time, which is what a
// new delay on that queue counts from.
func TestMemoryStorage_FIFODeadLetterDelayCountsFromTheMove(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		dlqURL := mustCreateQueue(t, s, "moved-dlq.fifo", map[string]string{attrFifoQueue: attrValueTrue})
		queueURL := mustCreateQueue(t, s, "moved-source.fifo", map[string]string{
			attrFifoQueue:          attrValueTrue,
			queueAttrRedrivePolicy: `{"deadLetterTargetArn":"` + queueARN("moved-dlq.fifo") + `","maxReceiveCount":1}`,
		})

		mustSendFIFO(t, s, queueURL, "moved")
		mustReceiveBatch(t, s, queueURL, 5)
		time.Sleep(100 * time.Second)
		mustReceiveBatch(t, s, queueURL, 5)
		time.Sleep(10 * time.Second)

		if err := s.SetQueueAttributes(context.Background(), dlqURL, map[string]string{queueAttrDelaySeconds: "60"}); err != nil {
			t.Fatalf("SetQueueAttributes: %v", err)
		}

		time.Sleep(49 * time.Second)

		if got := messageBodies(mustReceiveBatch(t, s, dlqURL, 30)); len(got) != 0 {
			t.Fatalf("delivered %v 59s after the move, want nothing", got)
		}

		time.Sleep(time.Second)

		if got := messageBodies(mustReceiveBatch(t, s, dlqURL, 30)); !slices.Equal(got, []string{"moved"}) {
			t.Fatalf("got %v 60s after the move, want [moved]", got)
		}
	})
}

// A queue may name itself as its dead letter queue, and a receive then moves
// messages into the list it is reading.
func TestMemoryStorage_SelfDeadLetterQueueKeepsMessages(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "self-dlq", nil)

		for _, body := range []string{"a", "b"} {
			if _, err := s.SendMessage(ctx, queueURL, body, 0, nil, "", ""); err != nil {
				t.Fatalf("SendMessage: %v", err)
			}
		}

		// Both are received once; then "a" is taken again and "b" waits in the
		// queue with that receive behind it.
		mustReceiveBatch(t, s, queueURL, 5)
		time.Sleep(5 * time.Second)
		mustReceiveWithVisibility(t, s, queueURL, 30)

		policy := `{"deadLetterTargetArn":"` + queueARN("self-dlq") + `","maxReceiveCount":1}`
		if err := s.SetQueueAttributes(ctx, queueURL, map[string]string{queueAttrRedrivePolicy: policy}); err != nil {
			t.Fatalf("SetQueueAttributes: %v", err)
		}

		if _, err := s.SendMessage(ctx, queueURL, "c", 0, nil, "", ""); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		// This receive moves "b" and goes on to deliver "c".
		if got := messageBodies(mustReceiveBatch(t, s, queueURL, 30)); !slices.Equal(got, []string{"c"}) {
			t.Fatalf("got %v, want [c]", got)
		}

		moved := mustReceiveBatch(t, s, queueURL, 30)
		if got := messageBodies(moved); !slices.Equal(got, []string{"b"}) {
			t.Fatalf("after the move got %v, want [b]", got)
		}

		if count := moved[0].Attributes["ApproximateReceiveCount"]; count != "1" {
			t.Errorf("ApproximateReceiveCount = %s after the move, want 1", count)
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
