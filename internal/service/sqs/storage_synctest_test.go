package sqs

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// These tests run inside a synctest bubble so that delivery delays, the
// 5 minute FIFO dedup window and long polling are driven by virtual time
// rather than wall-clock sleeps.

func mustCreateQueue(t *testing.T, s *MemoryStorage, name string, attrs map[string]string) string {
	t.Helper()

	q, err := s.CreateQueue(context.Background(), name, attrs, nil)
	if err != nil {
		t.Fatalf("CreateQueue(%q): %v", name, err)
	}

	return q.URL
}

func mustReceive(t *testing.T, s *MemoryStorage, queueURL string, waitTimeSeconds int) []*Message {
	t.Helper()

	msgs, err := s.ReceiveMessage(context.Background(), queueURL, 1, 0, &waitTimeSeconds)
	if err != nil {
		t.Fatalf("ReceiveMessage: %v", err)
	}

	return msgs
}

func TestMemoryStorage_MessageRetention(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "retention", map[string]string{"MessageRetentionPeriod": "60"})

		for _, body := range []string{"in flight", "waiting"} {
			if _, err := s.SendMessage(ctx, queueURL, body, 0, nil, "", ""); err != nil {
				t.Fatalf("SendMessage: %v", err)
			}
		}

		mustReceiveWithVisibility(t, s, queueURL, 3600)
		time.Sleep(time.Minute)

		counts := []string{"ApproximateNumberOfMessages", "ApproximateNumberOfMessagesNotVisible"}

		attrs, err := s.GetQueueAttributes(ctx, queueURL, counts)
		if err != nil {
			t.Fatalf("GetQueueAttributes: %v", err)
		}

		for _, name := range counts {
			if attrs[name] != "0" {
				t.Errorf("%s = %s after the retention period, want 0", name, attrs[name])
			}
		}

		if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
			t.Errorf("received %q after the retention period, want nothing", got[0].Body)
		}
	})
}

// Dropping an expired message in flight unlocks its FIFO group, which a waiting
// receive has to hear of.
func TestMemoryStorage_RetentionWakesLongPoll(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "retention.fifo", map[string]string{attrFifoQueue: attrValueTrue, "MessageRetentionPeriod": "60"})

		send := func(body string) {
			if _, err := s.SendMessage(ctx, queueURL, body, 0, nil, "g", body); err != nil {
				t.Fatalf("SendMessage: %v", err)
			}
		}

		send("first")
		time.Sleep(30 * time.Second)
		send("second")
		mustReceiveWithVisibility(t, s, queueURL, 3600)
		time.Sleep(20 * time.Second)

		poll := startLongPoller(s, queueURL, 20)

		synctest.Wait()
		time.Sleep(10 * time.Second)

		// The first message is a minute old, and this look at the queue drops it.
		if _, err := s.GetQueueAttributes(ctx, queueURL, nil); err != nil {
			t.Fatalf("GetQueueAttributes: %v", err)
		}

		got := mustReceiveResult(t, poll)
		if len(got.msgs) != 1 || got.msgs[0].Body != "second" || got.elapsed != 10*time.Second {
			t.Fatalf("long poll: got %d messages after %v, want the second one after 10s", len(got.msgs), got.elapsed)
		}
	})
}

func TestMemoryStorage_MessageMoveTaskRate(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		deadURL := mustCreateQueue(t, s, "dead", nil)
		deadARN := queueARN("dead")
		mustCreateQueue(t, s, "source", map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + deadARN + `","maxReceiveCount":1}`})

		for range 3 {
			if _, err := s.SendMessage(ctx, deadURL, "body", 0, nil, "", ""); err != nil {
				t.Fatalf("SendMessage: %v", err)
			}
		}

		if _, err := s.StartMessageMoveTask(ctx, deadARN, queueARN("source"), new(2)); err != nil {
			t.Fatalf("StartMessageMoveTask: %v", err)
		}

		// Two messages a second: one is left after the first second.
		for _, want := range []struct {
			moved  int
			status string
		}{{2, moveTaskRunning}, {3, moveTaskCompleted}} {
			time.Sleep(time.Second)
			synctest.Wait()

			tasks, err := s.ListMessageMoveTasks(ctx, deadARN, 1)
			if err != nil {
				t.Fatalf("ListMessageMoveTasks: %v", err)
			}

			if tasks[0].Moved != want.moved || tasks[0].Status != want.status {
				t.Fatalf("task moved %d messages and is %s, want %d and %s", tasks[0].Moved, tasks[0].Status, want.moved, want.status)
			}
		}
	})
}

func TestMemoryStorage_FIFODeduplicationWindow(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "dedup.fifo", map[string]string{attrFifoQueue: attrValueTrue})

		const (
			groupID = "g"
			dedupID = "dedup-1"
		)

		first, err := s.SendMessage(ctx, queueURL, "payload", 0, nil, groupID, dedupID)
		if err != nil {
			t.Fatalf("first SendMessage: %v", err)
		}

		// Just inside the 5 minute window the resend must be deduplicated.
		time.Sleep(5*time.Minute - time.Second)

		dup, err := s.SendMessage(ctx, queueURL, "payload", 0, nil, groupID, dedupID)
		if err != nil {
			t.Fatalf("duplicate SendMessage: %v", err)
		}

		if dup.MessageID != first.MessageID {
			t.Fatalf("resend inside window: got message %s, want deduplicated %s", dup.MessageID, first.MessageID)
		}

		// Past the window the same dedup ID is accepted as a new message.
		time.Sleep(2 * time.Second)

		fresh, err := s.SendMessage(ctx, queueURL, "payload", 0, nil, groupID, dedupID)
		if err != nil {
			t.Fatalf("resend SendMessage: %v", err)
		}

		if fresh.MessageID == first.MessageID {
			t.Fatalf("resend after window: got deduplicated message %s, want a new one", fresh.MessageID)
		}
	})
}

// longPollResult is what one ReceiveMessage goroutine reports back.
type longPollResult struct {
	msgs    []*Message
	err     error
	elapsed time.Duration
}

// startLongPoller launches one receiver (maxMessages=1) and returns the channel
// it reports on. The caller should synctest.Wait afterwards so the receiver is
// durably blocked.
func startLongPoller(s *MemoryStorage, queueURL string, waitTimeSeconds int) <-chan longPollResult {
	start := time.Now()
	results := make(chan longPollResult, 1)

	go func() {
		msgs, err := s.ReceiveMessage(context.Background(), queueURL, 1, 0, new(waitTimeSeconds))
		results <- longPollResult{msgs: msgs, err: err, elapsed: time.Since(start)}
	}()

	return results
}

// A delayed send notifies once, yet every parked receiver has to arm a timer
// for it: the one that leaves before the delay runs out cannot take the message.
// Both parking orders run so that no waiter order can satisfy a single wake-up.
func TestMemoryStorage_LongPollDelayedSendReachesEveryReceiver(t *testing.T) {
	t.Parallel()

	const (
		delaySeconds = 5
		shortWait    = 3
		longWait     = 20
	)

	tests := []struct {
		name  string
		waits []int
	}{
		{name: "short wait parks first", waits: []int{shortWait, longWait}},
		{name: "long wait parks first", waits: []int{longWait, shortWait}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				ctx := context.Background()
				queueURL := mustCreateQueue(t, s, "longpoll-delayed-send", nil)

				results := make(map[int]<-chan longPollResult, len(tt.waits))
				for _, wait := range tt.waits {
					results[wait] = startLongPoller(s, queueURL, wait)

					synctest.Wait()
				}

				sent, err := s.SendMessage(ctx, queueURL, "delayed", delaySeconds, nil, "", "")
				if err != nil {
					t.Fatalf("SendMessage: %v", err)
				}

				short := mustReceiveResult(t, results[shortWait])
				if len(short.msgs) != 0 || short.elapsed != shortWait*time.Second {
					t.Fatalf("short poll: got %d messages after %v, want 0 after %ds", len(short.msgs), short.elapsed, shortWait)
				}

				long := mustReceiveResult(t, results[longWait])
				if len(long.msgs) != 1 || long.msgs[0].MessageID != sent.MessageID {
					t.Fatalf("long poll: got %d messages, want the delayed message %s", len(long.msgs), sent.MessageID)
				}

				if long.elapsed != delaySeconds*time.Second {
					t.Fatalf("long poll returned after %v, want %v", long.elapsed, delaySeconds*time.Second)
				}
			})
		})
	}
}

// mustReceiveWithVisibility receives one message without waiting, hiding it for
// visibilityTimeout seconds.
func mustReceiveWithVisibility(t *testing.T, s *MemoryStorage, queueURL string, visibilityTimeout int) *Message {
	t.Helper()

	msgs, err := s.ReceiveMessage(context.Background(), queueURL, 1, visibilityTimeout, new(0))
	if err != nil {
		t.Fatalf("ReceiveMessage: %v", err)
	}

	if len(msgs) != 1 {
		t.Fatalf("ReceiveMessage: got %d messages, want 1", len(msgs))
	}

	return msgs[0]
}

// mustReceiveResult reads one long poller result and fails on a receive error.
func mustReceiveResult(t *testing.T, results <-chan longPollResult) longPollResult {
	t.Helper()

	res := <-results
	if res.err != nil {
		t.Fatalf("ReceiveMessage: %v", res.err)
	}

	return res
}

// A waiting receiver follows the new deadline of a message in flight.
func TestMemoryStorage_LongPollWakesOnChangeMessageVisibility(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "longpoll-change-visibility", nil)

		mustSend(t, s, queueURL)

		first := mustReceiveWithVisibility(t, s, queueURL, 30)
		results := startLongPoller(s, queueURL, 20)

		synctest.Wait()

		time.Sleep(3 * time.Second)

		if err := s.ChangeMessageVisibility(context.Background(), queueURL, first.ReceiptHandle, 2); err != nil {
			t.Fatalf("ChangeMessageVisibility: %v", err)
		}

		res := mustReceiveResult(t, results)
		if len(res.msgs) != 1 || res.elapsed != 5*time.Second {
			t.Fatalf("long poll: got %d messages after %v, want 1 after 5s", len(res.msgs), res.elapsed)
		}
	})
}

// A message in flight holds back the rest of its group until it is deleted, and
// the delete wakes whoever waits for them.
func TestMemoryStorage_LongPollWakesOnFIFODelete(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "longpoll-fifo.fifo", map[string]string{attrFifoQueue: attrValueTrue})

		mustSendFIFO(t, s, queueURL, "first", "second")

		head := mustReceiveWithVisibility(t, s, queueURL, 30)
		results := startLongPoller(s, queueURL, 20)

		synctest.Wait()

		const deleteAfter = 3 * time.Second

		time.Sleep(deleteAfter)

		if err := s.DeleteMessage(context.Background(), queueURL, head.ReceiptHandle); err != nil {
			t.Fatalf("DeleteMessage: %v", err)
		}

		res := mustReceiveResult(t, results)
		if len(res.msgs) != 1 || res.msgs[0].Body != "second" || res.elapsed != deleteAfter {
			t.Fatalf("long poll: got %v after %v, want [second] after %v", messageBodies(res.msgs), res.elapsed, deleteAfter)
		}
	})
}
