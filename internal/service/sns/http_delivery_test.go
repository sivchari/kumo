package sns

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const httpTestTimeout = 5 * time.Second

// receivedPost is a request an endpoint received.
type receivedPost struct {
	header http.Header
	body   string
}

// newRecordingEndpoint starts an endpoint that records its requests and
// answers each with status(n), n counting requests from 1.
//
// The URL has a path of its own: a test can end with deliveries still pending,
// and a later server may get its port. Those requests are not recorded.
func newRecordingEndpoint(t *testing.T, status func(n int) int) (string, <-chan receivedPost) {
	t.Helper()

	posts := make(chan receivedPost, 64)
	path := "/" + uuid.NewString()

	var count atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		body, _ := io.ReadAll(r.Body)
		posts <- receivedPost{header: r.Header.Clone(), body: string(body)}

		w.WriteHeader(status(int(count.Add(1))))
	}))
	t.Cleanup(srv.Close)

	return srv.URL + path, posts
}

func statusOK(int) int { return http.StatusOK }

func nextPost(t *testing.T, posts <-chan receivedPost) receivedPost {
	t.Helper()

	select {
	case p := <-posts:
		return p
	case <-time.After(httpTestTimeout):
		t.Fatal("timed out waiting for a request to the endpoint")

		return receivedPost{}
	}
}

// newHTTPFixture returns storage with a topic and an http subscription to a
// recording endpoint, and consumes the SubscriptionConfirmation.
func newHTTPFixture(t *testing.T, attributes map[string]string) (*MemoryStorage, *Subscription, <-chan receivedPost) {
	t.Helper()

	endpoint, posts := newRecordingEndpoint(t, statusOK)

	store := NewMemoryStorage("")
	store.http.retryDelay = time.Millisecond

	topic, err := store.CreateTopic(t.Context(), "http-topic", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sub, err := store.Subscribe(t.Context(), topic.ARN, protocolHTTP, endpoint, attributes)
	if err != nil {
		t.Fatal(err)
	}

	nextPost(t, posts)

	return store, sub, posts
}

func confirmHTTPFixture(t *testing.T, store *MemoryStorage, sub *Subscription) {
	t.Helper()

	if _, err := store.ConfirmSubscription(t.Context(), sub.TopicARN, confirmationToken(sub.ARN), false); err != nil {
		t.Fatal(err)
	}
}

func publishHTTPFixture(t *testing.T, store *MemoryStorage, topicARN, message string) {
	t.Helper()

	if _, err := store.Publish(t.Context(), topicARN, message, "", "", "", "", nil); err != nil {
		t.Fatal(err)
	}
}

func TestSubscribe_HTTPPostsSubscriptionConfirmation(t *testing.T) {
	t.Parallel()

	endpoint, posts := newRecordingEndpoint(t, statusOK)
	store := NewMemoryStorage("")

	topic, err := store.CreateTopic(t.Context(), "confirm-topic", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sub, err := store.Subscribe(t.Context(), topic.ARN, protocolHTTP, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !sub.PendingConfirmation {
		t.Error("PendingConfirmation = false for a new http subscription")
	}

	post := nextPost(t, posts)

	var env snsConfirmationEnvelope
	if err := json.Unmarshal([]byte(post.body), &env); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}

	token := confirmationToken(sub.ARN)

	wantURL := service.BaseURL() + "/?Action=ConfirmSubscription&TopicArn=" + topic.ARN + "&Token=" + token
	if env.SubscribeURL != wantURL {
		t.Errorf("SubscribeURL = %q, want %q", env.SubscribeURL, wantURL)
	}

	if env.Type != snsConfirmationType || env.Token != token || env.TopicArn != topic.ARN {
		t.Errorf("envelope = %+v", env)
	}

	if want := "You have chosen to subscribe to the topic " + topic.ARN + ".\nTo confirm the subscription, visit the SubscribeURL included in this message."; env.Message != want {
		t.Errorf("Message = %q, want %q", env.Message, want)
	}

	if env.MessageID == "" || env.Timestamp == "" || env.Signature == "" || env.SigningCertURL == "" || env.SignatureVersion == "" {
		t.Errorf("envelope has an empty field: %+v", env)
	}

	expectHeaders(t, post.header, map[string]string{
		headerMessageType:     snsConfirmationType,
		headerMessageID:       env.MessageID,
		headerTopicARN:        topic.ARN,
		headerContentType:     defaultHTTPContentType,
		headerUserAgent:       httpUserAgent,
		headerSubscriptionARN: "", // a confirmation names no subscription
	})
}

// expectHeaders checks each header against want; an empty want means absent.
func expectHeaders(t *testing.T, got http.Header, want map[string]string) {
	t.Helper()

	for name, value := range want {
		if have := got.Get(name); have != value {
			t.Errorf("header %s = %q, want %q", name, have, value)
		}
	}
}

func TestSubscribe_NonHTTPProtocolsStayConfirmed(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	topic, err := store.CreateTopic(t.Context(), "other-topic", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, protocol := range []string{protocolSQS, protocolLambda} {
		sub, err := store.Subscribe(t.Context(), topic.ARN, protocol, "arn:aws:"+protocol+":us-east-1:000000000000:x", nil)
		if err != nil {
			t.Fatal(err)
		}

		if sub.PendingConfirmation {
			t.Errorf("%s subscription is pending", protocol)
		}
	}
}

func TestPublish_HTTPDeliversOnlyAfterConfirmation(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)

	// Delivery is ordered per subscription, so a message published before the
	// confirmation would arrive ahead of "after".
	publishHTTPFixture(t, store, sub.TopicARN, "before")
	confirmHTTPFixture(t, store, sub)
	publishHTTPFixture(t, store, sub.TopicARN, "after")

	post := nextPost(t, posts)

	var env snsNotificationEnvelope
	if err := json.Unmarshal([]byte(post.body), &env); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}

	if env.Message != "after" {
		t.Fatalf("first delivered Message = %q, want %q", env.Message, "after")
	}
}

func TestPublish_HTTPNotification(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)
	confirmHTTPFixture(t, store, sub)

	attrs := map[string]MessageAttribute{
		"text":   {DataType: dataTypeString, StringValue: "v"},
		"number": {DataType: dataTypeNumber, StringValue: "7"},
		"bin":    {DataType: dataTypeBinary, BinaryValue: []byte("xyz")},
	}

	messageID, err := store.Publish(t.Context(), sub.TopicARN, "hello", "", "subject", "", "", attrs)
	if err != nil {
		t.Fatal(err)
	}

	post := nextPost(t, posts)

	var env snsNotificationEnvelope
	if err := json.Unmarshal([]byte(post.body), &env); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}

	if env.Type != snsNotificationType || env.MessageID != messageID || env.TopicArn != sub.TopicARN || env.Message != "hello" || env.Subject != "subject" {
		t.Errorf("envelope = %+v", env)
	}

	if want := service.BaseURL() + "/?Action=Unsubscribe&SubscriptionArn=" + sub.ARN; env.UnsubscribeURL != want {
		t.Errorf("UnsubscribeURL = %q, want %q", env.UnsubscribeURL, want)
	}

	wantAttrs := map[string]snsNotificationAttribute{
		"text":   {Type: dataTypeString, Value: "v"},
		"number": {Type: dataTypeNumber, Value: "7"},
		"bin":    {Type: dataTypeBinary, Value: base64.StdEncoding.EncodeToString([]byte("xyz"))},
	}

	if !maps.Equal(env.MessageAttributes, wantAttrs) {
		t.Errorf("MessageAttributes = %v, want %v", env.MessageAttributes, wantAttrs)
	}

	expectHeaders(t, post.header, map[string]string{
		headerMessageType:     snsNotificationType,
		headerMessageID:       messageID,
		headerTopicARN:        sub.TopicARN,
		headerSubscriptionARN: sub.ARN,
		headerContentType:     defaultHTTPContentType,
		headerUserAgent:       httpUserAgent,
		headerRawDelivery:     "", // only raw deliveries carry it
	})
}

func TestPublish_HTTPRawMessageDelivery(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue})
	confirmHTTPFixture(t, store, sub)

	publishHTTPFixture(t, store, sub.TopicARN, "plain body")

	post := nextPost(t, posts)

	if post.body != "plain body" {
		t.Errorf("body = %q, want the bare message", post.body)
	}

	if got := post.header.Get(headerRawDelivery); got != attrValueTrue {
		t.Errorf("header %s = %q, want true", headerRawDelivery, got)
	}

	if got := post.header.Get(headerMessageType); got != snsNotificationType {
		t.Errorf("header %s = %q, want %s", headerMessageType, got, snsNotificationType)
	}
}

func TestPublish_HTTPDeliveryPolicyContentType(t *testing.T) {
	t.Parallel()

	policy := `{"requestPolicy":{"headerContentType":"application/json"}}`
	store, sub, posts := newHTTPFixture(t, map[string]string{subscriptionAttrDeliveryPolicy: policy})
	confirmHTTPFixture(t, store, sub)

	publishHTTPFixture(t, store, sub.TopicARN, "m")

	if got := nextPost(t, posts).header.Get(headerContentType); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
}

func TestPublish_HTTPKeepsPublishOrder(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue})
	confirmHTTPFixture(t, store, sub)

	const count = 30

	for i := range count {
		publishHTTPFixture(t, store, sub.TopicARN, fmt.Sprint(i))
	}

	for i := range count {
		if got := nextPost(t, posts).body; got != fmt.Sprint(i) {
			t.Fatalf("delivery %d carried %q", i, got)
		}
	}
}

func TestPublish_HTTPRetriesServerErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		status       func(n int) int
		wantRequests int
	}{
		{"503 then success", func(n int) int {
			if n <= 2 {
				return http.StatusServiceUnavailable
			}

			return http.StatusOK
		}, 3},
		{"429 then success", func(n int) int {
			if n == 1 {
				return http.StatusTooManyRequests
			}

			return http.StatusOK
		}, 2},
		{"gives up after the retries", func(int) int { return http.StatusInternalServerError }, httpDeliveryRetries + 1},
		{"400 is permanent", func(int) int { return http.StatusBadRequest }, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := attemptsForFirstMessage(t, tt.status); got != tt.wantRequests {
				t.Errorf("attempts for the first message = %d, want %d", got, tt.wantRequests)
			}
		})
	}
}

// attemptsForFirstMessage publishes two messages to a confirmed subscription
// whose endpoint answers the nth request after the confirmation with
// status(n), and returns how many times the first message was posted.
func attemptsForFirstMessage(t *testing.T, status func(n int) int) int {
	t.Helper()

	// The first request is the confirmation and must succeed.
	endpoint, posts := newRecordingEndpoint(t, func(n int) int {
		if n == 1 {
			return http.StatusOK
		}

		return status(n - 1)
	})

	store := NewMemoryStorage("")
	store.http.retryDelay = time.Millisecond

	topic, err := store.CreateTopic(t.Context(), "retry-topic", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sub, err := store.Subscribe(t.Context(), topic.ARN, protocolHTTP, endpoint, map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue})
	if err != nil {
		t.Fatal(err)
	}

	nextPost(t, posts)
	confirmHTTPFixture(t, store, sub)

	publishHTTPFixture(t, store, topic.ARN, "first")
	publishHTTPFixture(t, store, topic.ARN, "follow-up")

	// The follow-up is posted after the last attempt of the first message.
	attempts := 0

	for nextPost(t, posts).body != "follow-up" {
		attempts++
	}

	return attempts
}

func TestHTTPContentType_IgnoresUnusableDeliveryPolicy(t *testing.T) {
	t.Parallel()

	for _, policy := range []string{"", "not json", `{}`, `{"requestPolicy":{}}`} {
		sub := &Subscription{SubscriptionAttributes: map[string]string{subscriptionAttrDeliveryPolicy: policy}}

		if got := httpContentType(sub); got != defaultHTTPContentType {
			t.Errorf("httpContentType(%q) = %q, want the default", strings.TrimSpace(policy), got)
		}
	}
}
