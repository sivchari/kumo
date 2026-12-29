//go:build integration

package integration

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newSNSClient(t *testing.T) *sns.Client {
	t.Helper()

	return sns.NewFromConfig(awsConfig(t), func(o *sns.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// snsTopicAttributes returns the attributes of the topic but TopicArn, which it
// checks instead: the ARN of a uniquely named topic cannot be in a golden.
func snsTopicAttributes(t *testing.T, client *sns.Client, topicARN *string) map[string]string {
	t.Helper()

	out, err := client.GetTopicAttributes(t.Context(), &sns.GetTopicAttributesInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if got := out.Attributes["TopicArn"]; got != aws.ToString(topicARN) {
		t.Errorf("attribute TopicArn = %q, want %q", got, aws.ToString(topicARN))
	}

	delete(out.Attributes, "TopicArn")

	return out.Attributes
}

// snsSubscriptionAttributes returns the attributes of the subscription but the
// two ARNs, which it checks instead.
func snsSubscriptionAttributes(t *testing.T, client *sns.Client, topicARN *string, subscriptionARN string) map[string]string {
	t.Helper()

	out, err := client.GetSubscriptionAttributes(t.Context(), &sns.GetSubscriptionAttributesInput{SubscriptionArn: &subscriptionARN})
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{"TopicArn": aws.ToString(topicARN), "SubscriptionArn": subscriptionARN} {
		if got := out.Attributes[name]; got != want {
			t.Errorf("attribute %s = %q, want %q", name, got, want)
		}

		delete(out.Attributes, name)
	}

	return out.Attributes
}

// listSNSTopicARNs returns the ARNs of every topic, reading all pages.
func listSNSTopicARNs(t *testing.T, client *sns.Client) []string {
	t.Helper()

	var arns []string

	pages := sns.NewListTopicsPaginator(client, &sns.ListTopicsInput{})
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for _, topic := range page.Topics {
			arns = append(arns, aws.ToString(topic.TopicArn))
		}
	}

	return arns
}

// listSNSSubscriptions returns every subscription by its ARN, reading all pages.
func listSNSSubscriptions(t *testing.T, client *sns.Client) map[string]snstypes.Subscription {
	t.Helper()

	subscriptions := map[string]snstypes.Subscription{}

	pages := sns.NewListSubscriptionsPaginator(client, &sns.ListSubscriptionsInput{})
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for _, subscription := range page.Subscriptions {
			subscriptions[aws.ToString(subscription.SubscriptionArn)] = subscription
		}
	}

	return subscriptions
}

// TestSNS_TopicLifecycle reads a topic back after each change to it, and checks
// that nothing of it is left once it is deleted.
func TestSNS_TopicLifecycle(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	name := uniqueName("lifecycle-topic")

	created, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name:       aws.String(name),
		Attributes: map[string]string{"DisplayName": "Orders", "KmsMasterKeyId": "alias/aws/sns"},
		Tags:       []snstypes.Tag{{Key: aws.String("team"), Value: aws.String("payments")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := created.TopicArn
	if !strings.HasSuffix(aws.ToString(arn), ":"+name) {
		t.Errorf("TopicArn = %q, want it to end with the name %q", aws.ToString(arn), name)
	}

	golden.New(t).Assert(t.Name()+"_created", snsTopicAttributes(t, client, arn))

	for attribute, value := range map[string]string{"DisplayName": "Invoices", "Policy": `{"Version":"2012-10-17","Statement":[]}`} {
		if _, err := client.SetTopicAttributes(ctx, &sns.SetTopicAttributesInput{
			TopicArn:       arn,
			AttributeName:  aws.String(attribute),
			AttributeValue: aws.String(value),
		}); err != nil {
			t.Fatal(err)
		}
	}

	golden.New(t).Assert(t.Name()+"_updated", snsTopicAttributes(t, client, arn))

	if !slices.Contains(listSNSTopicARNs(t, client), aws.ToString(arn)) {
		t.Errorf("ListTopics does not list %s", aws.ToString(arn))
	}

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: arn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:lifecycle-topic-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteTopic(ctx, &sns.DeleteTopicInput{TopicArn: arn}); err != nil {
		t.Fatal(err)
	}

	_, attributesErr := client.GetTopicAttributes(ctx, &sns.GetTopicAttributesInput{TopicArn: arn})
	_, subscriptionErr := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: sub.SubscriptionArn})
	_, byTopicErr := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: arn})

	// The messages of the last two name an ARN, which differs per run.
	golden.New(t).Assert(t.Name()+"_deleted_topic", snsErrorOf(t, attributesErr).Code)
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_deleted_subscription", snsErrorOf(t, subscriptionErr))
	golden.New(t).Assert(t.Name()+"_deleted_by_topic", snsErrorOf(t, byTopicErr).Code)

	if slices.Contains(listSNSTopicARNs(t, client), aws.ToString(arn)) {
		t.Errorf("ListTopics still lists %s", aws.ToString(arn))
	}

	if _, ok := listSNSSubscriptions(t, client)[aws.ToString(sub.SubscriptionArn)]; ok {
		t.Errorf("ListSubscriptions still lists the subscription of the deleted topic")
	}

	// A topic of the same name starts afresh.
	if _, err := client.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: arn})
	})

	golden.New(t).Assert(t.Name()+"_recreated", snsTopicAttributes(t, client, arn))

	tags, err := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	if len(tags.Tags) != 0 {
		t.Errorf("tags of the recreated topic = %v, want none", tags.Tags)
	}
}

// TestSNS_SubscriptionLifecycle reads a subscription back through every call
// that reports one, before and after it is changed and removed.
func TestSNS_SubscriptionLifecycle(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, uniqueName("lifecycle-subscription"), nil)

	const endpoint = "arn:aws:sqs:us-east-1:000000000000:lifecycle-subscription-queue"

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:   topicARN,
		Protocol:   aws.String("sqs"),
		Endpoint:   aws.String(endpoint),
		Attributes: map[string]string{"FilterPolicy": `{"color":["red"]}`, "RawMessageDelivery": "true"},
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := aws.ToString(sub.SubscriptionArn)

	golden.New(t).Assert(t.Name()+"_attributes", snsSubscriptionAttributes(t, client, topicARN, arn))

	byTopic, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(byTopic.Subscriptions) != 1 {
		t.Fatalf("ListSubscriptionsByTopic = %+v, want one subscription", byTopic.Subscriptions)
	}

	all, ok := listSNSSubscriptions(t, client)[arn]
	if !ok {
		t.Fatalf("ListSubscriptions does not list %s", arn)
	}

	for call, listed := range map[string]snstypes.Subscription{"ListSubscriptionsByTopic": byTopic.Subscriptions[0], "ListSubscriptions": all} {
		got := [...]string{
			aws.ToString(listed.SubscriptionArn), aws.ToString(listed.TopicArn),
			aws.ToString(listed.Protocol), aws.ToString(listed.Endpoint), aws.ToString(listed.Owner),
		}
		want := [...]string{arn, aws.ToString(topicARN), "sqs", endpoint, "000000000000"}

		if got != want {
			t.Errorf("%s = %v, want %v", call, got, want)
		}
	}

	if _, err := client.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
		SubscriptionArn: sub.SubscriptionArn,
		AttributeName:   aws.String("RawMessageDelivery"),
		AttributeValue:  aws.String("false"),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_updated", snsSubscriptionAttributes(t, client, topicARN, arn))

	if _, err := client.Unsubscribe(ctx, &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: sub.SubscriptionArn})
	// The message names the subscription's ARN, which differs per run.
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_unsubscribed", snsErrorOf(t, err))

	left, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := listSNSSubscriptions(t, client)[arn]; ok || len(left.Subscriptions) != 0 {
		t.Errorf("the unsubscribed subscription is still listed")
	}
}

func TestSNS_SubscribeRefusals(t *testing.T) {
	client := newSNSClient(t)
	topicARN := createSNSTestTopic(t, client, "test-subscribe-refusals-topic", nil)

	const queue = "arn:aws:sqs:us-east-1:000000000000:test-subscribe-refusals-queue"

	tests := map[string]*sns.SubscribeInput{
		"unknown_protocol": {TopicArn: topicARN, Protocol: aws.String("carrier-pigeon"), Endpoint: aws.String(queue)},
		"unknown_topic": {
			TopicArn: aws.String("arn:aws:sns:us-east-1:000000000000:test-subscribe-refusals-missing"),
			Protocol: aws.String("sqs"),
			Endpoint: aws.String(queue),
		},
		"redrive_policy_not_json": {
			TopicArn:   topicARN,
			Protocol:   aws.String("sqs"),
			Endpoint:   aws.String(queue),
			Attributes: map[string]string{"RedrivePolicy": "not json"},
		},
	}

	got := make(map[string]snsError, len(tests))

	for name, input := range tests {
		_, err := client.Subscribe(t.Context(), input)
		got[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}

// TestSNS_SubscribeAgain subscribes an endpoint twice: it keeps one
// subscription, and cannot change its attributes that way.
func TestSNS_SubscribeAgain(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, "test-subscribe-again-topic", nil)

	const endpoint = "arn:aws:sqs:us-east-1:000000000000:test-subscribe-again-queue"

	subscribe := func(attributes map[string]string) (*sns.SubscribeOutput, error) {
		return client.Subscribe(ctx, &sns.SubscribeInput{
			TopicArn: topicARN, Protocol: aws.String("sqs"), Endpoint: aws.String(endpoint), Attributes: attributes,
		})
	}

	first, err := subscribe(map[string]string{"RawMessageDelivery": "true"})
	if err != nil {
		t.Fatal(err)
	}

	for _, attributes := range []map[string]string{nil, {"RawMessageDelivery": "true", "FilterPolicyScope": "MessageAttributes"}} {
		again, err := subscribe(attributes)
		if err != nil {
			t.Fatalf("subscribing again with %v: %v", attributes, err)
		}

		if aws.ToString(again.SubscriptionArn) != aws.ToString(first.SubscriptionArn) {
			t.Errorf("subscribing again with %v made %s", attributes, aws.ToString(again.SubscriptionArn))
		}
	}

	_, err = subscribe(map[string]string{"RawMessageDelivery": "false"})
	golden.New(t).Assert(t.Name(), snsErrorOf(t, err))

	// A pending subscription is asked to confirm again.
	url, posts := newSNSHTTPEndpoint(t)

	for range 2 {
		if _, err := client.Subscribe(ctx, &sns.SubscribeInput{
			TopicArn: topicARN, Protocol: aws.String("http"), Endpoint: aws.String(url),
		}); err != nil {
			t.Fatal(err)
		}

		waitSNSHTTPPost(t, posts)
	}

	listed, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Subscriptions) != 2 {
		t.Errorf("the topic has %d subscriptions, want one to the queue and one to the URL", len(listed.Subscriptions))
	}
}

// snsQueueAttribute is a message attribute a queue received, recorded in
// goldens.
type snsQueueAttribute struct {
	DataType    string
	StringValue string
	BinaryValue []byte
}

// TestSNS_SQSDelivery publishes one message to a queue subscribed with raw
// message delivery and to one that gets the notification envelope.
func TestSNS_SQSDelivery(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, "test-sqs-delivery-topic", nil)

	const rawQueue, envelopeQueue = "test-sqs-delivery-raw-queue", "test-sqs-delivery-envelope-queue"

	rawURL := createSNSTestQueue(t, rawQueue, nil)
	subscribeSNSTestQueue(t, client, topicARN, rawQueue)

	envelopeURL := createSNSTestQueue(t, envelopeQueue, nil)

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:" + envelopeQueue),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})

	published, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: topicARN,
		Message:  aws.String("delivered"),
		Subject:  aws.String("subject"),
		MessageAttributes: map[string]snstypes.MessageAttributeValue{
			"team":  {DataType: aws.String("String"), StringValue: aws.String("infra")},
			"count": {DataType: aws.String("Number"), StringValue: aws.String("42")},
			"blob":  {DataType: aws.String("Binary"), BinaryValue: []byte{0, 1, 2}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	raw := receiveSNSTestMessages(t, rawURL, 1)[0]
	enveloped := receiveSNSTestMessages(t, envelopeURL, 1)[0]

	if got := aws.ToString(raw.Body); got != "delivered" {
		t.Errorf("raw body = %q, want the message alone", got)
	}

	attributes := map[string]snsQueueAttribute{}

	for _, name := range []string{"team", "count", "blob"} {
		attr := raw.MessageAttributes[name]
		attributes[name] = snsQueueAttribute{aws.ToString(attr.DataType), aws.ToString(attr.StringValue), attr.BinaryValue}

		if _, ok := enveloped.MessageAttributes[name]; ok {
			t.Errorf("the queue message of the envelope repeats the attribute %s", name)
		}
	}

	golden.New(t).Assert(t.Name()+"_raw_attributes", attributes)

	// SNS adds no attributes of its own to either queue message.
	if len(raw.MessageAttributes) != len(attributes) || len(enveloped.MessageAttributes) != 0 {
		t.Errorf("queue messages carry %d and %d attributes, want %d and none",
			len(raw.MessageAttributes), len(enveloped.MessageAttributes), len(attributes))
	}

	var envelope map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(enveloped.Body)), &envelope); err != nil {
		t.Fatalf("body is not an SNS notification envelope: %v\n%s", err, aws.ToString(enveloped.Body))
	}

	for name, want := range map[string]string{"MessageId": aws.ToString(published.MessageId), "TopicArn": aws.ToString(topicARN)} {
		if envelope[name] != want {
			t.Errorf("envelope %s = %v, want %q", name, envelope[name], want)
		}
	}

	link, _ := envelope["UnsubscribeURL"].(string)
	if !strings.HasSuffix(link, "/?Action=Unsubscribe&SubscriptionArn="+aws.ToString(sub.SubscriptionArn)) {
		t.Errorf("envelope UnsubscribeURL = %q, want the link of the subscription", link)
	}

	if got := followSNSLink(t, link); got.Status != http.StatusOK {
		t.Errorf("GET UnsubscribeURL = %+v", got)
	}

	if _, ok := listSNSSubscriptions(t, client)[aws.ToString(sub.SubscriptionArn)]; ok {
		t.Error("the subscription outlived its UnsubscribeURL")
	}

	timestamp, _ := envelope["Timestamp"].(string)
	if _, err := time.Parse("2006-01-02T15:04:05.000Z", timestamp); err != nil {
		t.Errorf("envelope Timestamp: %v", err)
	}

	for _, name := range []string{"MessageId", "TopicArn", "UnsubscribeURL", "Timestamp"} {
		delete(envelope, name)
	}

	golden.New(t).Assert(t.Name()+"_envelope", envelope)

	// The queue's size limit bounds what clients send to it, not a delivery.
	boundedTopic := createSNSTestTopic(t, client, "test-sqs-delivery-bounded-topic", nil)
	boundedURL := createSNSTestQueue(t, "test-sqs-delivery-bounded-queue", map[string]string{"MaximumMessageSize": "1024"})
	subscribeSNSTestQueue(t, client, boundedTopic, "test-sqs-delivery-bounded-queue")

	long := strings.Repeat("x", 2000)
	if _, err := client.Publish(ctx, &sns.PublishInput{TopicArn: boundedTopic, Message: aws.String(long)}); err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(receiveSNSTestMessages(t, boundedURL, 1)[0].Body); got != long {
		t.Errorf("the bounded queue received %d bytes, want %d", len(got), len(long))
	}
}

// TestSNS_FilterPolicy publishes to a subscription whose filter policy takes
// one color, before and after the policy is changed.
func TestSNS_FilterPolicy(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, "test-filter-policy-topic", nil)
	queueURL := createSNSTestQueue(t, "test-filter-policy-queue", nil)

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:   topicARN,
		Protocol:   aws.String("sqs"),
		Endpoint:   aws.String("arn:aws:sqs:us-east-1:000000000000:test-filter-policy-queue"),
		Attributes: map[string]string{"RawMessageDelivery": "true", "FilterPolicy": `{"color":["red"]}`},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})

	// taken publishes one message of each color and returns the body the queue
	// got, having checked that it got nothing else.
	taken := func() string {
		for _, color := range []string{"blue", "red", "green"} {
			if _, err := client.Publish(ctx, &sns.PublishInput{
				TopicArn: topicARN,
				Message:  aws.String(color),
				MessageAttributes: map[string]snstypes.MessageAttributeValue{
					"color": {DataType: aws.String("String"), StringValue: aws.String(color)},
				},
			}); err != nil {
				t.Fatal(err)
			}
		}

		messages := receiveSNSTestMessages(t, queueURL, 1)
		expectNoSNSTestMessages(t, queueURL)

		if len(messages) != 1 {
			t.Fatalf("received %d messages, want 1", len(messages))
		}

		// Deleting it keeps it from coming back to the next call.
		if _, err := newSQSClient(t).DeleteMessage(ctx, &sqs.DeleteMessageInput{
			QueueUrl:      aws.String(queueURL),
			ReceiptHandle: messages[0].ReceiptHandle,
		}); err != nil {
			t.Fatal(err)
		}

		return aws.ToString(messages[0].Body)
	}

	if got := taken(); got != "red" {
		t.Errorf("delivered %q, want red", got)
	}

	if _, err := client.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
		SubscriptionArn: sub.SubscriptionArn,
		AttributeName:   aws.String("FilterPolicy"),
		AttributeValue:  aws.String(`{"color":["blue"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	if got := taken(); got != "blue" {
		t.Errorf("delivered %q after changing the policy, want blue", got)
	}
}

// TestSNS_FilterPolicyMatching publishes to subscriptions whose policies read a
// number, an array and the body, each admitting one of the messages.
func TestSNS_FilterPolicyMatching(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, "test-filter-matching-topic", nil)

	subscriptions := []struct {
		queue      string
		attributes map[string]string
		want       string
	}{
		{
			queue:      "test-filter-matching-number",
			attributes: map[string]string{"FilterPolicy": `{"price":[{"numeric":[">",100]}]}`},
			want:       `{"car":{"color":"red"}}`,
		},
		{
			queue:      "test-filter-matching-array",
			attributes: map[string]string{"FilterPolicy": `{"colors":["green"]}`},
			want:       `{"car":{"color":"blue"}}`,
		},
		{
			queue:      "test-filter-matching-body",
			attributes: map[string]string{"FilterPolicyScope": "MessageBody", "FilterPolicy": `{"car":{"color":["red"]}}`},
			want:       `{"car":{"color":"red"}}`,
		},
	}
	queueURLs := make([]string, len(subscriptions))

	for i, tt := range subscriptions {
		queueURLs[i] = createSNSTestQueue(t, tt.queue, nil)
		tt.attributes["RawMessageDelivery"] = "true"

		sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
			TopicArn:   topicARN,
			Protocol:   aws.String("sqs"),
			Endpoint:   aws.String("arn:aws:sqs:us-east-1:000000000000:" + tt.queue),
			Attributes: tt.attributes,
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
		})
	}

	messages := map[string]map[string]snstypes.MessageAttributeValue{
		`{"car":{"color":"red"}}`:   {"price": {DataType: aws.String("Number"), StringValue: aws.String("120")}},
		`{"car":{"color":"blue"}}`:  {"colors": {DataType: aws.String("String.Array"), StringValue: aws.String(`["red","green"]`)}},
		`{"car":{"color":"green"}}`: {"price": {DataType: aws.String("Number"), StringValue: aws.String("50")}},
	}

	for message, attributes := range messages {
		if _, err := client.Publish(ctx, &sns.PublishInput{
			TopicArn:          topicARN,
			Message:           aws.String(message),
			MessageAttributes: attributes,
		}); err != nil {
			t.Fatal(err)
		}
	}

	for i, tt := range subscriptions {
		received := receiveSNSTestMessages(t, queueURLs[i], 1)
		expectNoSNSTestMessages(t, queueURLs[i])

		if len(received) != 1 || aws.ToString(received[0].Body) != tt.want {
			t.Errorf("%s received %d messages, want only %s", tt.queue, len(received), tt.want)
		}
	}
}

// TestSNS_FilterPolicyRefusals records the policies that Subscribe and
// SetSubscriptionAttributes refuse.
func TestSNS_FilterPolicyRefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, "test-filter-refusals-topic", nil)

	const endpoint = "arn:aws:sqs:us-east-1:000000000000:test-filter-refusals-queue"

	subscribe := func(attributes map[string]string) (*sns.SubscribeOutput, error) {
		return client.Subscribe(ctx, &sns.SubscribeInput{
			TopicArn: topicARN, Protocol: aws.String("sqs"), Endpoint: aws.String(endpoint), Attributes: attributes,
		})
	}

	got := make(map[string]snsError)

	for name, attributes := range map[string]map[string]string{
		"not_json":         {"FilterPolicy": `{"color":`},
		"unknown_operator": {"FilterPolicy": `{"color":[{"starts-with":"r"}]}`},
		"nested":           {"FilterPolicy": `{"car":{"color":["red"]}}`},
		"unknown_scope":    {"FilterPolicyScope": "MessageHeaders"},
		"six_keys":         {"FilterPolicy": `{"a":[1],"b":[1],"c":[1],"d":[1],"e":[1],"f":[1]}`},
		// The values under car count twice, for the level their key is at.
		"too_complex": {
			"FilterPolicyScope": "MessageBody",
			"FilterPolicy":      `{"car":{"color":[1,2,3,4,5,6,7,8]},"size":[0,1,2,3,4,5,6,7,8,9]}`,
		},
	} {
		_, err := subscribe(attributes)
		got["subscribe_"+name] = snsErrorOf(t, err)
	}

	sub, err := subscribe(map[string]string{"FilterPolicyScope": "MessageBody", "FilterPolicy": `{"car":{"color":["red"]}}`})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})

	for name, set := range map[string][2]string{
		"empty_array":            {"FilterPolicy", `{"color":[]}`},
		"scope_of_nested_policy": {"FilterPolicyScope", "MessageAttributes"},
	} {
		_, err := client.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
			SubscriptionArn: sub.SubscriptionArn,
			AttributeName:   aws.String(set[0]),
			AttributeValue:  aws.String(set[1]),
		})
		got["set_"+name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}

// snsTags returns n tags of distinct keys, each with value.
func snsTags(n int, value string) []snstypes.Tag {
	tags := make([]snstypes.Tag, 0, n)
	for i := range n {
		tags = append(tags, snstypes.Tag{Key: aws.String(fmt.Sprintf("key-%02d", i)), Value: aws.String(value)})
	}

	return tags
}

// A topic carries 50 tags: overwriting one of them stays within the limit, and
// a refused call changes none.
func TestSNS_TagLimit(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	arn := createSNSTestTopic(t, client, "test-tag-limit-topic", nil)

	tag := func(tags []snstypes.Tag) error {
		_, err := client.TagResource(ctx, &sns.TagResourceInput{ResourceArn: arn, Tags: tags})

		return err
	}

	if err := tag(snsTags(50, "old")); err != nil {
		t.Fatalf("50 tags: %v", err)
	}

	if err := tag(snsTags(1, "new")); err != nil {
		t.Fatalf("overwriting one of 50 tags: %v", err)
	}

	overwriteAndAdd := tag([]snstypes.Tag{
		{Key: aws.String("key-01"), Value: aws.String("refused")},
		{Key: aws.String("extra"), Value: aws.String("refused")},
	})

	_, create := client.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String("test-tag-limit-refused-topic"), Tags: snsTags(51, "v")})

	golden.New(t).Assert(t.Name()+"_refusals", map[string]snsError{
		"tag":    snsErrorOf(t, overwriteAndAdd),
		"create": snsErrorOf(t, create),
	})

	out, err := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	got := make(map[string]string, len(out.Tags))
	for _, tag := range out.Tags {
		got[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}

	want := make(map[string]string, 50)
	for _, tag := range snsTags(50, "old") {
		want[aws.ToString(tag.Key)] = "old"
	}

	want["key-00"] = "new"

	if len(out.Tags) != 50 || !maps.Equal(got, want) {
		t.Errorf("%d tags = %v, want %v", len(out.Tags), got, want)
	}
}

// TestSNS_PublishNumericLookingValues publishes strings the Query dispatcher
// would otherwise turn into JSON numbers and booleans.
func TestSNS_PublishNumericLookingValues(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-publish-numeric-topic", nil)
	rawQueueURL := createSNSTestQueue(t, "test-publish-numeric-raw-queue", nil)
	subscribeSNSTestQueue(t, client, topicARN, "test-publish-numeric-raw-queue")

	envelopeQueueURL := createSNSTestQueue(t, "test-publish-numeric-envelope-queue", nil)

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-publish-numeric-envelope-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})

	out, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: topicARN,
		Message:  aws.String("123"),
		Subject:  aws.String("456"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name(), out)

	for _, message := range []string{"true", "false", "0"} {
		if _, err := client.Publish(ctx, &sns.PublishInput{TopicArn: topicARN, Message: aws.String(message)}); err != nil {
			t.Fatalf("Publish(%q): %v", message, err)
		}
	}

	golden.New(t).Assert(t.Name()+"_raw", snsDeliveredFrom(receiveSNSTestMessages(t, rawQueueURL, 4)))

	type envelope struct {
		Message string `json:"Message"`
		Subject string `json:"Subject"`
	}

	envelopes := make([]envelope, 0, 4)

	for _, m := range receiveSNSTestMessages(t, envelopeQueueURL, 4) {
		var e envelope
		if err := json.Unmarshal([]byte(aws.ToString(m.Body)), &e); err != nil {
			t.Fatal(err)
		}

		envelopes = append(envelopes, e)
	}

	sort.Slice(envelopes, func(i, j int) bool { return envelopes[i].Message < envelopes[j].Message })

	golden.New(t).Assert(t.Name()+"_envelope", envelopes)
}

// TestSNS_PublishFIFO publishes to a FIFO topic: Publish and PublishBatch draw
// their sequence numbers from the same counter, and identifiers that look like
// numbers stay strings.
func TestSNS_PublishFIFO(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	const (
		topicName = "test-publish-fifo-topic.fifo"
		queueName = "test-publish-fifo-queue.fifo"
	)

	topicARN := createSNSTestTopic(t, client, topicName, map[string]string{"FifoTopic": "true"})
	queueURL := createSNSTestQueue(t, queueName, map[string]string{"FifoQueue": "true"})
	subscribeSNSTestQueue(t, client, topicARN, queueName)

	first, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn:               topicARN,
		Message:                aws.String("123"),
		MessageGroupId:         aws.String("1"),
		MessageDeduplicationId: aws.String("2"),
	})
	if err != nil {
		t.Fatal(err)
	}

	batch, err := client.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn: topicARN,
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
			{Id: aws.String("b"), Message: aws.String("batch"), MessageGroupId: aws.String("1"), MessageDeduplicationId: aws.String("3")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	second, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn:               topicARN,
		Message:                aws.String("true"),
		MessageGroupId:         aws.String("group"),
		MessageDeduplicationId: aws.String("dedup"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name()+"_first", first)
	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name()+"_batch", batch)
	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name()+"_second", second)
	golden.New(t).Assert(t.Name()+"_delivered", snsDeliveredFrom(receiveSNSTestMessages(t, queueURL, 3)))
}

// TestSNS_PublishRefusals publishes messages a standard topic refuses with the
// errors PublishBatch uses for the same faults.
func TestSNS_PublishRefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-publish-refusals-topic", nil)
	smallTopicARN := createSNSTestTopic(t, client, "test-publish-refusals-small-topic", map[string]string{"MaximumMessageSize": "1024"})
	queueURL := createSNSTestQueue(t, "test-publish-refusals-queue", nil)
	subscribeSNSTestQueue(t, client, topicARN, "test-publish-refusals-queue")

	input := func(mutate func(*sns.PublishInput)) *sns.PublishInput {
		in := &sns.PublishInput{TopicArn: topicARN, Message: aws.String("m")}
		mutate(in)

		return in
	}

	withAttr := func(name string, attr snstypes.MessageAttributeValue) *sns.PublishInput {
		return input(func(in *sns.PublishInput) {
			in.MessageAttributes = map[string]snstypes.MessageAttributeValue{name: attr}
		})
	}

	tests := map[string]*sns.PublishInput{
		"empty_message":        input(func(in *sns.PublishInput) { in.Message = aws.String("") }),
		"subject_too_long":     input(func(in *sns.PublishInput) { in.Subject = aws.String(strings.Repeat("s", 101)) }),
		"group_id_malformed":   input(func(in *sns.PublishInput) { in.MessageGroupId = aws.String("has space") }),
		"dedup_id_malformed":   input(func(in *sns.PublishInput) { in.MessageDeduplicationId = aws.String("has space") }),
		"dedup_id_on_standard": input(func(in *sns.PublishInput) { in.MessageDeduplicationId = aws.String("d") }),
		"message_too_long":     input(func(in *sns.PublishInput) { in.Message = aws.String(strings.Repeat("x", 262145)) }),
		"structure_no_default": input(func(in *sns.PublishInput) {
			in.Message = aws.String(`{"sqs":"no default"}`)
			in.MessageStructure = aws.String("json")
		}),
		"reserved_attribute": withAttr("AWS.reserved", snstypes.MessageAttributeValue{DataType: aws.String("String"), StringValue: aws.String("v")}),
		"reserved_amazon":    withAttr("Amazon.reserved", snstypes.MessageAttributeValue{DataType: aws.String("String"), StringValue: aws.String("v")}),
		"unknown_type":       withAttr("category", snstypes.MessageAttributeValue{DataType: aws.String("Boolean"), StringValue: aws.String("true")}),
		"number_not_number":  withAttr("broken", snstypes.MessageAttributeValue{DataType: aws.String("Number"), StringValue: aws.String("not-a-number")}),
		"topic_size_limit": {
			TopicArn: smallTopicARN,
			Message:  aws.String(strings.Repeat("x", 1025)),
		},
		// An attribute counts toward the size with its name, type and value.
		"topic_size_limit_with_attribute": {
			TopicArn: smallTopicARN,
			Message:  aws.String(strings.Repeat("x", 1000)),
			MessageAttributes: map[string]snstypes.MessageAttributeValue{
				"padding": {DataType: aws.String("String"), StringValue: aws.String(strings.Repeat("y", 100))},
			},
		},
		"empty_type": withAttr("untyped", snstypes.MessageAttributeValue{DataType: aws.String(""), StringValue: aws.String("v")}),
		"unknown_topic": input(func(in *sns.PublishInput) {
			in.TopicArn = aws.String("arn:aws:sns:us-east-1:000000000000:test-publish-refusals-missing")
		}),
	}

	got := make(map[string]snsError, len(tests))

	for name, in := range tests {
		_, err := client.Publish(ctx, in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		got[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)

	expectNoSNSTestMessages(t, queueURL)

	raisedTopicARN := createSNSTestTopic(t, client, "test-publish-refusals-raised-topic", map[string]string{"MaximumMessageSize": "1048576"})

	accepted := map[string]*sns.PublishInput{
		"a message of the topic's size limit":                        {TopicArn: smallTopicARN, Message: aws.String(strings.Repeat("x", 1024))},
		"a subject of 100 characters":                                input(func(in *sns.PublishInput) { in.Subject = aws.String(strings.Repeat("s", 100)) }),
		"a custom type":                                              withAttr("price", snstypes.MessageAttributeValue{DataType: aws.String("Number.float"), StringValue: aws.String("1.5")}),
		"a message over the default limit of a topic that raised it": {TopicArn: raisedTopicARN, Message: aws.String(strings.Repeat("x", 262145))},
	}

	for name, in := range accepted {
		if _, err := client.Publish(ctx, in); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestSNS_PublishFIFORefusals publishes messages a FIFO topic refuses for their
// ordering ids.
func TestSNS_PublishFIFORefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	const (
		topicName = "test-publish-fifo-refusals-topic.fifo"
		queueName = "test-publish-fifo-refusals-queue.fifo"
	)

	topicARN := createSNSTestTopic(t, client, topicName, map[string]string{"FifoTopic": "true"})
	contentTopicARN := createSNSTestTopic(t, client, "test-publish-fifo-refusals-content-topic.fifo", map[string]string{
		"FifoTopic":                 "true",
		"ContentBasedDeduplication": "true",
	})
	queueURL := createSNSTestQueue(t, queueName, map[string]string{"FifoQueue": "true"})
	subscribeSNSTestQueue(t, client, topicARN, queueName)

	input := func(group, dedup string) *sns.PublishInput {
		in := &sns.PublishInput{TopicArn: topicARN, Message: aws.String("m")}
		if group != "" {
			in.MessageGroupId = aws.String(group)
		}

		if dedup != "" {
			in.MessageDeduplicationId = aws.String(dedup)
		}

		return in
	}

	tests := map[string]*sns.PublishInput{
		"missing_group_id":       input("", "d"),
		"missing_dedup_id":       input("g", ""),
		"group_id_too_long":      input(strings.Repeat("g", 129), "d"),
		"dedup_id_too_long":      input("g", strings.Repeat("d", 129)),
		"dedup_id_not_printable": input("g", "has space"),
		"content_topic_no_group": {TopicArn: contentTopicARN, Message: aws.String("m")},
	}

	got := make(map[string]snsError, len(tests))

	for name, in := range tests {
		_, err := client.Publish(ctx, in)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		got[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)

	expectNoSNSTestMessages(t, queueURL)

	// Content-based deduplication stands in for the deduplication id.
	out, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn:       contentTopicARN,
		Message:        aws.String("implicit"),
		MessageGroupId: aws.String("g"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name()+"_content_based", out)
}

// TestSNS_TagAndUntagResource covers tag keys and values that look like
// numbers or booleans.
func TestSNS_TagAndUntagResource(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-tag-resource-topic", nil)

	if _, err := client.TagResource(ctx, &sns.TagResourceInput{
		ResourceArn: topicARN,
		Tags: []snstypes.Tag{
			{Key: aws.String("3"), Value: aws.String("0")},
			{Key: aws.String("env"), Value: aws.String("false")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	tagged, err := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tagged", tagged)

	if _, err := client.UntagResource(ctx, &sns.UntagResourceInput{
		ResourceArn: topicARN,
		TagKeys:     []string{"3"},
	}); err != nil {
		t.Fatal(err)
	}

	untagged, err := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_untagged", untagged)

	if _, err := client.UntagResource(ctx, &sns.UntagResourceInput{ResourceArn: topicARN, TagKeys: []string{"env"}}); err != nil {
		t.Fatal(err)
	}

	left, err := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(left.Tags) != 0 {
		t.Errorf("tags after removing the last one = %v, want none", left.Tags)
	}
}

// TestSNS_NumericLookingNames covers the topic name, tags and endpoint that
// the Query dispatcher would otherwise turn into JSON numbers and booleans.
func TestSNS_NumericLookingNames(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	created, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String("123"),
		Tags: []snstypes.Tag{
			{Key: aws.String("1"), Value: aws.String("2")},
			{Key: aws.String("env"), Value: aws.String("true")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: created.TopicArn})
	})

	if !strings.HasSuffix(aws.ToString(created.TopicArn), ":123") {
		t.Errorf("TopicArn = %s, want the topic name 123", aws.ToString(created.TopicArn))
	}

	tags, err := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: created.TopicArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags", tags)

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: created.TopicArn,
		Protocol: aws.String("sms"),
		Endpoint: aws.String("15551234567"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})

	subs, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: created.TopicArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("SubscriptionArn", "TopicArn", "ResultMetadata")).Assert(t.Name()+"_subscription", subs)
}

// snsError is the error code, HTTP status and message of a failed SNS call,
// recorded in goldens.
type snsError struct {
	Code       string
	HTTPStatus int
	Message    string
}

// snsErrorOf returns the details of err, which must be an SNS API error.
func snsErrorOf(t *testing.T, err error) snsError {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("no HTTP response in %v", err)
	}

	return snsError{Code: apiErr.ErrorCode(), HTTPStatus: respErr.HTTPStatusCode(), Message: apiErr.ErrorMessage()}
}

// snsConfirmationToken returns the token that confirms the subscription: the
// hex encoding of the subscription ARN. Tests that need a valid token for a
// subscription they hold the ARN of derive it here; the token a
// SubscriptionConfirmation carries is the same.
func snsConfirmationToken(subscriptionARN string) string {
	return hex.EncodeToString([]byte(subscriptionARN))
}

// createSNSTestTopic creates a topic that is deleted when the test ends.
func createSNSTestTopic(t *testing.T, client *sns.Client, name string, attrs map[string]string) *string {
	t.Helper()

	out, err := client.CreateTopic(t.Context(), &sns.CreateTopicInput{
		Name:       aws.String(name),
		Attributes: attrs,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: out.TopicArn})
	})

	return out.TopicArn
}

// createSNSTestQueue creates a queue that is deleted when the test ends and
// returns its URL.
func createSNSTestQueue(t *testing.T, name string, attrs map[string]string) string {
	t.Helper()

	client := newSQSClient(t)

	out, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName:  aws.String(name),
		Attributes: attrs,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: out.QueueUrl})
	})

	return aws.ToString(out.QueueUrl)
}

// subscribeSNSTestQueue subscribes the queue to the topic with raw message
// delivery and removes the subscription when the test ends.
func subscribeSNSTestQueue(t *testing.T, client *sns.Client, topicARN *string, queueName string) {
	t.Helper()

	sub, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
		TopicArn:   topicARN,
		Protocol:   aws.String("sqs"),
		Endpoint:   aws.String("arn:aws:sqs:us-east-1:000000000000:" + queueName),
		Attributes: map[string]string{"RawMessageDelivery": "true"},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})
}

// receiveSNSTestMessages reads messages from the queue until want have
// arrived and fails the test if they do not.
func receiveSNSTestMessages(t *testing.T, queueURL string, want int) []sqstypes.Message {
	t.Helper()

	client := newSQSClient(t)

	var got []sqstypes.Message

	for range 20 {
		out, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
			QueueUrl:              aws.String(queueURL),
			MaxNumberOfMessages:   10,
			WaitTimeSeconds:       1,
			MessageAttributeNames: []string{"All"},
			MessageSystemAttributeNames: []sqstypes.MessageSystemAttributeName{
				sqstypes.MessageSystemAttributeNameAll,
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		got = append(got, out.Messages...)

		if len(got) >= want {
			return got
		}
	}

	t.Fatalf("received %d messages from %s, want %d", len(got), queueURL, want)

	return nil
}

// expectNoSNSTestMessages fails the test if the queue holds a message.
func expectNoSNSTestMessages(t *testing.T, queueURL string) {
	t.Helper()

	out, err := newSQSClient(t).ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
		QueueUrl:        aws.String(queueURL),
		WaitTimeSeconds: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Messages) != 0 {
		t.Fatalf("queue %s holds %d unexpected messages", queueURL, len(out.Messages))
	}
}

// snsDelivered is what a queue received from a batch, recorded in goldens.
type snsDelivered struct {
	Body            string
	NumberAttribute string
	GroupID         string
}

// snsDeliveredFrom reduces received messages to the fields a batch controls,
// ordered by body.
func snsDeliveredFrom(msgs []sqstypes.Message) []snsDelivered {
	out := make([]snsDelivered, 0, len(msgs))

	for _, m := range msgs {
		d := snsDelivered{
			Body:    aws.ToString(m.Body),
			GroupID: m.Attributes[string(sqstypes.MessageSystemAttributeNameMessageGroupId)],
		}

		if attr, ok := m.MessageAttributes["count"]; ok {
			d.NumberAttribute = aws.ToString(attr.DataType) + ":" + aws.ToString(attr.StringValue)
		}

		out = append(out, d)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Body < out[j].Body })

	return out
}

func TestSNS_ConfirmSubscription(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-confirm-topic", nil)

	// The token is the one kumo posts to the endpoint in its
	// SubscriptionConfirmation.
	_, _, msg := subscribeSNSHTTPEndpoint(t, client, topicARN, nil)
	token := msg.Token
	ignore := golden.WithIgnoreFields("SubscriptionArn", "TopicArn", "Endpoint", "ResultMetadata")

	confirmed, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{
		TopicArn: topicARN,
		Token:    aws.String(token),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_confirm", confirmed)

	sub := confirmed

	listed, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{TopicArn: topicARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Subscriptions) != 1 || aws.ToString(listed.Subscriptions[0].SubscriptionArn) != aws.ToString(sub.SubscriptionArn) {
		t.Errorf("listed subscriptions = %+v, want the confirmed subscription %q", listed.Subscriptions, aws.ToString(sub.SubscriptionArn))
	}

	before, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: sub.SubscriptionArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_attributes_unauthenticated", before)

	// Confirming again with AuthenticateOnUnsubscribe protects the
	// subscription and returns the same ARN.
	again, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{
		TopicArn:                  topicARN,
		Token:                     aws.String(token),
		AuthenticateOnUnsubscribe: aws.String("true"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(again.SubscriptionArn) != aws.ToString(sub.SubscriptionArn) {
		t.Errorf("replayed SubscriptionArn = %q, want %q", aws.ToString(again.SubscriptionArn), aws.ToString(sub.SubscriptionArn))
	}

	after, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{SubscriptionArn: sub.SubscriptionArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_attributes_authenticated", after)

	// A later confirmation that does not ask for it leaves the protection.
	if _, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(token)}); err != nil {
		t.Fatal(err)
	}

	if got := snsSubscriptionAttributes(t, client, topicARN, aws.ToString(sub.SubscriptionArn))["ConfirmationWasAuthenticated"]; got != "true" {
		t.Errorf("ConfirmationWasAuthenticated = %q after confirming again, want true", got)
	}
}

func TestSNS_ConfirmSubscriptionErrors(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-confirm-errors-topic", nil)
	otherARN := createSNSTestTopic(t, client, "test-confirm-errors-other-topic", nil)

	removedEndpoint, _ := newSNSHTTPEndpoint(t)

	// ReturnSubscriptionArn gives the ARN of a subscription that is still
	// pending, which Unsubscribe needs.
	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:              topicARN,
		Protocol:              aws.String("http"),
		Endpoint:              aws.String(removedEndpoint),
		ReturnSubscriptionArn: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	token := snsConfirmationToken(aws.ToString(sub.SubscriptionArn))

	if _, err := client.Unsubscribe(ctx, &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn}); err != nil {
		t.Fatal(err)
	}

	liveEndpoint, _ := newSNSHTTPEndpoint(t)

	live, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:              topicARN,
		Protocol:              aws.String("http"),
		Endpoint:              aws.String(liveEndpoint),
		ReturnSubscriptionArn: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: live.SubscriptionArn})
	})

	tests := map[string]*sns.ConfirmSubscriptionInput{
		"unknown_topic":         {TopicArn: aws.String("arn:aws:sns:us-east-1:000000000000:test-confirm-missing"), Token: aws.String(snsConfirmationToken(aws.ToString(live.SubscriptionArn)))},
		"empty_token":           {TopicArn: topicARN, Token: aws.String("")},
		"malformed_token":       {TopicArn: topicARN, Token: aws.String("not-a-token")},
		"token_of_other_topic":  {TopicArn: otherARN, Token: aws.String(snsConfirmationToken(aws.ToString(live.SubscriptionArn)))},
		"unsubscribed_token":    {TopicArn: topicARN, Token: aws.String(token)},
		"token_not_an_arn":      {TopicArn: topicARN, Token: aws.String(snsConfirmationToken("not an arn"))},
		"numeric_looking_token": {TopicArn: topicARN, Token: aws.String("1234")},
	}

	got := make(map[string]snsError, len(tests))

	for name, input := range tests {
		_, err := client.ConfirmSubscription(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		got[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}

func TestSNS_PublishBatch(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-publish-batch-topic", nil)
	queueURL := createSNSTestQueue(t, "test-publish-batch-queue", nil)
	subscribeSNSTestQueue(t, client, topicARN, "test-publish-batch-queue")

	// Ids and bodies that look like numbers or booleans must reach the queue
	// as the strings they are.
	out, err := client.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn: topicARN,
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
			{
				Id:      aws.String("1"),
				Message: aws.String("123"),
				MessageAttributes: map[string]snstypes.MessageAttributeValue{
					"count": {DataType: aws.String("Number"), StringValue: aws.String("007")},
				},
			},
			{Id: aws.String("true"), Message: aws.String("true")},
			{Id: aws.String("text_2-b"), Message: aws.String("hello"), Subject: aws.String("subject")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name(), out)

	messageIDs := make(map[string]struct{}, len(out.Successful))
	for _, s := range out.Successful {
		messageIDs[aws.ToString(s.MessageId)] = struct{}{}
	}

	if len(messageIDs) != 3 {
		t.Errorf("distinct MessageIds = %d, want 3", len(messageIDs))
	}

	golden.New(t).Assert(t.Name()+"_delivered", snsDeliveredFrom(receiveSNSTestMessages(t, queueURL, 3)))
}

func TestSNS_PublishBatchReportsEntryFaults(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-publish-batch-faults-topic", nil)
	queueURL := createSNSTestQueue(t, "test-publish-batch-faults-queue", nil)
	subscribeSNSTestQueue(t, client, topicARN, "test-publish-batch-faults-queue")

	out, err := client.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn: topicARN,
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
			{Id: aws.String("ok"), Message: aws.String("delivered")},
			{Id: aws.String("empty"), Message: aws.String("")},
			{Id: aws.String("subject"), Message: aws.String("m"), Subject: aws.String(strings.Repeat("s", 101))},
			{Id: aws.String("structure"), Message: aws.String(`{"sqs":"no default"}`), MessageStructure: aws.String("json")},
			{Id: aws.String("dedup"), Message: aws.String("m"), MessageDeduplicationId: aws.String("d")},
			{Id: aws.String("group"), Message: aws.String("m"), MessageGroupId: aws.String("has space")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name(), out)

	golden.New(t).Assert(t.Name()+"_delivered", snsDeliveredFrom(receiveSNSTestMessages(t, queueURL, 1)))
	expectNoSNSTestMessages(t, queueURL)

	// Every entry refused is still a successful call.
	none, err := client.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn: topicARN,
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
			{Id: aws.String("a"), Message: aws.String("")},
			{Id: aws.String("b"), Message: aws.String("")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_all_refused", none)
}

// TestSNS_PublishBatchTopicSizeLimit sends batches of two messages to topics
// whose MaximumMessageSize holds one of them, or both.
func TestSNS_PublishBatchTopicSizeLimit(t *testing.T) {
	tests := map[string]struct {
		limit    string
		size     int
		wantCode string
	}{
		"lowered": {limit: "1024", size: 600, wantCode: "BatchRequestTooLong"},
		"raised":  {limit: "1048576", size: 150_000},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			client := newSNSClient(t)
			topicARN := createSNSTestTopic(t, client, "test-publish-batch-size-"+name+"-topic",
				map[string]string{"MaximumMessageSize": tt.limit})
			message := aws.String(strings.Repeat("x", tt.size))

			_, err := client.PublishBatch(t.Context(), &sns.PublishBatchInput{
				TopicArn: topicARN,
				PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
					{Id: aws.String("a"), Message: message},
					{Id: aws.String("b"), Message: message},
				},
			})

			code := ""
			if err != nil {
				code = snsErrorOf(t, err).Code
			}

			if code != tt.wantCode {
				t.Errorf("PublishBatch: error code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

func TestSNS_PublishBatchRefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	topicARN := createSNSTestTopic(t, client, "test-publish-batch-refusals-topic", nil)
	queueURL := createSNSTestQueue(t, "test-publish-batch-refusals-queue", nil)
	subscribeSNSTestQueue(t, client, topicARN, "test-publish-batch-refusals-queue")

	entry := func(id string) snstypes.PublishBatchRequestEntry {
		return snstypes.PublishBatchRequestEntry{Id: aws.String(id), Message: aws.String("m")}
	}

	withAttr := func(name string, attr snstypes.MessageAttributeValue) snstypes.PublishBatchRequestEntry {
		e := entry("bad")
		e.MessageAttributes = map[string]snstypes.MessageAttributeValue{name: attr}

		return e
	}

	tooMany := make([]snstypes.PublishBatchRequestEntry, 0, 11)
	for i := range 11 {
		tooMany = append(tooMany, entry(fmt.Sprintf("e%d", i)))
	}

	big := snstypes.PublishBatchRequestEntry{Id: aws.String("big"), Message: aws.String(strings.Repeat("x", 262145))}

	// A valid sibling accompanies the fault wherever one is involved, to show
	// that nothing of a refused batch is published.
	tests := map[string][]snstypes.PublishBatchRequestEntry{
		"empty_batch":        {},
		"too_many_entries":   tooMany,
		"invalid_entry_id":   {entry("ok"), entry("not valid")},
		"entry_id_too_long":  {entry("ok"), entry(strings.Repeat("a", 81))},
		"duplicate_entry_id": {entry("same"), entry("ok"), entry("same")},
		"batch_too_long":     {entry("ok"), big},
		"reserved_attribute": {entry("ok"), withAttr("AWS.reserved", snstypes.MessageAttributeValue{DataType: aws.String("String"), StringValue: aws.String("v")})},
		"unknown_type":       {entry("ok"), withAttr("category", snstypes.MessageAttributeValue{DataType: aws.String("Boolean"), StringValue: aws.String("true")})},
		"number_not_number":  {entry("ok"), withAttr("broken", snstypes.MessageAttributeValue{DataType: aws.String("Number"), StringValue: aws.String("not-a-number")})},
	}

	got := make(map[string]snsError, len(tests)+1)

	for name, entries := range tests {
		_, err := client.PublishBatch(ctx, &sns.PublishBatchInput{TopicArn: topicARN, PublishBatchRequestEntries: entries})
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		got[name] = snsErrorOf(t, err)
	}

	_, err := client.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn:                   aws.String("arn:aws:sns:us-east-1:000000000000:test-publish-batch-missing"),
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{entry("ok")},
	})
	if err == nil {
		t.Fatal("unknown topic: expected an error")
	}

	got["unknown_topic"] = snsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), got)

	expectNoSNSTestMessages(t, queueURL)
}

func TestSNS_PublishBatchFIFO(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	const (
		topicName = "test-publish-batch-fifo-topic.fifo"
		queueName = "test-publish-batch-fifo-queue.fifo"
	)

	topicARN := createSNSTestTopic(t, client, topicName, map[string]string{"FifoTopic": "true"})
	queueURL := createSNSTestQueue(t, queueName, map[string]string{"FifoQueue": "true"})
	subscribeSNSTestQueue(t, client, topicARN, queueName)

	fifoEntry := func(id, group, dedup string) snstypes.PublishBatchRequestEntry {
		e := snstypes.PublishBatchRequestEntry{Id: aws.String(id), Message: aws.String("body-" + id)}
		if group != "" {
			e.MessageGroupId = aws.String(group)
		}

		if dedup != "" {
			e.MessageDeduplicationId = aws.String(dedup)
		}

		return e
	}

	refusals := map[string][]snstypes.PublishBatchRequestEntry{
		"missing_group_id":       {fifoEntry("ok", "g", "d1"), fifoEntry("bad", "", "d2")},
		"missing_dedup_id":       {fifoEntry("ok", "g", "d1"), fifoEntry("bad", "g", "")},
		"group_id_too_long":      {fifoEntry("ok", "g", "d1"), fifoEntry("bad", strings.Repeat("g", 129), "d2")},
		"dedup_id_too_long":      {fifoEntry("ok", "g", "d1"), fifoEntry("bad", "g", strings.Repeat("d", 129))},
		"dedup_id_not_printable": {fifoEntry("ok", "g", "d1"), fifoEntry("bad", "g", "has space")},
	}

	got := make(map[string]snsError, len(refusals))

	for name, entries := range refusals {
		_, err := client.PublishBatch(ctx, &sns.PublishBatchInput{TopicArn: topicARN, PublishBatchRequestEntries: entries})
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		got[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_refusals", got)
	expectNoSNSTestMessages(t, queueURL)

	out, err := client.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn: topicARN,
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
			fifoEntry("a", "group-1", "dedup-a"),
			fifoEntry("b", "group-1", "dedup-b"),
			fifoEntry("c", "group-2", "dedup-c"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name(), out)
	golden.New(t).Assert(t.Name()+"_delivered", snsDeliveredFrom(receiveSNSTestMessages(t, queueURL, 3)))
}

func TestSNS_PublishBatchFIFOContentBasedDeduplication(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	const (
		topicName = "test-publish-batch-content-topic.fifo"
		queueName = "test-publish-batch-content-queue.fifo"
	)

	topicARN := createSNSTestTopic(t, client, topicName, map[string]string{
		"FifoTopic":                 "true",
		"ContentBasedDeduplication": "true",
	})
	queueURL := createSNSTestQueue(t, queueName, map[string]string{
		"FifoQueue":                 "true",
		"ContentBasedDeduplication": "true",
	})
	subscribeSNSTestQueue(t, client, topicARN, queueName)

	out, err := client.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn: topicARN,
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
			{Id: aws.String("implicit"), Message: aws.String("implicit"), MessageGroupId: aws.String("g")},
			{Id: aws.String("explicit"), Message: aws.String("explicit"), MessageGroupId: aws.String("g"), MessageDeduplicationId: aws.String("d")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata")).Assert(t.Name(), out)
	golden.New(t).Assert(t.Name()+"_delivered", snsDeliveredFrom(receiveSNSTestMessages(t, queueURL, 2)))
}

// createPagingTopics creates count topics, whose names sort after those of the
// other tests, and deletes them when the test ends.
func createPagingTopics(t *testing.T, client *sns.Client, count int) []string {
	t.Helper()

	arns := make([]string, 0, count)

	for i := range count {
		out, err := client.CreateTopic(t.Context(), &sns.CreateTopicInput{
			Name: aws.String(fmt.Sprintf("zzzz-paging-topic-%03d", i)),
		})
		if err != nil {
			t.Fatal(err)
		}

		arns = append(arns, aws.ToString(out.TopicArn))

		t.Cleanup(func() {
			_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: out.TopicArn})
		})
	}

	return arns
}

// createPagingSubscriptions subscribes count queues to the topic and returns
// the subscription ARNs.
func createPagingSubscriptions(t *testing.T, client *sns.Client, topicARN string, count int) []string {
	t.Helper()

	arns := make([]string, 0, count)

	for i := range count {
		out, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
			TopicArn: aws.String(topicARN),
			Protocol: aws.String("sqs"),
			Endpoint: aws.String(fmt.Sprintf("arn:aws:sqs:us-east-1:000000000000:zzzz-paging-%03d", i)),
		})
		if err != nil {
			t.Fatal(err)
		}

		arns = append(arns, aws.ToString(out.SubscriptionArn))

		t.Cleanup(func() {
			_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{
				SubscriptionArn: out.SubscriptionArn,
			})
		})
	}

	return arns
}

// A page holds 100 items, so each list needs more than that to issue a token.
func TestSNS_ListPagingAfterDeletion(t *testing.T) {
	client := newSNSClient(t)
	topics := createPagingTopics(t, client, 102)
	subscriptions := createPagingSubscriptions(t, client, topics[0], 103)

	unsubscribe := func(arn string) error {
		_, err := client.Unsubscribe(t.Context(), &sns.UnsubscribeInput{SubscriptionArn: aws.String(arn)})
		subscriptions = slices.DeleteFunc(subscriptions, func(left string) bool { return left == arn })

		return err
	}

	byTopic := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListSubscriptionsByTopic(t.Context(), &sns.ListSubscriptionsByTopicInput{
			TopicArn:  aws.String(topics[0]),
			NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		return snsSubscriptionARNs(out.Subscriptions), out.NextToken
	}, firstOfFollowing, subscriptions, unsubscribe)

	// The deletion above leaves 102, which still fill more than one page.
	all := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListSubscriptions(t.Context(), &sns.ListSubscriptionsInput{NextToken: token})
		if err != nil {
			t.Fatal(err)
		}

		return snsSubscriptionARNs(out.Subscriptions), out.NextToken
	}, firstOfFollowing, subscriptions, unsubscribe)

	topicList := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListTopics(t.Context(), &sns.ListTopicsInput{NextToken: token})
		if err != nil {
			t.Fatal(err)
		}

		arns := make([]string, 0, len(out.Topics))
		for _, topic := range out.Topics {
			arns = append(arns, aws.ToString(topic.TopicArn))
		}

		return arns, out.NextToken
	}, firstOfFollowing, topics, func(arn string) error {
		_, err := client.DeleteTopic(t.Context(), &sns.DeleteTopicInput{TopicArn: aws.String(arn)})

		return err
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"topics":               topicList,
		"subscriptions":        all,
		"subscriptionsByTopic": byTopic,
	})
}

// snsSubscriptionARNs returns the ARNs of the subscriptions in order.
func snsSubscriptionARNs(subscriptions []snstypes.Subscription) []string {
	arns := make([]string, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		arns = append(arns, aws.ToString(subscription.SubscriptionArn))
	}

	return arns
}
