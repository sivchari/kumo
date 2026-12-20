package sns

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// noPost asserts nothing reaches the endpoint within a short span. The span only
// bounds how long a missing message could still be in flight on loopback.
func noPost(t *testing.T, posts <-chan receivedPost) {
	t.Helper()

	select {
	case p := <-posts:
		t.Fatalf("endpoint received an unexpected %s message", p.header.Get(headerMessageType))
	case <-time.After(200 * time.Millisecond):
	}
}

func TestUnsubscribeByLink_PostsUnsubscribeConfirmation(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)
	confirmHTTPFixture(t, store, sub)

	if err := store.UnsubscribeByLink(t.Context(), sub.ARN); err != nil {
		t.Fatal(err)
	}

	if _, err := store.GetSubscription(t.Context(), sub.ARN); err == nil {
		t.Fatal("subscription still exists after UnsubscribeByLink")
	}

	post := nextPost(t, posts)

	var env snsConfirmationEnvelope
	if err := json.Unmarshal([]byte(post.body), &env); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}

	token := confirmationToken(sub.ARN)

	wantURL := service.BaseURL() + "/?Action=ConfirmSubscription&TopicArn=" + sub.TopicARN + "&Token=" + token
	if env.Type != snsUnsubscribeConfirmationType || env.Token != token || env.TopicArn != sub.TopicARN || env.SubscribeURL != wantURL {
		t.Errorf("envelope = %+v", env)
	}

	wantMessage := "You have chosen to deactivate subscription " + sub.ARN + ".\nTo cancel this operation and restore the subscription, visit the SubscribeURL included in this message."
	if env.Message != wantMessage {
		t.Errorf("Message = %q, want %q", env.Message, wantMessage)
	}

	if env.MessageID == "" || env.Timestamp == "" || env.Signature == "" || env.SigningCertURL == "" || env.SignatureVersion == "" {
		t.Errorf("envelope has an empty field: %+v", env)
	}

	expectHeaders(t, post.header, map[string]string{
		headerMessageType:     snsUnsubscribeConfirmationType,
		headerMessageID:       env.MessageID,
		headerTopicARN:        sub.TopicARN,
		headerSubscriptionARN: sub.ARN,
		headerContentType:     defaultHTTPContentType,
		headerUserAgent:       httpUserAgent,
	})

	// Exactly one message goes out.
	noPost(t, posts)
}

func TestUnsubscribe_SignedCallPostsNothing(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)
	confirmHTTPFixture(t, store, sub)

	if err := store.Unsubscribe(t.Context(), sub.ARN); err != nil {
		t.Fatal(err)
	}

	noPost(t, posts)

	// Nothing was kept to restore either.
	if _, err := store.ConfirmSubscription(t.Context(), sub.TopicARN, confirmationToken(sub.ARN), false); err == nil {
		t.Error("ConfirmSubscription restored a subscription a signed Unsubscribe removed")
	}
}

func requireCounts(t *testing.T, store *MemoryStorage, topicARN string, want SubscriptionCounts) {
	t.Helper()

	got, err := store.SubscriptionCounts(t.Context(), topicARN)
	if err != nil {
		t.Fatal(err)
	}

	if got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
}

func TestConfirmSubscription_RestoresDeactivatedSubscription(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue})
	confirmHTTPFixture(t, store, sub)

	if err := store.UnsubscribeByLink(t.Context(), sub.ARN); err != nil {
		t.Fatal(err)
	}

	nextPost(t, posts)

	requireCounts(t, store, sub.TopicARN, SubscriptionCounts{})

	got, err := store.ConfirmSubscription(t.Context(), sub.TopicARN, confirmationToken(sub.ARN), false)
	if err != nil {
		t.Fatal(err)
	}

	if got != sub.ARN {
		t.Errorf("ConfirmSubscription() = %q, want %q", got, sub.ARN)
	}

	restored, err := store.GetSubscription(t.Context(), sub.ARN)
	if err != nil {
		t.Fatal(err)
	}

	if restored.PendingConfirmation || restored.SubscriptionAttributes[subscriptionAttrRawMessageDelivery] != attrValueTrue {
		t.Errorf("restored subscription = %+v", restored)
	}

	listed, _, err := store.ListSubscriptionsByTopic(t.Context(), sub.TopicARN, "")
	if err != nil {
		t.Fatal(err)
	}

	if len(listed) != 1 || listed[0].ARN != sub.ARN {
		t.Errorf("ListSubscriptionsByTopic() = %+v, want the restored subscription", listed)
	}

	requireCounts(t, store, sub.TopicARN, SubscriptionCounts{Confirmed: 1})

	// The restored subscription receives messages again.
	publishHTTPFixture(t, store, sub.TopicARN, "after restore")

	if body := nextPost(t, posts).body; body != "after restore" {
		t.Errorf("body = %q, want the published message", body)
	}

	// The token restores once; afterwards the subscription is plainly confirmed.
	if _, err := store.ConfirmSubscription(t.Context(), sub.TopicARN, confirmationToken(sub.ARN), false); err != nil {
		t.Errorf("second ConfirmSubscription: %v", err)
	}
}

func TestConfirmSubscription_RestoreIsBoundToItsTopic(t *testing.T) {
	t.Parallel()

	store, topicA, topicB, sub := newConfirmFixture(t)
	confirmSubscriptionFor(t, store, topicA, sub)

	if err := store.UnsubscribeByLink(t.Context(), sub.ARN); err != nil {
		t.Fatal(err)
	}

	_, err := store.ConfirmSubscription(t.Context(), topicB, confirmationToken(sub.ARN), false)

	var topicErr *TopicError
	if !errors.As(err, &topicErr) || topicErr.Code != errInvalidParameter {
		t.Fatalf("ConfirmSubscription on another topic = %v, want InvalidParameter", err)
	}

	if _, err := store.GetSubscription(t.Context(), sub.ARN); err == nil {
		t.Error("a refused token restored the subscription")
	}
}

func confirmSubscriptionFor(t *testing.T, store *MemoryStorage, topicARN string, sub *Subscription) {
	t.Helper()

	if _, err := store.ConfirmSubscription(t.Context(), topicARN, confirmationToken(sub.ARN), false); err != nil {
		t.Fatal(err)
	}
}

func TestUnsubscribeByLink_Refusals(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)

	tests := []struct {
		name     string
		arn      string
		wantCode string
	}{
		{name: "not an ARN", arn: "PendingConfirmation", wantCode: errInvalidParameter},
		{name: "pending subscription", arn: sub.ARN, wantCode: errInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := store.UnsubscribeByLink(t.Context(), tt.arn)

			var topicErr *TopicError
			if !errors.As(err, &topicErr) || topicErr.Code != tt.wantCode {
				t.Fatalf("UnsubscribeByLink() = %v, want code %s", err, tt.wantCode)
			}
		})
	}

	if _, err := store.GetSubscription(t.Context(), sub.ARN); err != nil {
		t.Errorf("a refused link removed the subscription: %v", err)
	}

	noPost(t, posts)
}

func TestUnsubscribeByLink_RequiresAuthenticationWhenAsked(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)

	if _, err := store.ConfirmSubscription(t.Context(), sub.TopicARN, confirmationToken(sub.ARN), true); err != nil {
		t.Fatal(err)
	}

	err := store.UnsubscribeByLink(t.Context(), sub.ARN)

	var topicErr *TopicError
	if !errors.As(err, &topicErr) || topicErr.Code != errAuthorizationError {
		t.Fatalf("UnsubscribeByLink() = %v, want %s", err, errAuthorizationError)
	}

	if _, err := store.GetSubscription(t.Context(), sub.ARN); err != nil {
		t.Errorf("a refused link removed the subscription: %v", err)
	}

	noPost(t, posts)
}

func TestUnsubscribeByLink_GoneSubscriptionIsAnswered(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)
	confirmHTTPFixture(t, store, sub)

	for range 2 {
		if err := store.UnsubscribeByLink(t.Context(), sub.ARN); err != nil {
			t.Fatal(err)
		}
	}

	nextPost(t, posts)
	noPost(t, posts)

	requireCounts(t, store, sub.TopicARN, SubscriptionCounts{})
}

func TestSubscriptionCounts(t *testing.T) {
	t.Parallel()

	store, sub, _ := newHTTPFixture(t, nil)

	counts := func() SubscriptionCounts {
		t.Helper()

		c, err := store.SubscriptionCounts(t.Context(), sub.TopicARN)
		if err != nil {
			t.Fatal(err)
		}

		return c
	}

	if got, want := counts(), (SubscriptionCounts{Pending: 1}); got != want {
		t.Errorf("pending: counts = %+v, want %+v", got, want)
	}

	confirmHTTPFixture(t, store, sub)

	if _, err := store.Subscribe(t.Context(), sub.TopicARN, protocolSQS, "arn:aws:sqs:us-east-1:000000000000:q", nil); err != nil {
		t.Fatal(err)
	}

	if got, want := counts(), (SubscriptionCounts{Confirmed: 2}); got != want {
		t.Errorf("confirmed: counts = %+v, want %+v", got, want)
	}

	if err := store.Unsubscribe(t.Context(), sub.ARN); err != nil {
		t.Fatal(err)
	}

	if got, want := counts(), (SubscriptionCounts{Confirmed: 1}); got != want {
		t.Errorf("unsubscribed: counts = %+v, want %+v", got, want)
	}

	_, err := store.SubscriptionCounts(t.Context(), "arn:aws:sns:us-east-1:000000000000:missing")

	var topicErr *TopicError
	if !errors.As(err, &topicErr) || topicErr.Code != errNotFound {
		t.Errorf("SubscriptionCounts on a missing topic = %v, want NotFound", err)
	}
}

func TestBuildTopicAttributeView_SubscriptionCounts(t *testing.T) {
	t.Parallel()

	// A user-written value must not shadow the counts either.
	topic := &Topic{ARN: "arn:aws:sns:us-east-1:000000000000:t", Attributes: map[string]string{"SubscriptionsPending": "9"}}

	attrs := buildTopicAttributeView(topic, SubscriptionCounts{Confirmed: 2, Pending: 1})

	want := map[string]string{"SubscriptionsConfirmed": "2", "SubscriptionsPending": "1", "SubscriptionsDeleted": "0"}
	for name, value := range want {
		if attrs[name] != value {
			t.Errorf("%s = %q, want %q", name, attrs[name], value)
		}
	}
}

func TestHandleLinkAction_Unsubscribe(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)
	confirmHTTPFixture(t, store, sub)

	svc := New(store)

	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantBody   string
	}{
		{name: "missing ARN", query: "Action=Unsubscribe", wantStatus: http.StatusBadRequest, wantBody: "SubscriptionArn is required"},
		{name: "unsubscribes", query: "Action=Unsubscribe&SubscriptionArn=" + sub.ARN, wantStatus: http.StatusOK, wantBody: `<UnsubscribeResponse xmlns="` + snsXMLNS + `">`},
		{name: "repeated", query: "Action=Unsubscribe&SubscriptionArn=" + sub.ARN, wantStatus: http.StatusOK, wantBody: "<UnsubscribeResponse"},
	}

	for _, tt := range tests {
		rec := httptest.NewRecorder()
		svc.HandleLinkAction(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?"+tt.query, http.NoBody))

		if rec.Code != tt.wantStatus || !strings.Contains(rec.Body.String(), tt.wantBody) {
			t.Errorf("%s: GET /?%s = %d\n%s", tt.name, tt.query, rec.Code, rec.Body.String())
		}
	}

	nextPost(t, posts)
	noPost(t, posts)
}

func TestHandleLinkAction_UnsubscribeRefusalIsForbidden(t *testing.T) {
	t.Parallel()

	store, sub, _ := newHTTPFixture(t, nil)

	if _, err := store.ConfirmSubscription(t.Context(), sub.TopicARN, confirmationToken(sub.ARN), true); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	New(store).HandleLinkAction(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?Action=Unsubscribe&SubscriptionArn="+sub.ARN, http.NoBody))

	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "<Code>"+errAuthorizationError+"</Code>") {
		t.Errorf("GET UnsubscribeURL = %d\n%s", rec.Code, rec.Body.String())
	}
}

func TestMemoryStorage_DeactivatedSurvivesReload(t *testing.T) {
	t.Parallel()

	store, sub, posts := newHTTPFixture(t, nil)
	confirmHTTPFixture(t, store, sub)

	if err := store.UnsubscribeByLink(t.Context(), sub.ARN); err != nil {
		t.Fatal(err)
	}

	nextPost(t, posts)

	data, err := store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	reloaded := NewMemoryStorage("")
	if err := reloaded.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	if _, err := reloaded.ConfirmSubscription(t.Context(), sub.TopicARN, confirmationToken(sub.ARN), false); err != nil {
		t.Fatalf("ConfirmSubscription after reload: %v", err)
	}

	counts, err := reloaded.SubscriptionCounts(t.Context(), sub.TopicARN)
	if err != nil {
		t.Fatal(err)
	}

	if want := (SubscriptionCounts{Confirmed: 1}); counts != want {
		t.Errorf("counts after reload and restore = %+v, want %+v", counts, want)
	}
}
