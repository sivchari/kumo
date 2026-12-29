package sns

import (
	"testing"
	"testing/synctest"
	"time"
)

// Under the MessageGroup throughput scope an ID is unique within its group, and
// it is free again once the window has passed.
func TestPublishMessage_FIFODeduplicationScopeAndWindow(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		store := NewMemoryStorage("")

		topic, err := store.CreateTopic(ctx, "window.fifo", map[string]string{
			attrFifoTopic: attrValueTrue, attrFifoThroughputScope: fifoScopeMessageGroup,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}

		publish := func(group string) string {
			published, err := store.PublishMessage(ctx, topic.ARN, &PublishBatchEntry{
				Message: "m", MessageGroupID: group, MessageDeduplicationID: "d",
			})
			if err != nil {
				t.Fatal(err)
			}

			return published.MessageID
		}

		first := publish("a")

		if publish("b") == first {
			t.Error("another message group is a duplicate")
		}

		time.Sleep(deduplicationWindow - time.Second)

		if publish("a") != first {
			t.Error("not a duplicate within the window")
		}

		time.Sleep(time.Second)

		if publish("a") == first {
			t.Error("still a duplicate after the window")
		}
	})
}
