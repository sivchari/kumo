//go:build integration

package integration

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/sivchari/golden"
)

const snsHTTPWait = 10 * time.Second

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

	posts := make(chan snsHTTPPost, 32)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		posts <- snsHTTPPost{Header: r.Header.Clone(), Body: string(body)}

		w.WriteHeader(http.StatusOK)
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

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN,
		Protocol: aws.String("http"),
		Endpoint: aws.String(endpoint),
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
	posts, _, msg := subscribeSNSHTTPEndpoint(t, client, topicARN, map[string]string{"RawMessageDelivery": "true"})

	if msg.Type != "SubscriptionConfirmation" || msg.Token == "" {
		t.Fatalf("confirmation = %+v", msg)
	}

	if _, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(msg.Token)}); err != nil {
		t.Fatal(err)
	}

	publishSNSHTTP(t, client, topicARN, "bare body")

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
