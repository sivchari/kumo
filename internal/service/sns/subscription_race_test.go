package sns

import (
	"context"
	"strconv"
	"sync"
	"testing"
)

// discardingPublisher accepts every message. It holds no state, so it is safe
// to call from several goroutines.
type discardingPublisher struct{}

func (discardingPublisher) PublishToSQS(context.Context, string, string, string, string, map[string]MessageAttribute) error {
	return nil
}

// onlySubscriptionARN returns the ARN of the single subscription of a topic.
func onlySubscriptionARN(t *testing.T, store *MemoryStorage, topicARN string) string {
	t.Helper()

	subs, _, err := store.ListSubscriptionsByTopic(t.Context(), topicARN, "")
	if err != nil || len(subs) != 1 {
		t.Fatalf("ListSubscriptionsByTopic() = %v, %v, want one subscription", subs, err)
	}

	return subs[0].ARN
}

// TestSubscriptionAttributes_ConcurrentSetAndRead fails under -race when a
// reader shares the attribute map of a subscription with
// SetSubscriptionAttribute.
func TestSubscriptionAttributes_ConcurrentSetAndRead(t *testing.T) {
	t.Parallel()

	const rounds = 200

	store, topicARN := newTopicWithSQSSubscription(t, discardingPublisher{}, nil)
	subscriptionARN := onlySubscriptionARN(t, store, topicARN)

	if err := store.SetSubscriptionAttribute(t.Context(), subscriptionARN, "attr", "initial"); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		for i := range rounds {
			if err := store.SetSubscriptionAttribute(t.Context(), subscriptionARN, "attr"+strconv.Itoa(i%8), strconv.Itoa(i)); err != nil {
				t.Error(err)

				return
			}
		}
	})

	wg.Go(func() {
		for range rounds {
			sub, err := store.GetSubscription(t.Context(), subscriptionARN)
			if err != nil {
				t.Error(err)

				return
			}

			for name, value := range sub.SubscriptionAttributes {
				if name == "" || value == "" {
					t.Error("subscription attribute without a name or value")

					return
				}
			}

			sub.SubscriptionAttributes["mine"] = "changed by the reader"
		}
	})

	wg.Go(func() {
		for range rounds {
			if _, err := store.Publish(t.Context(), topicARN, "m", "", "", "", "", nil); err != nil {
				t.Error(err)

				return
			}
		}
	})

	wg.Wait()
}

func TestGetSubscription_SnapshotDoesNotAliasStoredAttributes(t *testing.T) {
	t.Parallel()

	store, topicARN := newTopicWithSQSSubscription(t, discardingPublisher{}, map[string]string{"FilterPolicy": "{}"})

	subscriptionARN := onlySubscriptionARN(t, store, topicARN)

	snapshot, err := store.GetSubscription(t.Context(), subscriptionARN)
	if err != nil {
		t.Fatal(err)
	}

	snapshot.SubscriptionAttributes["FilterPolicy"] = "changed"

	if err := store.SetSubscriptionAttribute(t.Context(), subscriptionARN, "RawMessageDelivery", testAttrValueTrue); err != nil {
		t.Fatal(err)
	}

	if _, set := snapshot.SubscriptionAttributes["RawMessageDelivery"]; set {
		t.Error("snapshot sees an attribute set after it was taken")
	}

	again, err := store.GetSubscription(t.Context(), subscriptionARN)
	if err != nil {
		t.Fatal(err)
	}

	if got := again.SubscriptionAttributes["FilterPolicy"]; got != "{}" {
		t.Errorf("stored FilterPolicy = %q, want it untouched by the caller", got)
	}
}
