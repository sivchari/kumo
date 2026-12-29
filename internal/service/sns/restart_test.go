package sns

import (
	"encoding/hex"
	"maps"
	"net/http"
	"slices"
	"testing"
)

// restartStore closes store as the server does and returns a storage loaded
// from what it left in dir.
func restartStore(t *testing.T, store *MemoryStorage, dir string) *MemoryStorage {
	t.Helper()

	// The server closes the service, not its storage.
	if err := New(store).Close(); err != nil {
		t.Fatal(err)
	}

	restored := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = restored.Close() })

	return restored
}

func TestMemoryStorage_TopicsSurviveRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))
	tags := []Tag{{Key: "team", Value: "payments"}}

	topic, err := store.CreateTopic(ctx, "restart.fifo", map[string]string{attrFifoTopic: attrValueTrue, attrDisplayName: "Orders"}, tags)
	if err != nil {
		t.Fatal(err)
	}

	message := &PublishBatchEntry{Message: "m", MessageGroupID: "g", MessageDeduplicationID: "d"}

	before, err := store.PublishMessage(ctx, topic.ARN, message)
	if err != nil {
		t.Fatal(err)
	}

	restored := restartStore(t, store, dir)

	got, err := restored.GetTopic(ctx, topic.ARN)
	if err != nil {
		t.Fatalf("GetTopic: %v", err)
	}

	if got.DisplayName != "Orders" || got.Attributes[attrFifoTopic] != attrValueTrue {
		t.Errorf("topic = %q, %v", got.DisplayName, got.Attributes)
	}

	if gotTags, err := restored.ListTagsForResource(ctx, topic.ARN); err != nil || !slices.Equal(gotTags, tags) {
		t.Errorf("tags = %v, %v, want %v", gotTags, err, tags)
	}

	// The deduplication window outlives the process.
	if again, err := restored.PublishMessage(ctx, topic.ARN, message); err != nil || *again != *before {
		t.Errorf("duplicate = %+v, %v, want %+v", again, err, before)
	}

	message.MessageDeduplicationID = "d2"

	after, err := restored.PublishMessage(ctx, topic.ARN, message)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}

	if after.SequenceNumber <= before.SequenceNumber {
		t.Errorf("SequenceNumber = %s after %s, want a later one", after.SequenceNumber, before.SequenceNumber)
	}
}

func TestMemoryStorage_SubscriptionsSurviveRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))
	raw := map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue}

	topic, err := store.CreateTopic(ctx, "restart", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	kept, err := store.Subscribe(ctx, topic.ARN, protocolSQS, "arn:aws:sqs:us-east-1:000000000000:kept", raw)
	if err != nil {
		t.Fatal(err)
	}

	removed, err := store.Subscribe(ctx, topic.ARN, protocolHTTP, "http://subscriber.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}

	token := hex.EncodeToString([]byte(removed.ARN))
	if _, err := store.ConfirmSubscription(ctx, topic.ARN, token, false); err != nil {
		t.Fatal(err)
	}

	// The link removes it and keeps it for a ConfirmSubscription to restore.
	if err := store.UnsubscribeByLink(ctx, removed.ARN); err != nil {
		t.Fatal(err)
	}

	restored := restartStore(t, store, dir)

	if sub, err := restored.GetSubscription(ctx, kept.ARN); err != nil || !maps.Equal(sub.SubscriptionAttributes, raw) {
		t.Errorf("subscription = %+v, %v, want the attributes %v", sub, err, raw)
	}

	if _, err := restored.ConfirmSubscription(ctx, topic.ARN, token, false); err != nil {
		t.Errorf("restoring the unsubscribed subscription: %v", err)
	}

	if subs, _, err := restored.ListSubscriptionsByTopic(ctx, topic.ARN, ""); err != nil || len(subs) != 2 {
		t.Errorf("subscriptions = %d, %v, want 2", len(subs), err)
	}
}

func TestUnmarshalJSON_DeliveryFollowsChangesAfterRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	endpoint, posts := newRecordingEndpoint(t, func(int) int { return http.StatusOK })
	store := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	topic, err := store.CreateTopic(ctx, "restart", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sub, err := store.Subscribe(ctx, topic.ARN, protocolHTTP, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}

	nextPost(t, posts)

	restored := restartStore(t, store, dir)

	if _, err := restored.ConfirmSubscription(ctx, topic.ARN, confirmationToken(sub.ARN), false); err != nil {
		t.Fatal(err)
	}

	if err := restored.SetSubscriptionAttribute(ctx, sub.ARN, subscriptionAttrRawMessageDelivery, attrValueTrue); err != nil {
		t.Fatal(err)
	}

	publishHTTP(t, restored, topic.ARN, "after")

	if got := nextPost(t, posts); got != "after" {
		t.Errorf("delivered %q, want the raw message", got)
	}
}

// A snapshot can list a subscription under its topic or by its ARN only.
func TestUnmarshalJSON_LoadsUnpairedSubscriptions(t *testing.T) {
	t.Parallel()

	const (
		topicARN = "arn:aws:sns:us-east-1:000000000000:t"
		sub      = `{"arn:aws:sns:us-east-1:000000000000:t:s":{"ARN":"arn:aws:sns:us-east-1:000000000000:t:s","TopicARN":"` + topicARN + `"}}`
	)

	tests := map[string]string{
		"under the topic only": `{"topics":{"` + topicARN + `":{"ARN":"` + topicARN + `","Subscriptions":` + sub + `}}}`,
		"by ARN only":          `{"topics":{"` + topicARN + `":{"ARN":"` + topicARN + `"}},"subscriptions":` + sub + `}`,
	}

	for name, snapshot := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")
			if err := store.UnmarshalJSON([]byte(snapshot)); err != nil {
				t.Fatal(err)
			}

			all, _, allErr := store.ListSubscriptions(t.Context(), "")
			ofTopic, _, topicErr := store.ListSubscriptionsByTopic(t.Context(), topicARN, "")

			if allErr != nil || topicErr != nil || len(all) != 1 || len(ofTopic) != 1 {
				t.Errorf("subscriptions = %d (%v), of the topic = %d (%v), want 1 and 1", len(all), allErr, len(ofTopic), topicErr)
			}
		})
	}
}

func TestMemoryStorage_PlatformEndpointsSurviveRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	app, err := store.CreatePlatformApplication(ctx, "app", platformGCM, map[string]string{attrPlatformCredential: "secret"})
	if err != nil {
		t.Fatal(err)
	}

	endpoint, err := store.CreatePlatformEndpoint(ctx, app.ARN, "device", nil)
	if err != nil {
		t.Fatal(err)
	}

	restored := restartStore(t, store, dir)

	if _, err := restored.GetPlatformApplication(ctx, app.ARN); err != nil {
		t.Errorf("GetPlatformApplication: %v", err)
	}

	if e, err := restored.GetEndpoint(ctx, endpoint.ARN); err != nil || e.Attributes[attrEndpointToken] != "device" {
		t.Errorf("endpoint = %+v, %v", e, err)
	}
}
