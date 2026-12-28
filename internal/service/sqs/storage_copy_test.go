package sqs

import (
	"context"
	"testing"
)

// What storage hands out is read without its lock, so it must not change under
// the reader when storage moves on.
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

	created, err := s.CreateQueue(ctx, "queue-copy", nil, map[string]string{testTagKey: testTagValue})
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

	if err := s.TagQueue(ctx, created.URL, map[string]string{testTagKey: "changed"}); err != nil {
		t.Fatalf("TagQueue: %v", err)
	}

	for name, queue := range map[string]*Queue{"CreateQueue": created, "CreateQueue again": recreated, "GetQueue": got} {
		if queue.VisibilityTimeout != defaultVisibilityTimeout || queue.Tags[testTagKey] != testTagValue {
			t.Errorf("%s result changed with the queue: timeout %d, tags %v", name, queue.VisibilityTimeout, queue.Tags)
		}
	}
}
