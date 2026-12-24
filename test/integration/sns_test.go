//go:build integration

package integration

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

func TestSNS_CreateAndDeleteTopic(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-topic-create-delete"

	// Create topic.
	createOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("TopicArn", "ResultMetadata")).Assert(t.Name()+"_create", createOutput)

	// Delete topic.
	_, err = client.DeleteTopic(ctx, &sns.DeleteTopicInput{
		TopicArn: createOutput.TopicArn,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSNS_ListTopics(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-topic-list"

	// Create topic.
	createOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: createOutput.TopicArn,
		})
	})

	// List topics.
	listOutput, err := client.ListTopics(ctx, &sns.ListTopicsInput{})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, topic := range listOutput.Topics {
		if topic.TopicArn != nil && *topic.TopicArn == *createOutput.TopicArn {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("topic %s not found in list", *createOutput.TopicArn)
	}
}

func TestSNS_SubscribeAndUnsubscribe(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-topic-subscribe"

	// Create topic.
	createOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: createOutput.TopicArn,
		})
	})

	// Subscribe.
	subscribeOutput, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: createOutput.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("SubscriptionArn", "ResultMetadata")).Assert(t.Name()+"_subscribe", subscribeOutput)

	// Unsubscribe.
	_, err = client.Unsubscribe(ctx, &sns.UnsubscribeInput{
		SubscriptionArn: subscribeOutput.SubscriptionArn,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSNS_ListSubscriptions(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-topic-list-subs"

	// Create topic.
	createOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: createOutput.TopicArn,
		})
	})

	// Subscribe.
	subscribeOutput, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: createOutput.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{
			SubscriptionArn: subscribeOutput.SubscriptionArn,
		})
	})

	// List subscriptions.
	listOutput, err := client.ListSubscriptions(ctx, &sns.ListSubscriptionsInput{})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, sub := range listOutput.Subscriptions {
		if sub.SubscriptionArn != nil && *sub.SubscriptionArn == *subscribeOutput.SubscriptionArn {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("subscription %s not found in list", *subscribeOutput.SubscriptionArn)
	}
}

func TestSNS_ListSubscriptionsByTopic(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-topic-list-subs-by-topic"

	// Create topic.
	createOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: createOutput.TopicArn,
		})
	})

	// Subscribe.
	subscribeOutput, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: createOutput.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{
			SubscriptionArn: subscribeOutput.SubscriptionArn,
		})
	})

	// List subscriptions by topic.
	listOutput, err := client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{
		TopicArn: createOutput.TopicArn,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("SubscriptionArn", "TopicArn", "ResultMetadata")).Assert(t.Name(), listOutput)
}

func TestSNS_Publish(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-topic-publish"
	message := "Hello, SNS!"

	// Create topic.
	createOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: createOutput.TopicArn,
		})
	})

	// Publish message.
	publishOutput, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: createOutput.TopicArn,
		Message:  aws.String(message),
		Subject:  aws.String("Test Subject"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("MessageId", "SequenceNumber", "ResultMetadata")).Assert(t.Name(), publishOutput)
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
		"unknown_type":       withAttr("category", snstypes.MessageAttributeValue{DataType: aws.String("Boolean"), StringValue: aws.String("true")}),
		"number_not_number":  withAttr("broken", snstypes.MessageAttributeValue{DataType: aws.String("Number"), StringValue: aws.String("not-a-number")}),
		"topic_size_limit": {
			TopicArn: smallTopicARN,
			Message:  aws.String(strings.Repeat("x", 1025)),
		},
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

	// A message at the limit is accepted.
	if _, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: smallTopicARN,
		Message:  aws.String(strings.Repeat("x", 1024)),
	}); err != nil {
		t.Fatalf("message of the topic's size limit: %v", err)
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

func TestSNS_CreateTopicIdempotent(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-topic-idempotent"

	// Create topic first time.
	createOutput1, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: createOutput1.TopicArn,
		})
	})

	// Create topic second time (should return the same ARN).
	createOutput2, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if *createOutput1.TopicArn != *createOutput2.TopicArn {
		t.Errorf("topic ARN mismatch: first %s, second %s",
			*createOutput1.TopicArn, *createOutput2.TopicArn)
	}
}

func TestSNS_GetSubscriptionAttributes(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-get-sub-attrs"

	// Create topic.
	topicOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: topicOutput.TopicArn,
		})
	})

	// Subscribe with SQS protocol.
	subOutput, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicOutput.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{
			SubscriptionArn: subOutput.SubscriptionArn,
		})
	})

	// GetSubscriptionAttributes.
	getOutput, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{
		SubscriptionArn: subOutput.SubscriptionArn,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(
		"SubscriptionArn", "TopicArn", "ResultMetadata",
	)).Assert(t.Name(), getOutput)
}

func TestSNS_SetSubscriptionAttributes(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicName := "test-set-sub-attrs"

	topicOutput, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: topicOutput.TopicArn,
		})
	})

	subOutput, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicOutput.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-queue-attrs"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{
			SubscriptionArn: subOutput.SubscriptionArn,
		})
	})

	// Set RawMessageDelivery attribute.
	_, err = client.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
		SubscriptionArn: subOutput.SubscriptionArn,
		AttributeName:   aws.String("RawMessageDelivery"),
		AttributeValue:  aws.String("true"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// GetSubscriptionAttributes should reflect the change.
	getOutput, err := client.GetSubscriptionAttributes(ctx, &sns.GetSubscriptionAttributesInput{
		SubscriptionArn: subOutput.SubscriptionArn,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(
		"SubscriptionArn", "TopicArn", "ResultMetadata",
	)).Assert(t.Name(), getOutput)
}

// TestSNS_RawMessageDeliveryForwardsAttributes verifies that, with
// RawMessageDelivery enabled, a message published with MessageAttributes
// arrives at the subscribed SQS queue as native SQS MessageAttributes
// (not wrapped in the SNS notification envelope).
func TestSNS_RawMessageDeliveryForwardsAttributes(t *testing.T) {
	snsClient := newSNSClient(t)
	sqsClient := newSQSClient(t)
	ctx := t.Context()

	topicName := "test-raw-delivery-topic"
	queueName := "test-raw-delivery-queue"

	topicOutput, err := snsClient.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = snsClient.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: topicOutput.TopicArn,
		})
	})

	createQueueOutput, err := sqsClient.CreateQueue(ctx, &sqs.CreateQueueInput{
		QueueName: aws.String(queueName),
	})
	if err != nil {
		t.Fatal(err)
	}

	queueURL := *createQueueOutput.QueueUrl

	t.Cleanup(func() {
		_, _ = sqsClient.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{
			QueueUrl: aws.String(queueURL),
		})
	})

	queueARN := "arn:aws:sqs:us-east-1:000000000000:" + queueName

	subOutput, err := snsClient.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicOutput.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String(queueARN),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = snsClient.Unsubscribe(context.Background(), &sns.UnsubscribeInput{
			SubscriptionArn: subOutput.SubscriptionArn,
		})
	})

	if _, err := snsClient.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
		SubscriptionArn: subOutput.SubscriptionArn,
		AttributeName:   aws.String("RawMessageDelivery"),
		AttributeValue:  aws.String("true"),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = snsClient.Publish(ctx, &sns.PublishInput{
		TopicArn: topicOutput.TopicArn,
		Message:  aws.String("raw delivery test"),
		MessageAttributes: map[string]snstypes.MessageAttributeValue{
			"team": {DataType: aws.String("String"), StringValue: aws.String("infra")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var recvOutput *sqs.ReceiveMessageOutput

	for range 10 {
		recvOutput, err = sqsClient.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:              aws.String(queueURL),
			WaitTimeSeconds:       1,
			MessageAttributeNames: []string{"All"},
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(recvOutput.Messages) > 0 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	if len(recvOutput.Messages) == 0 {
		t.Fatal("expected raw-delivered message on the SQS queue, but no message received")
	}

	msg := recvOutput.Messages[0]

	if aws.ToString(msg.Body) != "raw delivery test" {
		t.Errorf("Body = %q, want the raw message body (no SNS envelope), got %q", "raw delivery test", aws.ToString(msg.Body))
	}

	attr, ok := msg.MessageAttributes["team"]
	if !ok {
		t.Fatalf("expected MessageAttributes[team] to be forwarded, got %v", msg.MessageAttributes)
	}

	if aws.ToString(attr.StringValue) != "infra" {
		t.Errorf("MessageAttributes[team].StringValue = %q, want %q", aws.ToString(attr.StringValue), "infra")
	}
}

// snsNotificationEnvelope mirrors the JSON envelope kumo wraps messages in
// when delivering to SQS without RawMessageDelivery.
type snsNotificationEnvelope struct {
	TopicArn       string `json:"TopicArn"`
	Message        string `json:"Message"`
	UnsubscribeURL string `json:"UnsubscribeURL"`
}

// TestSNS_EnvelopeDeliveryUnsubscribeURLUsesSubscriptionARN verifies that,
// without RawMessageDelivery, the SNS notification envelope delivered to
// SQS carries an UnsubscribeURL identifying the subscription, not the
// topic (https://docs.aws.amazon.com/sns/latest/dg/sns-message-and-json-formats.html).
func TestSNS_EnvelopeDeliveryUnsubscribeURLUsesSubscriptionARN(t *testing.T) {
	snsClient := newSNSClient(t)
	sqsClient := newSQSClient(t)
	ctx := t.Context()

	topicName := "test-envelope-unsubscribe-topic"
	queueName := "test-envelope-unsubscribe-queue"

	topicOutput, err := snsClient.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(topicName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = snsClient.DeleteTopic(context.Background(), &sns.DeleteTopicInput{
			TopicArn: topicOutput.TopicArn,
		})
	})

	createQueueOutput, err := sqsClient.CreateQueue(ctx, &sqs.CreateQueueInput{
		QueueName: aws.String(queueName),
	})
	if err != nil {
		t.Fatal(err)
	}

	queueURL := *createQueueOutput.QueueUrl

	t.Cleanup(func() {
		_, _ = sqsClient.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{
			QueueUrl: aws.String(queueURL),
		})
	})

	queueARN := "arn:aws:sqs:us-east-1:000000000000:" + queueName

	subOutput, err := snsClient.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicOutput.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String(queueARN),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = snsClient.Unsubscribe(context.Background(), &sns.UnsubscribeInput{
			SubscriptionArn: subOutput.SubscriptionArn,
		})
	})

	// RawMessageDelivery is left at its default (disabled), so the message
	// arrives wrapped in the SNS notification envelope.
	if _, err := snsClient.Publish(ctx, &sns.PublishInput{
		TopicArn: topicOutput.TopicArn,
		Message:  aws.String("envelope delivery test"),
	}); err != nil {
		t.Fatal(err)
	}

	var recvOutput *sqs.ReceiveMessageOutput

	for range 10 {
		recvOutput, err = sqsClient.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:        aws.String(queueURL),
			WaitTimeSeconds: 1,
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(recvOutput.Messages) > 0 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	if len(recvOutput.Messages) == 0 {
		t.Fatal("expected enveloped message on the SQS queue, but no message received")
	}

	var envelope snsNotificationEnvelope
	if err := json.Unmarshal([]byte(aws.ToString(recvOutput.Messages[0].Body)), &envelope); err != nil {
		t.Fatalf("body is not an SNS notification envelope: %v\n%s", err, aws.ToString(recvOutput.Messages[0].Body))
	}

	if envelope.TopicArn != aws.ToString(topicOutput.TopicArn) {
		t.Errorf("envelope.TopicArn = %q, want %q", envelope.TopicArn, aws.ToString(topicOutput.TopicArn))
	}

	wantURL := "https://sns.us-east-1.amazonaws.com/?Action=Unsubscribe&SubscriptionArn=" + aws.ToString(subOutput.SubscriptionArn)
	if envelope.UnsubscribeURL != wantURL {
		t.Errorf("envelope.UnsubscribeURL = %q, want %q", envelope.UnsubscribeURL, wantURL)
	}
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
