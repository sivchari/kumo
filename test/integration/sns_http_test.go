//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/sivchari/golden"
)

const (
	snsHTTPWait = 10 * time.Second
	// snsHTTPAbsence bounds how long a message that must not be sent could
	// still be in flight on loopback.
	snsHTTPAbsence = 300 * time.Millisecond
)

// snsHTTPPost is a request an SNS http endpoint received from kumo.
type snsHTTPPost struct {
	Header http.Header
	Body   string
}

// snsConfirmationMessage is the body of a SubscriptionConfirmation.
type snsConfirmationMessage struct {
	Type             string
	MessageId        string
	Token            string
	TopicArn         string
	Message          string
	SubscribeURL     string
	Timestamp        string
	SignatureVersion string
	Signature        string
	SigningCertURL   string
}

// snsHTTPNotification is the body of a Notification delivered to an endpoint.
type snsHTTPNotification struct {
	Type              string
	MessageId         string
	TopicArn          string
	Subject           string
	Message           string
	Timestamp         string
	SignatureVersion  string
	Signature         string
	SigningCertURL    string
	UnsubscribeURL    string
	MessageAttributes map[string]struct {
		Type  string
		Value string
	}
}

// newSNSHTTPEndpoint starts an endpoint that kumo can post to and returns its
// URL and the requests it receives, in arrival order.
func newSNSHTTPEndpoint(t *testing.T) (string, <-chan snsHTTPPost) {
	t.Helper()

	return newSNSHTTPEndpointAnswering(t, func(http.Header) int { return http.StatusOK })
}

// newSNSHTTPEndpointAnswering is newSNSHTTPEndpoint with the status that each
// request is answered with.
func newSNSHTTPEndpointAnswering(t *testing.T, status func(http.Header) int) (string, <-chan snsHTTPPost) {
	t.Helper()

	posts := make(chan snsHTTPPost, 32)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		posts <- snsHTTPPost{Header: r.Header.Clone(), Body: string(body)}

		w.WriteHeader(status(r.Header))
	}))
	t.Cleanup(srv.Close)

	return srv.URL, posts
}

func waitSNSHTTPPost(t *testing.T, posts <-chan snsHTTPPost) snsHTTPPost {
	t.Helper()

	select {
	case p := <-posts:
		return p
	case <-time.After(snsHTTPWait):
		t.Fatal("timed out waiting for kumo to post to the endpoint")

		return snsHTTPPost{}
	}
}

// subscribeSNSHTTPEndpoint subscribes a new endpoint to the topic and returns
// the posts it receives together with the SubscriptionConfirmation kumo posts
// first.
func subscribeSNSHTTPEndpoint(t *testing.T, client *sns.Client, topicARN *string, attrs map[string]string) (<-chan snsHTTPPost, snsHTTPPost, snsConfirmationMessage) {
	t.Helper()

	endpoint, posts := newSNSHTTPEndpoint(t)

	_, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
		TopicArn:   topicARN,
		Protocol:   aws.String("http"),
		Endpoint:   aws.String(endpoint),
		Attributes: attrs,
	})
	if err != nil {
		t.Fatal(err)
	}

	post := waitSNSHTTPPost(t, posts)

	var msg snsConfirmationMessage
	if err := json.Unmarshal([]byte(post.Body), &msg); err != nil {
		t.Fatalf("confirmation is not JSON: %v\n%s", err, post.Body)
	}

	return posts, post, msg
}

func publishSNSHTTP(t *testing.T, client *sns.Client, topicARN *string, message string) {
	t.Helper()

	if _, err := client.Publish(t.Context(), &sns.PublishInput{TopicArn: topicARN, Message: aws.String(message)}); err != nil {
		t.Fatal(err)
	}
}

func TestSNS_HTTPSubscriptionConfirmation(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-http-confirm-topic", nil)
	endpoint, posts := newSNSHTTPEndpoint(t)

	// A delivery policy that names no Content-Type leaves the default one.
	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:   topicARN,
		Protocol:   aws.String("http"),
		Endpoint:   aws.String(endpoint),
		Attributes: map[string]string{"DeliveryPolicy": `{"healthyRetryPolicy":{"numRetries":3}}`},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_subscribe", sub)

	// The endpoint is asked to confirm the subscription.
	post := waitSNSHTTPPost(t, posts)

	var msg snsConfirmationMessage
	if err := json.Unmarshal([]byte(post.Body), &msg); err != nil {
		t.Fatalf("confirmation is not JSON: %v\n%s", err, post.Body)
	}

	// Message embeds the topic ARN, which depends on the account ID.
	golden.New(t, golden.WithIgnoreFields("MessageId", "Token", "TopicArn", "Message", "SubscribeURL", "Timestamp")).Assert(t.Name()+"_confirmation", msg)

	if msg.Token == "" || msg.MessageId == "" || msg.TopicArn != aws.ToString(topicARN) {
		t.Errorf("confirmation = %+v", msg)
	}

	if _, err := time.Parse(time.RFC3339, msg.Timestamp); err != nil {
		t.Errorf("confirmation Timestamp: %v", err)
	}

	wantMessage := "You have chosen to subscribe to the topic " + aws.ToString(topicARN) + ".\nTo confirm the subscription, visit the SubscribeURL included in this message."
	if msg.Message != wantMessage {
		t.Errorf("Message = %q, want %q", msg.Message, wantMessage)
	}

	wantHeaders := map[string]string{
		"X-Amz-Sns-Message-Type": "SubscriptionConfirmation",
		"X-Amz-Sns-Message-Id":   msg.MessageId,
		"X-Amz-Sns-Topic-Arn":    aws.ToString(topicARN),
		"Content-Type":           "text/plain; charset=UTF-8",
		"User-Agent":             "Amazon Simple Notification Service Agent",
	}

	for name, want := range wantHeaders {
		if got := post.Header.Get(name); got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}

	if got := post.Header.Get("X-Amz-Sns-Subscription-Arn"); got != "" {
		t.Errorf("header X-Amz-Sns-Subscription-Arn = %q on a confirmation, want none", got)
	}

	wantQuery := "/?Action=ConfirmSubscription&TopicArn=" + aws.ToString(topicARN) + "&Token=" + msg.Token
	if !strings.HasSuffix(msg.SubscribeURL, wantQuery) {
		t.Errorf("SubscribeURL = %q, want it to end with %q", msg.SubscribeURL, wantQuery)
	}

	// While pending, the subscription is listed without its ARN.
	listed, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Subscriptions) != 1 || aws.ToString(listed.Subscriptions[0].SubscriptionArn) != "PendingConfirmation" {
		t.Fatalf("listed subscriptions = %+v, want one PendingConfirmation", listed.Subscriptions)
	}

	// Nothing is delivered before the confirmation: the endpoint's next
	// message would be this one, since delivery keeps the order of publishing.
	publishSNSHTTP(t, client, topicARN, "before confirmation")

	confirmed, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(msg.Token)})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(aws.ToString(confirmed.SubscriptionArn), aws.ToString(topicARN)+":") {
		t.Fatalf("confirmed SubscriptionArn = %q", aws.ToString(confirmed.SubscriptionArn))
	}

	attrs, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: confirmed.SubscriptionArn})
	if err != nil {
		t.Fatal(err)
	}

	if got := attrs.Attributes["PendingConfirmation"]; got != "false" {
		t.Errorf("PendingConfirmation = %q after confirming, want false", got)
	}

	_, err = client.Publish(ctx, &sns.PublishInput{
		TopicArn: topicARN,
		Message:  aws.String("after confirmation"),
		Subject:  aws.String("subject"),
		MessageAttributes: map[string]snstypes.MessageAttributeValue{
			"kind": {DataType: aws.String("String"), StringValue: aws.String("test")},
			"blob": {DataType: aws.String("Binary"), BinaryValue: []byte{0, 1, 2}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	delivered := waitSNSHTTPPost(t, posts)

	var note snsHTTPNotification
	if err := json.Unmarshal([]byte(delivered.Body), &note); err != nil {
		t.Fatalf("notification is not JSON: %v\n%s", err, delivered.Body)
	}

	if note.Message != "after confirmation" {
		t.Fatalf("first delivered Message = %q, want %q", note.Message, "after confirmation")
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "TopicArn", "Timestamp", "UnsubscribeURL")).Assert(t.Name()+"_notification", note)

	if !strings.HasSuffix(note.UnsubscribeURL, "/?Action=Unsubscribe&SubscriptionArn="+aws.ToString(confirmed.SubscriptionArn)) {
		t.Errorf("UnsubscribeURL = %q", note.UnsubscribeURL)
	}

	wantHeaders = map[string]string{
		"X-Amz-Sns-Message-Type":     "Notification",
		"X-Amz-Sns-Message-Id":       note.MessageId,
		"X-Amz-Sns-Topic-Arn":        aws.ToString(topicARN),
		"X-Amz-Sns-Subscription-Arn": aws.ToString(confirmed.SubscriptionArn),
		"Content-Type":               "text/plain; charset=UTF-8",
		"User-Agent":                 "Amazon Simple Notification Service Agent",
	}

	for name, want := range wantHeaders {
		if got := delivered.Header.Get(name); got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}
}

func TestSNS_HTTPSubscriptionConfirmViaSubscribeURL(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-http-link-topic", nil)
	posts, _, msg := subscribeSNSHTTPEndpoint(t, client, topicARN, nil)
	requireLocalLink(t, msg.SubscribeURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, msg.SubscribeURL, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<ConfirmSubscriptionResponse") || !strings.Contains(string(body), "<SubscriptionArn>"+aws.ToString(topicARN)+":") {
		t.Fatalf("GET SubscribeURL = %d\n%s", resp.StatusCode, body)
	}

	publishSNSHTTP(t, client, topicARN, "after link")

	var note snsHTTPNotification
	if err := json.Unmarshal([]byte(waitSNSHTTPPost(t, posts).Body), &note); err != nil {
		t.Fatal(err)
	}

	if note.Message != "after link" {
		t.Errorf("Message = %q, want %q", note.Message, "after link")
	}
}

func TestSNS_HTTPSubscriptionRawMessageDelivery(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-http-raw-topic", nil)

	// The confirmation keeps its JSON envelope under raw message delivery.
	posts, _, msg := subscribeSNSHTTPEndpoint(t, client, topicARN, map[string]string{
		"RawMessageDelivery": "true",
		"DeliveryPolicy":     `{"requestPolicy":{"headerContentType":"application/json"}}`,
	})

	if msg.Type != "SubscriptionConfirmation" || msg.Token == "" {
		t.Fatalf("confirmation = %+v", msg)
	}

	if _, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(msg.Token)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn:         topicARN,
		Message:          aws.String(`{"default":"for others","http":"bare body"}`),
		MessageStructure: aws.String("json"),
	}); err != nil {
		t.Fatal(err)
	}

	delivered := waitSNSHTTPPost(t, posts)

	if delivered.Body != "bare body" {
		t.Errorf("body = %q, want the bare message", delivered.Body)
	}

	if got := delivered.Header.Get("X-Amz-Sns-Rawdelivery"); got != "true" {
		t.Errorf("x-amz-sns-rawdelivery = %q, want true", got)
	}

	if got := delivered.Header.Get("X-Amz-Sns-Message-Type"); got != "Notification" {
		t.Errorf("x-amz-sns-message-type = %q, want Notification", got)
	}

	if got := delivered.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want the one of the delivery policy", got)
	}
}

func TestSNS_HTTPSSubscriptionIsPending(t *testing.T) {
	client := newSNSClient(t)
	topicARN := createSNSTestTopic(t, client, "test-https-pending-topic", nil)

	// The .invalid domain never resolves, so the endpoint cannot confirm.
	sub, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
		TopicArn: topicARN,
		Protocol: aws.String("https"),
		Endpoint: aws.String("https://subscriber.invalid/"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), sub)
}

func TestSNS_HTTPSubscriptionReturnSubscriptionArn(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-http-return-arn-topic", nil)
	endpoint, posts := newSNSHTTPEndpoint(t)

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:              topicARN,
		Protocol:              aws.String("http"),
		Endpoint:              aws.String(endpoint),
		ReturnSubscriptionArn: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(aws.ToString(sub.SubscriptionArn), aws.ToString(topicARN)+":") {
		t.Fatalf("SubscriptionArn = %q, want the subscription's ARN", aws.ToString(sub.SubscriptionArn))
	}

	attrs, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: sub.SubscriptionArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("SubscriptionArn", "TopicArn", "Endpoint", "ResultMetadata")).Assert(t.Name()+"_attributes", attrs)

	// A pending subscription can be removed by the ARN Subscribe returned.
	if _, err := client.Unsubscribe(ctx, &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn}); err != nil {
		t.Fatal(err)
	}

	waitSNSHTTPPost(t, posts)
}

// TestSNS_HTTPDeliveryRetryPolicy publishes to an endpoint that refuses every
// notification, as often as the delivery policy asks.
func TestSNS_HTTPDeliveryRetryPolicy(t *testing.T) {
	tests := map[string]struct {
		subscription, topic string
		attempts            int
	}{
		"subscription": {subscription: `{"healthyRetryPolicy":{"numRetries":0}}`, attempts: 1},
		"topic":        {topic: `{"http":{"defaultHealthyRetryPolicy":{"numRetries":1}}}`, attempts: 2},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			client := newSNSClient(t)
			ctx := t.Context()
			topicARN := createSNSTestTopic(t, client, "test-retry-policy-"+name+"-topic", nil)

			if _, err := client.SetTopicAttributes(ctx, &sns.SetTopicAttributesInput{
				TopicArn: topicARN, AttributeName: aws.String("DeliveryPolicy"), AttributeValue: aws.String(tt.topic),
			}); err != nil {
				t.Fatal(err)
			}

			endpoint, posts := newSNSHTTPEndpointAnswering(t, func(header http.Header) int {
				if header.Get("X-Amz-Sns-Message-Type") == "Notification" {
					return http.StatusInternalServerError
				}

				return http.StatusOK
			})

			attributes := map[string]string{}
			if tt.subscription != "" {
				attributes["DeliveryPolicy"] = tt.subscription
			}

			if _, err := client.Subscribe(ctx, &sns.SubscribeInput{
				TopicArn: topicARN, Protocol: aws.String("http"), Endpoint: aws.String(endpoint), Attributes: attributes,
			}); err != nil {
				t.Fatal(err)
			}

			var conf snsConfirmationMessage
			if err := json.Unmarshal([]byte(waitSNSHTTPPost(t, posts).Body), &conf); err != nil {
				t.Fatal(err)
			}

			if _, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(conf.Token)}); err != nil {
				t.Fatal(err)
			}

			publishSNSHTTP(t, client, topicARN, "refused")

			for range tt.attempts {
				waitSNSHTTPPost(t, posts)
			}

			requireNoSNSHTTPPost(t, posts)
		})
	}
}

// snsSubscriptionCounts are the subscription counts GetTopicAttributes reports.
type snsSubscriptionCounts struct {
	Confirmed string
	Pending   string
	Deleted   string
}

func getSNSSubscriptionCounts(t *testing.T, client *sns.Client, topicARN *string) snsSubscriptionCounts {
	t.Helper()

	out, err := client.GetTopicAttributes(t.Context(), &sns.GetTopicAttributesInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	return snsSubscriptionCounts{
		Confirmed: out.Attributes["SubscriptionsConfirmed"],
		Pending:   out.Attributes["SubscriptionsPending"],
		Deleted:   out.Attributes["SubscriptionsDeleted"],
	}
}

// requireLocalLink fails the test before anything follows a link that leaves
// this machine: a link to real AWS must never be requested.
func requireLocalLink(t *testing.T, link string) {
	t.Helper()

	parsed, err := url.Parse(link)
	if err != nil || (parsed.Hostname() != "localhost" && parsed.Hostname() != "127.0.0.1") {
		t.Fatalf("link %q does not point at this machine", link)
	}
}

// snsLinkResponse is what following a link in an SNS message answers.
type snsLinkResponse struct {
	Status  int
	XMLName string
}

// followSNSLink GETs a link of an SNS message as an anonymous client.
func followSNSLink(t *testing.T, link string) snsLinkResponse {
	t.Helper()
	requireLocalLink(t, link)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, link, nil)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	var doc struct {
		XMLName xml.Name
	}
	if err := xml.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("GET %s answered %d with a body that is not XML: %v", link, resp.StatusCode, err)
	}

	return snsLinkResponse{Status: resp.StatusCode, XMLName: doc.XMLName.Space + " " + doc.XMLName.Local}
}

func decodeSNSNotification(t *testing.T, post snsHTTPPost) snsHTTPNotification {
	t.Helper()

	var note snsHTTPNotification
	if err := json.Unmarshal([]byte(post.Body), &note); err != nil {
		t.Fatalf("notification is not JSON: %v\n%s", err, post.Body)
	}

	if note.Type != "Notification" {
		t.Fatalf("got a %s, want a Notification", note.Type)
	}

	return note
}

// requireNoSNSHTTPPost fails if the endpoint receives anything within a short span.
func requireNoSNSHTTPPost(t *testing.T, posts <-chan snsHTTPPost) {
	t.Helper()

	select {
	case p := <-posts:
		t.Fatalf("endpoint received an unexpected %s message:\n%s", p.Header.Get("X-Amz-Sns-Message-Type"), p.Body)
	case <-time.After(snsHTTPAbsence):
	}
}

func TestSNS_HTTPUnsubscribeURL(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-http-unsubscribe-url-topic", nil)
	posts, _, conf := subscribeSNSHTTPEndpoint(t, client, topicARN, nil)

	confirmed, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(conf.Token)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_counts_confirmed", getSNSSubscriptionCounts(t, client, topicARN))

	publishSNSHTTP(t, client, topicARN, "bye")

	note := decodeSNSNotification(t, waitSNSHTTPPost(t, posts))

	// Following the UnsubscribeURL needs no credentials.
	golden.New(t).Assert(t.Name()+"_link_response", followSNSLink(t, note.UnsubscribeURL))

	listed, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Subscriptions) != 0 {
		t.Fatalf("subscriptions after the link = %+v, want none", listed.Subscriptions)
	}

	golden.New(t).Assert(t.Name()+"_counts_unsubscribed", getSNSSubscriptionCounts(t, client, topicARN))

	// The endpoint is told, once.
	post := waitSNSHTTPPost(t, posts)

	var bye snsConfirmationMessage
	if err := json.Unmarshal([]byte(post.Body), &bye); err != nil {
		t.Fatalf("UnsubscribeConfirmation is not JSON: %v\n%s", err, post.Body)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "Token", "TopicArn", "Message", "SubscribeURL", "Timestamp")).Assert(t.Name()+"_unsubscribe_confirmation", bye)

	wantMessage := "You have chosen to deactivate subscription " + aws.ToString(confirmed.SubscriptionArn) + ".\nTo cancel this operation and restore the subscription, visit the SubscribeURL included in this message."
	if bye.Message != wantMessage || bye.TopicArn != aws.ToString(topicARN) || bye.Token == "" || bye.MessageId == "" {
		t.Errorf("UnsubscribeConfirmation = %+v", bye)
	}

	wantHeaders := map[string]string{
		"X-Amz-Sns-Message-Type":     "UnsubscribeConfirmation",
		"X-Amz-Sns-Message-Id":       bye.MessageId,
		"X-Amz-Sns-Topic-Arn":        aws.ToString(topicARN),
		"X-Amz-Sns-Subscription-Arn": aws.ToString(confirmed.SubscriptionArn),
		"Content-Type":               "text/plain; charset=UTF-8",
		"User-Agent":                 "Amazon Simple Notification Service Agent",
	}

	for name, want := range wantHeaders {
		if got := post.Header.Get(name); got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}

	// Following the link again succeeds and tells the endpoint nothing new.
	if got := followSNSLink(t, note.UnsubscribeURL); got.Status != http.StatusOK {
		t.Errorf("following the link again = %+v", got)
	}

	requireNoSNSHTTPPost(t, posts)

	// Its token restores the subscription.
	restored, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(bye.Token)})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(restored.SubscriptionArn) != aws.ToString(confirmed.SubscriptionArn) {
		t.Errorf("restored SubscriptionArn = %q, want %q", aws.ToString(restored.SubscriptionArn), aws.ToString(confirmed.SubscriptionArn))
	}

	listed, err = client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Subscriptions) != 1 || aws.ToString(listed.Subscriptions[0].SubscriptionArn) != aws.ToString(confirmed.SubscriptionArn) {
		t.Fatalf("subscriptions after restoring = %+v, want the restored one", listed.Subscriptions)
	}

	golden.New(t).Assert(t.Name()+"_counts_restored", getSNSSubscriptionCounts(t, client, topicARN))

	publishSNSHTTP(t, client, topicARN, "back")

	if got := decodeSNSNotification(t, waitSNSHTTPPost(t, posts)).Message; got != "back" {
		t.Errorf("Message after restoring = %q, want %q", got, "back")
	}
}

func TestSNS_HTTPUnsubscribeConfirmationOnlyForTheLink(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	signedTopic := createSNSTestTopic(t, client, "test-http-unsub-signed-topic", nil)
	linkTopic := createSNSTestTopic(t, client, "test-http-unsub-link-topic", nil)

	// Both subscriptions share one endpoint, so its posts show their order.
	endpoint, posts := newSNSHTTPEndpoint(t)

	subscriptions := make(map[string]string, 2)

	for _, topicARN := range []*string{signedTopic, linkTopic} {
		if _, err := client.Subscribe(ctx, &sns.SubscribeInput{TopicArn: topicARN, Protocol: aws.String("http"), Endpoint: aws.String(endpoint)}); err != nil {
			t.Fatal(err)
		}

		var conf snsConfirmationMessage
		if err := json.Unmarshal([]byte(waitSNSHTTPPost(t, posts).Body), &conf); err != nil {
			t.Fatal(err)
		}

		out, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(conf.Token)})
		if err != nil {
			t.Fatal(err)
		}

		subscriptions[aws.ToString(topicARN)] = aws.ToString(out.SubscriptionArn)
	}

	// A signed Unsubscribe by the owner sends nothing.
	if _, err := client.Unsubscribe(ctx, &sns.UnsubscribeInput{SubscriptionArn: aws.String(subscriptions[aws.ToString(signedTopic)])}); err != nil {
		t.Fatal(err)
	}

	publishSNSHTTP(t, client, linkTopic, "hello")

	note := decodeSNSNotification(t, waitSNSHTTPPost(t, posts))

	if got := followSNSLink(t, note.UnsubscribeURL); got.Status != http.StatusOK {
		t.Fatalf("GET UnsubscribeURL = %+v", got)
	}

	post := waitSNSHTTPPost(t, posts)

	if got := post.Header.Get("X-Amz-Sns-Message-Type"); got != "UnsubscribeConfirmation" {
		t.Fatalf("message type = %q, want UnsubscribeConfirmation\n%s", got, post.Body)
	}

	if got, want := post.Header.Get("X-Amz-Sns-Subscription-Arn"), subscriptions[aws.ToString(linkTopic)]; got != want {
		t.Errorf("x-amz-sns-subscription-arn = %q, want %q", got, want)
	}

	requireNoSNSHTTPPost(t, posts)
}

func TestSNS_HTTPUnsubscribeURLRefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-http-unsub-refusal-topic", nil)

	// A subscription that asks for authenticated unsubscribes cannot be left
	// through its link.
	posts, _, conf := subscribeSNSHTTPEndpoint(t, client, topicARN, nil)

	confirmed, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{
		TopicArn:                  topicARN,
		Token:                     aws.String(conf.Token),
		AuthenticateOnUnsubscribe: aws.String("true"),
	})
	if err != nil {
		t.Fatal(err)
	}

	publishSNSHTTP(t, client, topicARN, "hello")

	note := decodeSNSNotification(t, waitSNSHTTPPost(t, posts))

	golden.New(t).Assert(t.Name()+"_authenticated", followSNSLink(t, note.UnsubscribeURL))

	if _, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: confirmed.SubscriptionArn}); err != nil {
		t.Errorf("the refused link removed the subscription: %v", err)
	}

	requireNoSNSHTTPPost(t, posts)

	// A subscription still pending cannot be left either.
	endpoint, _ := newSNSHTTPEndpoint(t)

	pending, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:              topicARN,
		Protocol:              aws.String("http"),
		Endpoint:              aws.String(endpoint),
		ReturnSubscriptionArn: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	link := strings.Replace(note.UnsubscribeURL, aws.ToString(confirmed.SubscriptionArn), aws.ToString(pending.SubscriptionArn), 1)

	golden.New(t).Assert(t.Name()+"_pending", followSNSLink(t, link))

	bad := strings.Replace(note.UnsubscribeURL, aws.ToString(confirmed.SubscriptionArn), "not-an-arn", 1)

	golden.New(t).Assert(t.Name()+"_not_an_arn", followSNSLink(t, bad))
}

func TestSNS_TopicSubscriptionCounts(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-http-counts-topic", nil)

	// Another topic's subscription is neither counted nor listed here.
	otherARN := createSNSTestTopic(t, client, "test-http-counts-other-topic", nil)

	other, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: otherARN,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-http-counts-other"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: other.SubscriptionArn})
	})

	golden.New(t).Assert(t.Name()+"_empty", getSNSSubscriptionCounts(t, client, topicARN))

	_, _, conf := subscribeSNSHTTPEndpoint(t, client, topicARN, nil)

	golden.New(t).Assert(t.Name()+"_pending", getSNSSubscriptionCounts(t, client, topicARN))

	confirmed, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(conf.Token)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_confirmed", getSNSSubscriptionCounts(t, client, topicARN))

	listed, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Subscriptions) != 1 || aws.ToString(listed.Subscriptions[0].SubscriptionArn) != aws.ToString(confirmed.SubscriptionArn) {
		t.Errorf("subscriptions of the topic = %+v, want only %s", listed.Subscriptions, aws.ToString(confirmed.SubscriptionArn))
	}

	if _, err := client.Unsubscribe(ctx, &sns.UnsubscribeInput{SubscriptionArn: confirmed.SubscriptionArn}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_unsubscribed", getSNSSubscriptionCounts(t, client, topicARN))
}
