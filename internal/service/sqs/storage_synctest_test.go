package sqs

import (
	"context"
	"strconv"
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

func TestMemoryStorage_DelaySeconds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "delay", nil)

		const delaySeconds = 5

		sent, err := s.SendMessage(ctx, queueURL, "delayed", delaySeconds, nil, "", "")
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
			t.Fatalf("receive immediately: got %d messages, want 0", len(got))
		}

		time.Sleep((delaySeconds - 1) * time.Second)

		if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
			t.Fatalf("receive before delay elapsed: got %d messages, want 0", len(got))
		}

		time.Sleep(time.Second)

		got := mustReceive(t, s, queueURL, 0)
		if len(got) != 1 {
			t.Fatalf("receive after delay: got %d messages, want 1", len(got))
		}

		if got[0].MessageID != sent.MessageID {
			t.Fatalf("receive after delay: got message %s, want %s", got[0].MessageID, sent.MessageID)
		}
	})
}

func TestMemoryStorage_DelaySecondsQueueDefault(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "delay-default", map[string]string{"DelaySeconds": "3"})

		if _, err := s.SendMessage(ctx, queueURL, "delayed", 0, nil, "", ""); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
			t.Fatalf("receive immediately: got %d messages, want 0", len(got))
		}

		time.Sleep(4 * time.Second)

		if got := mustReceive(t, s, queueURL, 0); len(got) != 1 {
			t.Fatalf("receive after delay: got %d messages, want 1", len(got))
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

		qd := s.Queues[queueURL]
		if got := len(qd.Messages); got != 2 {
			t.Fatalf("queued messages = %d, want 2", got)
		}
	})
}

func TestMemoryStorage_FIFODeduplicationOutlivesDelete(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "dedup-delete.fifo", map[string]string{attrFifoQueue: attrValueTrue})

		const (
			groupID = "g"
			dedupID = "dedup-1"
		)

		first, err := s.SendMessage(ctx, queueURL, "payload", 0, nil, groupID, dedupID)
		if err != nil {
			t.Fatalf("first SendMessage: %v", err)
		}

		received := mustReceive(t, s, queueURL, 0)
		if len(received) != 1 {
			t.Fatalf("receive: got %d messages, want 1", len(received))
		}

		if err := s.DeleteMessage(ctx, queueURL, received[0].ReceiptHandle); err != nil {
			t.Fatalf("DeleteMessage: %v", err)
		}

		time.Sleep(5*time.Minute - time.Second)

		dup, err := s.SendMessage(ctx, queueURL, "payload", 0, nil, groupID, dedupID)
		if err != nil {
			t.Fatalf("duplicate SendMessage: %v", err)
		}

		if dup.MessageID != first.MessageID || dup.SequenceNumber != first.SequenceNumber {
			t.Fatalf("resend after delete: got %s/%s, want the original %s/%s", dup.MessageID, dup.SequenceNumber, first.MessageID, first.SequenceNumber)
		}

		if got := mustReceive(t, s, queueURL, 0); len(got) != 0 {
			t.Fatalf("receive after duplicate: got %d messages, want 0", len(got))
		}

		time.Sleep(2 * time.Second)

		fresh, err := s.SendMessage(ctx, queueURL, "payload", 0, nil, groupID, dedupID)
		if err != nil {
			t.Fatalf("resend after window: %v", err)
		}

		if fresh.MessageID == first.MessageID {
			t.Fatalf("resend after window: got deduplicated message %s, want a new one", fresh.MessageID)
		}
	})
}

func TestMemoryStorage_LongPollReturnsOnSend(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "longpoll-send", nil)

		const waitTimeSeconds = 20

		type result struct {
			msgs    []*Message
			err     error
			elapsed time.Duration
		}

		start := time.Now()
		done := make(chan result, 1)

		go func() {
			msgs, err := s.ReceiveMessage(ctx, queueURL, 1, 0, new(waitTimeSeconds))
			done <- result{msgs: msgs, err: err, elapsed: time.Since(start)}
		}()

		// Let the receiver block on the long-poll select before sending.
		synctest.Wait()

		const sendAfter = 3 * time.Second

		time.Sleep(sendAfter)

		sent, err := s.SendMessage(ctx, queueURL, "wake", 0, nil, "", "")
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		res := <-done
		if res.err != nil {
			t.Fatalf("ReceiveMessage: %v", res.err)
		}

		if len(res.msgs) != 1 || res.msgs[0].MessageID != sent.MessageID {
			t.Fatalf("long poll: got %d messages, want the sent message %s", len(res.msgs), sent.MessageID)
		}

		if res.elapsed != sendAfter {
			t.Fatalf("long poll returned after %v, want %v (immediately on send)", res.elapsed, sendAfter)
		}
	})
}

// longPollResult is what one ReceiveMessage goroutine reports back.
type longPollResult struct {
	msgs    []*Message
	err     error
	elapsed time.Duration
}

// startLongPollers launches n receivers (maxMessages=1, 20s wait) and returns
// the channel they report on. The caller should synctest.Wait afterwards so
// every receiver is durably blocked.
func startLongPollers(s *MemoryStorage, queueURL string, n int) <-chan longPollResult {
	const waitTimeSeconds = 20

	start := time.Now()
	results := make(chan longPollResult, n)

	for range n {
		go func() {
			msgs, err := s.ReceiveMessage(context.Background(), queueURL, 1, 0, new(waitTimeSeconds))
			results <- longPollResult{msgs: msgs, err: err, elapsed: time.Since(start)}
		}()
	}

	return results
}

func TestMemoryStorage_LongPollWakesEveryReceiver(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "longpoll-broadcast", nil)

		results := startLongPollers(s, queueURL, 2)

		// Both receivers are now blocked in the long-poll select.
		synctest.Wait()

		// Both parked receivers must return promptly, each with one distinct
		// message. A per-send signal satisfies this too; the broadcast is pinned
		// by TestMemoryStorage_NotifyReachesEveryCapturedWaiter and
		// TestMemoryStorage_LongPollDelayedSendReachesEveryReceiver.
		for _, body := range []string{"first", "second"} {
			if _, err := s.SendMessage(ctx, queueURL, body, 0, nil, "", ""); err != nil {
				t.Fatalf("SendMessage(%q): %v", body, err)
			}
		}

		synctest.Wait()

		if got := len(results); got != 2 {
			t.Fatalf("receivers returned after both sends: got %d, want 2", got)
		}

		seen := make(map[string]struct{}, 2)

		for range 2 {
			res := <-results
			if res.err != nil {
				t.Fatalf("ReceiveMessage: %v", res.err)
			}

			if len(res.msgs) != 1 {
				t.Fatalf("receiver got %d messages, want 1", len(res.msgs))
			}

			if res.elapsed >= time.Second {
				t.Fatalf("receiver returned after %v, want well under the 20s wait", res.elapsed)
			}

			seen[res.msgs[0].MessageID] = struct{}{}
		}

		if len(seen) != 2 {
			t.Fatalf("receivers got %d distinct messages, want 2", len(seen))
		}
	})
}

// startLongPoller launches one receiver (maxMessages=1) and returns the channel
// it reports on.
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

func TestMemoryStorage_LongPollKeepsWaitingAfterLostRace(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "longpoll-lost-race", nil)

		results := startLongPollers(s, queueURL, 2)

		synctest.Wait()

		// One message wakes both receivers; one of them takes it and the
		// other finds nothing deliverable. The loser must go back to waiting
		// on the fresh channel instead of returning empty or spinning on the
		// closed one (a spin would keep synctest.Wait from ever returning).
		first, err := s.SendMessage(ctx, queueURL, "first", 0, nil, "", "")
		if err != nil {
			t.Fatalf("SendMessage(first): %v", err)
		}

		synctest.Wait()

		if got := len(results); got != 1 {
			t.Fatalf("receivers returned after one send: got %d, want 1", got)
		}

		winner := <-results
		if winner.err != nil || len(winner.msgs) != 1 || winner.msgs[0].MessageID != first.MessageID {
			t.Fatalf("first receiver: msgs=%d err=%v, want the first message %s", len(winner.msgs), winner.err, first.MessageID)
		}

		// The loser stays blocked until the next message arrives.
		time.Sleep(5 * time.Second)

		if got := len(results); got != 0 {
			t.Fatalf("losing receiver returned early: got %d results, want 0", got)
		}

		second, err := s.SendMessage(ctx, queueURL, "second", 0, nil, "", "")
		if err != nil {
			t.Fatalf("SendMessage(second): %v", err)
		}

		synctest.Wait()

		if got := len(results); got != 1 {
			t.Fatalf("losing receiver after second send: got %d results, want 1", got)
		}

		loser := <-results
		if loser.err != nil || len(loser.msgs) != 1 || loser.msgs[0].MessageID != second.MessageID {
			t.Fatalf("second receiver: msgs=%d err=%v, want the second message %s", len(loser.msgs), loser.err, second.MessageID)
		}

		if loser.elapsed != 5*time.Second {
			t.Fatalf("second receiver returned after %v, want 5s (immediately on send)", loser.elapsed)
		}
	})
}

func TestMemoryStorage_LongPollTimesOutEmpty(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "longpoll-empty", nil)

		const waitTimeSeconds = 20

		start := time.Now()

		got := mustReceive(t, s, queueURL, waitTimeSeconds)
		if len(got) != 0 {
			t.Fatalf("long poll on empty queue: got %d messages, want 0", len(got))
		}

		if elapsed := time.Since(start); elapsed != waitTimeSeconds*time.Second {
			t.Fatalf("long poll returned after %v, want %v", elapsed, waitTimeSeconds*time.Second)
		}
	})
}

func TestMemoryStorage_GetQueueAttributes_DelayedMessageBecomesVisible(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "delayed-counts", nil)

		const delaySeconds = 5

		if _, err := s.SendMessage(ctx, queueURL, "later", delaySeconds, nil, "", ""); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		counts := func() (visible, delayed int) {
			t.Helper()

			attrs, err := s.GetQueueAttributes(ctx, queueURL, []string{
				"ApproximateNumberOfMessages",
				"ApproximateNumberOfMessagesDelayed",
			})
			if err != nil {
				t.Fatalf("GetQueueAttributes: %v", err)
			}

			visible, err = strconv.Atoi(attrs["ApproximateNumberOfMessages"])
			if err != nil {
				t.Fatalf("ApproximateNumberOfMessages = %q: %v", attrs["ApproximateNumberOfMessages"], err)
			}

			delayed, err = strconv.Atoi(attrs["ApproximateNumberOfMessagesDelayed"])
			if err != nil {
				t.Fatalf("ApproximateNumberOfMessagesDelayed = %q: %v", attrs["ApproximateNumberOfMessagesDelayed"], err)
			}

			return visible, delayed
		}

		if visible, delayed := counts(); visible != 0 || delayed != 1 {
			t.Fatalf("right after send: visible=%d delayed=%d, want 0 and 1", visible, delayed)
		}

		time.Sleep((delaySeconds - 1) * time.Second)

		if visible, delayed := counts(); visible != 0 || delayed != 1 {
			t.Fatalf("1s before the delay expires: visible=%d delayed=%d, want 0 and 1", visible, delayed)
		}

		// At exactly VisibleAt the message is no longer After(now), so it counts as visible.
		time.Sleep(1 * time.Second)

		if visible, delayed := counts(); visible != 1 || delayed != 0 {
			t.Fatalf("exactly at expiry: visible=%d delayed=%d, want 1 and 0", visible, delayed)
		}

		time.Sleep(1 * time.Second)

		if visible, delayed := counts(); visible != 1 || delayed != 0 {
			t.Fatalf("after expiry: visible=%d delayed=%d, want 1 and 0", visible, delayed)
		}
	})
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

func TestMemoryStorage_LongPollWakesOnDelayExpiry(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "longpoll-delay", nil)

		const delaySeconds = 5

		sent, err := s.SendMessage(context.Background(), queueURL, "delayed", delaySeconds, nil, "", "")
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		results := startLongPollers(s, queueURL, 1)

		res := mustReceiveResult(t, results)
		if len(res.msgs) != 1 || res.msgs[0].MessageID != sent.MessageID {
			t.Fatalf("long poll: got %d messages, want the delayed message %s", len(res.msgs), sent.MessageID)
		}

		if res.elapsed != delaySeconds*time.Second {
			t.Fatalf("long poll returned after %v, want %v", res.elapsed, delaySeconds*time.Second)
		}
	})
}

func TestMemoryStorage_LongPollWakesOnVisibilityTimeoutExpiry(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "longpoll-visibility", nil)

		const visibilityTimeout = 5

		if _, err := s.SendMessage(context.Background(), queueURL, "body", 0, nil, "", ""); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		first := mustReceiveWithVisibility(t, s, queueURL, visibilityTimeout)

		results := startLongPollers(s, queueURL, 1)

		res := mustReceiveResult(t, results)
		if len(res.msgs) != 1 || res.msgs[0].MessageID != first.MessageID {
			t.Fatalf("long poll: got %d messages, want the redelivered message %s", len(res.msgs), first.MessageID)
		}

		if res.elapsed != visibilityTimeout*time.Second {
			t.Fatalf("long poll returned after %v, want %v", res.elapsed, visibilityTimeout*time.Second)
		}
	})
}

func TestMemoryStorage_LongPollWakesOnChangeMessageVisibility(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		initialTimeout int
		changeAfter    time.Duration
		newTimeout     int
		wantElapsed    time.Duration
	}{
		{name: "zero", initialTimeout: 30, changeAfter: 3 * time.Second, newTimeout: 0, wantElapsed: 3 * time.Second},
		{name: "shorten", initialTimeout: 30, changeAfter: 3 * time.Second, newTimeout: 2, wantElapsed: 5 * time.Second},
		{name: "extend", initialTimeout: 5, changeAfter: 2 * time.Second, newTimeout: 10, wantElapsed: 12 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")
				queueURL := mustCreateQueue(t, s, "longpoll-change-visibility", nil)

				if _, err := s.SendMessage(context.Background(), queueURL, "body", 0, nil, "", ""); err != nil {
					t.Fatalf("SendMessage: %v", err)
				}

				first := mustReceiveWithVisibility(t, s, queueURL, tt.initialTimeout)

				results := startLongPollers(s, queueURL, 1)

				synctest.Wait()

				time.Sleep(tt.changeAfter)

				if err := s.ChangeMessageVisibility(context.Background(), queueURL, first.ReceiptHandle, tt.newTimeout); err != nil {
					t.Fatalf("ChangeMessageVisibility: %v", err)
				}

				res := mustReceiveResult(t, results)
				if len(res.msgs) != 1 || res.msgs[0].MessageID != first.MessageID {
					t.Fatalf("long poll: got %d messages, want the message %s", len(res.msgs), first.MessageID)
				}

				if res.elapsed != tt.wantElapsed {
					t.Fatalf("long poll returned after %v, want %v", res.elapsed, tt.wantElapsed)
				}
			})
		})
	}
}

func TestMemoryStorage_LongPollWakesOnFIFODelete(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "longpoll-fifo.fifo", map[string]string{attrFifoQueue: attrValueTrue})

		const groupID = "g"

		first, err := s.SendMessage(ctx, queueURL, "first", 0, nil, groupID, "dedup-1")
		if err != nil {
			t.Fatalf("SendMessage(first): %v", err)
		}

		second, err := s.SendMessage(ctx, queueURL, "second", 0, nil, groupID, "dedup-2")
		if err != nil {
			t.Fatalf("SendMessage(second): %v", err)
		}

		head := mustReceiveWithVisibility(t, s, queueURL, 30)
		if head.MessageID != first.MessageID {
			t.Fatalf("head message = %s, want %s", head.MessageID, first.MessageID)
		}

		results := startLongPollers(s, queueURL, 1)

		synctest.Wait()

		const deleteAfter = 3 * time.Second

		time.Sleep(deleteAfter)

		if err := s.DeleteMessage(ctx, queueURL, head.ReceiptHandle); err != nil {
			t.Fatalf("DeleteMessage: %v", err)
		}

		res := mustReceiveResult(t, results)
		if len(res.msgs) != 1 || res.msgs[0].MessageID != second.MessageID {
			t.Fatalf("long poll: got %d messages, want the second message %s", len(res.msgs), second.MessageID)
		}

		if res.elapsed != deleteAfter {
			t.Fatalf("long poll returned after %v, want %v (immediately on delete)", res.elapsed, deleteAfter)
		}
	})
}

func TestMemoryStorage_LongPollDelayedMessageWakesOneReceiver(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "longpoll-delay-two", nil)

		const delaySeconds = 5

		sent, err := s.SendMessage(context.Background(), queueURL, "delayed", delaySeconds, nil, "", "")
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		results := startLongPollers(s, queueURL, 2)

		winner := mustReceiveResult(t, results)
		if len(winner.msgs) != 1 || winner.msgs[0].MessageID != sent.MessageID {
			t.Fatalf("first receiver: got %d messages, want the delayed message %s", len(winner.msgs), sent.MessageID)
		}

		if winner.elapsed != delaySeconds*time.Second {
			t.Fatalf("first receiver returned after %v, want %v", winner.elapsed, delaySeconds*time.Second)
		}

		// A spinning loser would keep synctest.Wait from ever returning.
		synctest.Wait()

		if got := len(results); got != 0 {
			t.Fatalf("losing receiver returned early: got %d results, want 0", got)
		}

		loser := mustReceiveResult(t, results)
		if len(loser.msgs) != 0 {
			t.Fatalf("losing receiver got %d messages, want 0", len(loser.msgs))
		}

		if loser.elapsed != 20*time.Second {
			t.Fatalf("losing receiver returned after %v, want the full 20s wait", loser.elapsed)
		}
	})
}
