package sqs

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestMemoryStorage_FIFOGroupsKeepOrderThroughPartialDeletesAndReleases(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		ctx := context.Background()
		queueURL := mustCreateQueue(t, s, "groups.fifo", map[string]string{attrFifoQueue: attrValueTrue})

		for _, body := range []string{"a1", "b1", "a2", "b2", "a3", "b3"} {
			if _, err := s.SendMessage(ctx, queueURL, body, 0, nil, body[:1], body); err != nil {
				t.Fatalf("SendMessage(%q): %v", body, err)
			}
		}

		handles := map[string]string{}
		receive := func(want ...string) {
			t.Helper()

			msgs := mustReceiveBatch(t, s, queueURL, 30)
			for _, msg := range msgs {
				handles[msg.Body] = msg.ReceiptHandle
			}

			if got := messageBodies(msgs); !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
		remove := func(body string) {
			t.Helper()

			if err := s.DeleteMessage(ctx, queueURL, handles[body]); err != nil {
				t.Fatalf("DeleteMessage(%q): %v", body, err)
			}
		}
		release := func(bodies ...string) {
			t.Helper()

			for _, body := range bodies {
				if err := s.ChangeMessageVisibility(ctx, queueURL, handles[body], 0); err != nil {
					t.Fatalf("ChangeMessageVisibility(%q): %v", body, err)
				}
			}
		}

		receive("a1", "b1", "a2", "b2", "a3", "b3")

		remove("a2")
		release("a3", "a1")
		receive("a1", "a3")

		remove("b2")
		release("b3", "b1")
		receive("b1", "b3")

		time.Sleep(30 * time.Second)
		receive("a1", "b1", "a3", "b3")
	})
}

// A message is in flight only until its visibility window ends, whether or not
// a receive has run since.
func TestMemoryStorage_ExpiredMessageIsNotCountedInFlight(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "counts", nil)

		if _, err := s.SendMessage(context.Background(), queueURL, "counted", 0, nil, "", ""); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		mustReceiveWithVisibility(t, s, queueURL, 5)

		counts := func(wantVisible, wantNotVisible string) {
			t.Helper()

			got := allQueueAttributes(t, s, queueURL)
			visible, notVisible := got[queueAttrApproximateNumberOfMessages], got[queueAttrApproximateMessagesNotVisible]

			if visible != wantVisible || notVisible != wantNotVisible {
				t.Fatalf("visible %s and not visible %s, want %s and %s", visible, notVisible, wantVisible, wantNotVisible)
			}
		}

		counts("0", "1")
		time.Sleep(5 * time.Second)
		counts("1", "0")
	})
}

// Data persisted before messages were numbered has neither QueueOrder nor
// orderCounter, and lists an expired message apart from those still waiting.
func TestMemoryStorage_LoadsMessagesWithoutQueueOrder(t *testing.T) {
	t.Parallel()

	const (
		queueURL = "http://localhost:4566/000000000000/old.fifo"
		data     = `{"queues":{"` + queueURL + `":{
			"queue":{"Name":"old.fifo","URL":"` + queueURL + `","FifoQueue":true,"VisibilityTimeout":30},
			"messages":[
				{"MessageID":"2","Body":"2","Attributes":{},"MessageGroupID":"g","SentTimestamp":"1999-12-31T23:00:02Z","VisibleAt":"1999-12-31T23:00:02Z"},
				{"MessageID":"3","Body":"3","Attributes":{},"MessageGroupID":"g","SentTimestamp":"1999-12-31T23:00:03Z","VisibleAt":"1999-12-31T23:00:03Z"}
			],
			"inflight":{"h":{"MessageID":"1","Body":"1","Attributes":{},"MessageGroupID":"g","ReceiptHandle":"h","ReceiveCount":1,"SentTimestamp":"1999-12-31T23:00:01Z","VisibleAt":"1999-12-31T23:00:31Z"}},
			"sequenceCounter":3
		}}}`
	)

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		if err := json.Unmarshal([]byte(data), s); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}

		mustSendFIFO(t, s, queueURL, "4")

		want := []string{"1", "2", "3", "4"}
		for _, step := range []string{"after loading", "after they expire"} {
			if got := messageBodies(mustReceiveBatch(t, s, queueURL, 30)); !slices.Equal(got, want) {
				t.Fatalf("%s: got %v, want %v", step, got, want)
			}

			time.Sleep(30 * time.Second)
		}
	})
}
