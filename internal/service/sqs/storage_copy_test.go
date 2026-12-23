package sqs

import (
	"context"
	"strconv"
	"sync"
	"testing"
)

// What storage hands out is read without its lock, so it must not change under
// the reader when storage moves on. Run with -race, this also catches a shared
// map that only the timing of two receives would show.
func TestMemoryStorage_ConcurrentReceivesHandOutCopies(t *testing.T) {
	t.Parallel()

	const receivers, rounds = 8, 100

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()
	queueURL := mustCreateQueue(t, s, "copies", nil)
	attrs := map[string]MessageAttributeValue{"kind": {DataType: dataTypeString, StringValue: "order"}}

	for range 10 {
		sent, err := s.SendMessage(ctx, queueURL, "body", 0, attrs, "", "")
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		// A sender reads its result while others receive the message.
		go func() { _ = sent.Attributes["ApproximateReceiveCount"] }()
	}

	var wg sync.WaitGroup

	for range receivers {
		wg.Go(func() {
			for range rounds {
				msgs, err := s.ReceiveMessage(ctx, queueURL, 10, 0, new(0), WithVisibilityTimeout(new(0)))
				if err != nil {
					t.Errorf("ReceiveMessage: %v", err)

					return
				}

				for _, msg := range msgs {
					if _, err := strconv.Atoi(msg.Attributes["ApproximateReceiveCount"]); err != nil {
						t.Errorf("ApproximateReceiveCount: %v", err)
					}

					_, _ = msg.ReceiptHandle, len(msg.MessageAttributes)
				}
			}
		})
	}

	wg.Wait()
}

func TestMemoryStorage_HandedOutMessageKeepsItsReceive(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()
	queueURL := mustCreateQueue(t, s, "snapshot", nil)

	sent, err := s.SendMessage(ctx, queueURL, "body", 0, nil, "", "")
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	receive := func() *Message {
		msgs, err := s.ReceiveMessage(ctx, queueURL, 1, 0, new(0), WithVisibilityTimeout(new(0)))
		if err != nil || len(msgs) != 1 {
			t.Fatalf("ReceiveMessage: got %d messages, err=%v, want 1", len(msgs), err)
		}

		return msgs[0]
	}

	first := receive()
	handle := first.ReceiptHandle

	receive()

	if first.ReceiptHandle != handle || first.Attributes["ApproximateReceiveCount"] != "1" {
		t.Errorf("first result changed with the next receive: handle %q, count %s", first.ReceiptHandle, first.Attributes["ApproximateReceiveCount"])
	}

	if sent.ReceiptHandle != "" || sent.Attributes["ApproximateReceiveCount"] != "0" {
		t.Errorf("send result changed with a receive: handle %q, count %s", sent.ReceiptHandle, sent.Attributes["ApproximateReceiveCount"])
	}
}

func TestMemoryStorage_HandedOutQueueIsACopy(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	created, err := s.CreateQueue(ctx, "queue-copy", nil, map[string]string{"env": "test"})
	if err != nil {
		t.Fatalf("CreateQueue: %v", err)
	}

	recreated, err := s.CreateQueue(ctx, "queue-copy", nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue again: %v", err)
	}

	got, err := s.GetQueue(ctx, created.URL)
	if err != nil {
		t.Fatalf("GetQueue: %v", err)
	}

	if err := s.SetQueueAttributes(ctx, created.URL, map[string]string{queueAttrVisibilityTimeout: "5"}); err != nil {
		t.Fatalf("SetQueueAttributes: %v", err)
	}

	if err := s.TagQueue(ctx, created.URL, map[string]string{"env": "changed"}); err != nil {
		t.Fatalf("TagQueue: %v", err)
	}

	for name, queue := range map[string]*Queue{"CreateQueue": created, "CreateQueue again": recreated, "GetQueue": got} {
		if queue.VisibilityTimeout != defaultVisibilityTimeout || queue.Tags["env"] != "test" {
			t.Errorf("%s result changed with the queue: timeout %d, tags %v", name, queue.VisibilityTimeout, queue.Tags)
		}
	}
}
