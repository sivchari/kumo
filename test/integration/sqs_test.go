//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newSQSClient(t *testing.T) *sqs.Client {
	t.Helper()

	return sqs.NewFromConfig(awsConfig(t), func(o *sqs.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestSQS_SendAndReceiveMessage(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-send-receive", nil)

	input := &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("Hello, SQS!")}

	sendOutput, err := client.SendMessage(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("MessageId", "MD5OfMessageBody", "SequenceNumber", "ResultMetadata")).Assert(t.Name()+"_send", sendOutput)

	for range 2 {
		if _, err := client.SendMessage(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	// Without MaxNumberOfMessages a receive takes one message and leaves the
	// others for the next.
	first, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{QueueUrl: queueURL})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("MessageId", "ReceiptHandle", "MD5OfBody", "ApproximateFirstReceiveTimestamp", "SentTimestamp", "ResultMetadata")).Assert(t.Name()+"_receive", first)

	rest, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:                    queueURL,
		MaxNumberOfMessages:         10,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameSentTimestamp},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(first.Messages) != 1 || len(rest.Messages) != 2 {
		t.Fatalf("received %d and then %d messages, want 1 and 2", len(first.Messages), len(rest.Messages))
	}

	// SentTimestamp is in epoch milliseconds.
	millis, err := strconv.ParseInt(rest.Messages[0].Attributes["SentTimestamp"], 10, 64)
	if err != nil || time.Since(time.UnixMilli(millis)).Abs() > time.Minute {
		t.Errorf("SentTimestamp = %q, want the time of the send", rest.Messages[0].Attributes["SentTimestamp"])
	}

	for _, message := range append(first.Messages, rest.Messages...) {
		if _, err := client.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: queueURL, ReceiptHandle: message.ReceiptHandle}); err != nil {
			t.Fatal(err)
		}
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_deleted", getSQSAttributes(t, client, queueURL,
		types.QueueAttributeNameApproximateNumberOfMessages, types.QueueAttributeNameApproximateNumberOfMessagesNotVisible))
}

func TestSQS_PurgeQueue(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-purge", nil)

	for range 3 {
		if _, err := client.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("purged")}); err != nil {
			t.Fatal(err)
		}
	}

	// One message is in flight when the queue is purged.
	if received := receiveOne(t, client, queueURL); len(received.Messages) != 1 {
		t.Fatalf("received %d messages, want 1", len(received.Messages))
	}

	if _, err := client.PurgeQueue(ctx, &sqs.PurgeQueueInput{QueueUrl: queueURL}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSQSAttributes(t, client, queueURL,
		types.QueueAttributeNameApproximateNumberOfMessages, types.QueueAttributeNameApproximateNumberOfMessagesNotVisible))
}

func TestSQS_GetQueueAttributes(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-attributes", map[string]string{"VisibilityTimeout": "60"})

	golden.New(t, golden.WithIgnoreFields("QueueArn", "CreatedTimestamp", "LastModifiedTimestamp", "ResultMetadata")).
		Assert(t.Name(), getSQSAttributes(t, client, queueURL, types.QueueAttributeNameAll))
}

// Terraform reads back every attribute it writes; one that is not stored shows
// up as a change on every plan.
func TestSQS_SetQueueAttributes(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-set-attributes", nil)

	if _, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
		QueueUrl: queueURL,
		Attributes: map[string]string{
			"VisibilityTimeout":             "120",
			"DelaySeconds":                  "3",
			"MaximumMessageSize":            "2048",
			"MessageRetentionPeriod":        "86400",
			"ReceiveMessageWaitTimeSeconds": "4",
		},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSQSAttributes(t, client, queueURL,
		types.QueueAttributeNameVisibilityTimeout,
		types.QueueAttributeNameDelaySeconds,
		types.QueueAttributeNameMaximumMessageSize,
		types.QueueAttributeNameMessageRetentionPeriod,
		types.QueueAttributeNameReceiveMessageWaitTimeSeconds,
	))
}

func TestSQS_QueueTags(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()

	createOutput, err := client.CreateQueue(ctx, &sqs.CreateQueueInput{
		QueueName: aws.String("test-queue-tags"),
		Tags:      map[string]string{"key1": "val1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: createOutput.QueueUrl})
	})

	listTags := func() *sqs.ListQueueTagsOutput {
		t.Helper()

		output, err := client.ListQueueTags(ctx, &sqs.ListQueueTagsInput{QueueUrl: createOutput.QueueUrl})
		if err != nil {
			t.Fatal(err)
		}

		return output
	}
	ignore := golden.WithIgnoreFields("ResultMetadata")

	golden.New(t, ignore).Assert(t.Name()+"_initial", listTags())

	if _, err := client.TagQueue(ctx, &sqs.TagQueueInput{QueueUrl: createOutput.QueueUrl, Tags: map[string]string{"key2": "val2"}}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_tagged", listTags())

	if _, err := client.UntagQueue(ctx, &sqs.UntagQueueInput{QueueUrl: createOutput.QueueUrl, TagKeys: []string{"key1"}}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_updated", listTags())
}

func TestSQS_FIFOQueue_ReceiveSystemAttributes(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-fifo-recv-attrs.fifo", map[string]string{
		"FifoQueue":                 "true",
		"ContentBasedDeduplication": "true",
	})

	// One message carries an explicit deduplication ID and the other relies on
	// content-based deduplication, so both effective IDs are reported.
	explicit, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:               queueURL,
		MessageBody:            aws.String("explicit dedup"),
		MessageGroupId:         aws.String("group1"),
		MessageDeduplicationId: aws.String("dedup-explicit"),
	})
	if err != nil {
		t.Fatal(err)
	}

	byContent, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:       queueURL,
		MessageBody:    aws.String("content based dedup"),
		MessageGroupId: aws.String("group2"),
	})
	if err != nil {
		t.Fatal(err)
	}

	earlier, ok1 := new(big.Int).SetString(aws.ToString(explicit.SequenceNumber), 10)
	later, ok2 := new(big.Int).SetString(aws.ToString(byContent.SequenceNumber), 10)

	if !ok1 || !ok2 || later.Cmp(earlier) <= 0 {
		t.Errorf("SequenceNumber went from %q to %q, want it to grow", aws.ToString(explicit.SequenceNumber), aws.ToString(byContent.SequenceNumber))
	}

	recvOutput, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:                    queueURL,
		MaxNumberOfMessages:         10,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameAll},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(recvOutput.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(recvOutput.Messages))
	}

	attributes := make([]map[string]string, 0, len(recvOutput.Messages))
	for _, m := range recvOutput.Messages {
		attributes = append(attributes, m.Attributes)
	}

	golden.New(t, golden.WithIgnoreFields(
		"SentTimestamp", "ApproximateFirstReceiveTimestamp", "SequenceNumber",
	)).Assert(t.Name(), attributes)
}

func TestSQS_FIFOQueue_SendRefusals(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-fifo-refusals.fifo", map[string]string{"FifoQueue": "true"})

	tests := []struct {
		name    string
		group   *string
		dedupID *string
	}{
		{name: "without_message_group_id", dedupID: aws.String("dedup")},
		{name: "without_deduplication_id", group: aws.String("group")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
				QueueUrl:               queueURL,
				MessageBody:            aws.String("refused"),
				MessageGroupId:         tt.group,
				MessageDeduplicationId: tt.dedupID,
			})

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
		})
	}
}

func TestSQS_DeleteMessageBatch(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-delete-batch", nil)

	for i := range 3 {
		if _, err := client.SendMessage(ctx, &sqs.SendMessageInput{
			QueueUrl:    queueURL,
			MessageBody: aws.String(fmt.Sprintf("batch delete message %d", i)),
		}); err != nil {
			t.Fatal(err)
		}
	}

	_, handles := receiveSQSBodies(t, client, queueURL)

	entries := []types.DeleteMessageBatchRequestEntry{{Id: aws.String("unknown"), ReceiptHandle: aws.String("not-a-handle")}}
	for i, handle := range handles {
		entries = append(entries, types.DeleteMessageBatchRequestEntry{Id: aws.String(fmt.Sprintf("msg%d", i)), ReceiptHandle: handle})
	}

	batchOutput, err := client.DeleteMessageBatch(ctx, &sqs.DeleteMessageBatchInput{QueueUrl: queueURL, Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), batchOutput)

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_after", getSQSAttributes(t, client, queueURL,
		types.QueueAttributeNameApproximateNumberOfMessages, types.QueueAttributeNameApproximateNumberOfMessagesNotVisible))
}

func TestSQS_QueuePolicy(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-policy", nil)

	setPolicy := func(policy string) {
		t.Helper()

		if _, err := client.SetQueueAttributes(ctx, &sqs.SetQueueAttributesInput{
			QueueUrl:   queueURL,
			Attributes: map[string]string{"Policy": policy},
		}); err != nil {
			t.Fatal(err)
		}
	}

	setPolicy(`{"Version":"2012-10-17","Statement":[{"Sid":"AllowSNS","Effect":"Allow","Principal":{"Service":"sns.amazonaws.com"},"Action":"sqs:SendMessage","Resource":"*"}]}`)

	golden.New(t, golden.WithIgnoreFields(
		"QueueArn", "CreatedTimestamp", "LastModifiedTimestamp", "ResultMetadata",
	)).Assert(t.Name(), getSQSAttributes(t, client, queueURL, types.QueueAttributeNameAll))

	// An empty value removes the policy, which is how Terraform destroys one.
	setPolicy("")

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).
		Assert(t.Name()+"_cleared", getSQSAttributes(t, client, queueURL, types.QueueAttributeNamePolicy))
}

func TestSQS_ChangeMessageVisibilityBatch(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-cmv-batch", nil)

	for _, body := range []string{"released", "held"} {
		if _, err := client.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String(body)}); err != nil {
			t.Fatal(err)
		}
	}

	bodies, handles := receiveSQSBodies(t, client, queueURL)
	entries := []types.ChangeMessageVisibilityBatchRequestEntry{
		{Id: aws.String("unknown"), ReceiptHandle: aws.String("not-a-handle")},
	}

	for i, body := range bodies {
		if body == "released" {
			entries = append(entries, types.ChangeMessageVisibilityBatchRequestEntry{Id: aws.String("release"), ReceiptHandle: handles[i]})
		}
	}

	batchOutput, err := client.ChangeMessageVisibilityBatch(ctx, &sqs.ChangeMessageVisibilityBatchInput{QueueUrl: queueURL, Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), batchOutput)

	// A released message counts as visible before anything receives it again.
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_counts", getSQSAttributes(t, client, queueURL,
		types.QueueAttributeNameApproximateNumberOfMessages, types.QueueAttributeNameApproximateNumberOfMessagesNotVisible))

	redelivered, _ := receiveSQSBodies(t, client, queueURL)
	golden.New(t).Assert(t.Name()+"_receive", redelivered)
}

// TestSQS_VisibilityTimeoutDLQRedrive checks that a message received
// maxReceiveCount times moves to the dead letter queue as the same message.
func TestSQS_VisibilityTimeoutDLQRedrive(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	dlqURL := newSQSAttributeTestQueue(t, client, "test-queue-dlq-redrive.fifo", map[string]string{"FifoQueue": "true"})
	sourceURL := newSQSAttributeTestQueue(t, client, "test-queue-redrive-source.fifo", map[string]string{
		"FifoQueue": "true",
		// A receive hides the message for no time, so the test does not wait.
		"VisibilityTimeout": "0",
		"RedrivePolicy":     `{"deadLetterTargetArn":"` + sqsQueueARN(t, client, dlqURL) + `","maxReceiveCount":"2"}`,
	})

	sent, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:                sourceURL,
		MessageBody:             aws.String("dlq-redrive-test"),
		MessageGroupId:          aws.String("group"),
		MessageDeduplicationId:  aws.String("dedup"),
		MessageAttributes:       map[string]types.MessageAttributeValue{"kind": {DataType: aws.String("String"), StringValue: aws.String("order")}},
		MessageSystemAttributes: sqsTraceHeaderAttributes(),
	})
	if err != nil {
		t.Fatal(err)
	}

	for i, want := range []int{1, 1, 0} {
		if got := len(receiveOne(t, client, sourceURL).Messages); got != want {
			t.Fatalf("receive %d returned %d messages, want %d", i+1, got, want)
		}
	}

	received, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:                    dlqURL,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameAll},
		MessageAttributeNames:       []string{"All"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(received.Messages) != 1 {
		t.Fatalf("dead letter queue returned %d messages, want 1", len(received.Messages))
	}

	moved := received.Messages[0]

	if aws.ToString(moved.MessageId) != aws.ToString(sent.MessageId) {
		t.Errorf("MessageId = %s in the dead letter queue, want %s", aws.ToString(moved.MessageId), aws.ToString(sent.MessageId))
	}

	golden.New(t).Assert(t.Name()+"_dlq_message", map[string]string{
		"Body": aws.ToString(moved.Body),
		"kind": aws.ToString(moved.MessageAttributes["kind"].StringValue),
	})

	// The copy names the queue it was moved from and counts its receives anew.
	golden.New(t, golden.WithIgnoreFields("SentTimestamp", "ApproximateFirstReceiveTimestamp", "SequenceNumber")).
		Assert(t.Name()+"_dlq_attributes", moved.Attributes)
}

func TestSQS_AddAndRemovePermission(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()

	// The queue already has a statement of its own, with a condition
	// AddPermission knows nothing about.
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-add-remove-permission", map[string]string{
		"Policy": `{"Version":"2012-10-17","Id":"mine","Statement":[{"Sid":"Existing","Effect":"Allow","Principal":{"Service":"sns.amazonaws.com"},"Action":"sqs:SendMessage","Resource":"*","Condition":{"ArnEquals":{"aws:SourceArn":"arn:aws:sns:us-east-1:000000000000:topic"}}}]}`,
	})

	policy := func() *sqs.GetQueueAttributesOutput {
		return getSQSAttributes(t, client, queueURL, types.QueueAttributeNamePolicy)
	}
	ignore := golden.WithIgnoreFields("ResultMetadata")

	if _, err := client.AddPermission(ctx, &sqs.AddPermissionInput{
		QueueUrl:      queueURL,
		Label:         aws.String("TestSharedAccess"),
		AWSAccountIds: []string{"177715257436", "111111111111"},
		Actions:       []string{"SendMessage", "ReceiveMessage"},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_after_add", policy())

	remove := func(label string) {
		t.Helper()

		if _, err := client.RemovePermission(ctx, &sqs.RemovePermissionInput{QueueUrl: queueURL, Label: aws.String(label)}); err != nil {
			t.Fatal(err)
		}
	}

	remove("TestSharedAccess")
	golden.New(t, ignore).Assert(t.Name()+"_after_remove", policy())

	// Without a statement left there is no Policy attribute.
	remove("Existing")
	golden.New(t, ignore).Assert(t.Name()+"_empty", policy())
}

func TestSQS_AddPermissionErrors(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-add-permission-errors", nil)

	add := func(label string, actions ...string) error {
		_, err := client.AddPermission(t.Context(), &sqs.AddPermissionInput{
			QueueUrl:      queueURL,
			Label:         aws.String(label),
			AWSAccountIds: []string{"111111111111"},
			Actions:       actions,
		})

		return err
	}

	// Too many actions in a single statement (limit is 7).
	assertAPIErrorCode(t, add("TooManyActions",
		"SendMessage", "ReceiveMessage", "DeleteMessage", "GetQueueAttributes",
		"GetQueueUrl", "PurgeQueue", "ChangeMessageVisibility", "ListDeadLetterSourceQueues",
	), "OverLimit")

	assertAPIErrorCode(t, add("OwnerOnly", "CreateQueue"), "InvalidParameterValue")

	if err := add("DupLabel", "SendMessage"); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, add("DupLabel", "ReceiveMessage"), "InvalidParameterValue")

	_, err := client.RemovePermission(t.Context(), &sqs.RemovePermissionInput{QueueUrl: queueURL, Label: aws.String("NoSuchLabel")})
	assertAPIErrorCode(t, err, "InvalidParameterValue")
}

func TestSQS_GetQueueAttributes_DelayedMessageIsNotAvailable(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-delayed-attributes", nil)

	if _, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:     queueURL,
		MessageBody:  aws.String("later"),
		DelaySeconds: 900,
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSQSAttributes(t, client, queueURL,
		types.QueueAttributeNameApproximateNumberOfMessages, types.QueueAttributeNameApproximateNumberOfMessagesDelayed))

	if received := receiveOne(t, client, queueURL); len(received.Messages) != 0 {
		t.Errorf("ReceiveMessage returned %d delayed messages, want 0", len(received.Messages))
	}
}

// TestSQS_QueueURLMatchesEndpoint verifies that every QueueUrl kumo returns
// points back at the address the caller reached it by, which in a container
// network is not the one kumo knows itself by.
func TestSQS_QueueURLMatchesEndpoint(t *testing.T) {
	endpoint, err := url.Parse(testEndpoint())
	if err != nil {
		t.Fatal(err)
	}

	host := "127.0.0.1"
	if endpoint.Hostname() == host {
		host = "localhost"
	}

	endpoint.Host = net.JoinHostPort(host, endpoint.Port())

	client := sqs.NewFromConfig(awsConfig(t), func(o *sqs.Options) {
		o.BaseEndpoint = aws.String(endpoint.String())
	})
	ctx := t.Context()
	queueName := "test-queue-url-endpoint"
	want := endpoint.String() + "/000000000000/" + queueName

	createOutput, err := client.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: aws.String(queueName)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: createOutput.QueueUrl})
	})

	if got := aws.ToString(createOutput.QueueUrl); got != want {
		t.Errorf("CreateQueue QueueUrl = %q, want %q", got, want)
	}

	getOutput, err := client.GetQueueUrl(ctx, &sqs.GetQueueUrlInput{QueueName: aws.String(queueName)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(getOutput.QueueUrl); got != want {
		t.Errorf("GetQueueUrl QueueUrl = %q, want %q", got, want)
	}

	listOutput, err := client.ListQueues(ctx, &sqs.ListQueuesInput{QueueNamePrefix: aws.String(queueName)})
	if err != nil {
		t.Fatal(err)
	}

	if len(listOutput.QueueUrls) != 1 || listOutput.QueueUrls[0] != want {
		t.Errorf("ListQueues QueueUrls = %q, want only %q", listOutput.QueueUrls, want)
	}
}

// TestSQS_UnknownQueueAndHandle checks the errors a client branches on when what
// it names is not there.
func TestSQS_UnknownQueueAndHandle(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-unknown-handle", nil)
	missingURL := aws.String(*queueURL + "-gone")

	getURL := func(name string) error {
		_, err := client.GetQueueUrl(t.Context(), &sqs.GetQueueUrlInput{QueueName: aws.String(name)})

		return err
	}

	tests := []struct {
		name string
		call func() error
	}{
		{name: "get_url_of_missing_queue", call: func() error { return getURL("test-queue-unknown-missing") }},
		{name: "get_url_of_name_prefix", call: func() error { return getURL("test-queue-unknown") }},
		{name: "delete_missing_queue", call: func() error {
			_, err := client.DeleteQueue(t.Context(), &sqs.DeleteQueueInput{QueueUrl: missingURL})

			return err
		}},
		{name: "delete_unknown_handle", call: func() error {
			_, err := client.DeleteMessage(t.Context(), &sqs.DeleteMessageInput{QueueUrl: queueURL, ReceiptHandle: aws.String("not-a-handle")})

			return err
		}},
		{name: "change_visibility_of_unknown_handle", call: func() error {
			_, err := client.ChangeMessageVisibility(t.Context(), &sqs.ChangeMessageVisibilityInput{QueueUrl: queueURL, ReceiptHandle: aws.String("not-a-handle")})

			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			golden.New(t).Assert(t.Name(), sqsErrorWithStatus(t, err))
		})
	}
}

// TestSQS_BatchRefusals checks the requests AWS refuses as a whole, and an
// entry it refuses alone.
func TestSQS_BatchRefusals(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-batch-refusals", nil)

	send := func(entries ...types.SendMessageBatchRequestEntry) error {
		_, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{QueueUrl: queueURL, Entries: entries})

		return err
	}
	entry := func(id string) types.SendMessageBatchRequestEntry {
		return types.SendMessageBatchRequestEntry{Id: aws.String(id), MessageBody: aws.String("body")}
	}

	eleven := make([]types.SendMessageBatchRequestEntry, 0, 11)
	deletes := make([]types.DeleteMessageBatchRequestEntry, 0, 11)

	for i := range 11 {
		id := aws.String("e" + strconv.Itoa(i))
		eleven = append(eleven, entry(*id))
		deletes = append(deletes, types.DeleteMessageBatchRequestEntry{Id: id, ReceiptHandle: aws.String("handle")})
	}

	tests := []struct {
		name string
		call func() error
	}{
		{name: "send_no_entries", call: func() error { return send([]types.SendMessageBatchRequestEntry{}...) }},
		{name: "send_eleven_entries", call: func() error { return send(eleven...) }},
		{name: "send_duplicate_ids", call: func() error { return send(entry("same"), entry("same")) }},
		{name: "delete_eleven_entries", call: func() error {
			_, err := client.DeleteMessageBatch(t.Context(), &sqs.DeleteMessageBatchInput{QueueUrl: queueURL, Entries: deletes})

			return err
		}},
		{name: "send_empty_body", call: func() error {
			_, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("")})

			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			golden.New(t).Assert(t.Name(), sqsErrorFields(t, tt.call()))
		})
	}

	output, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: queueURL,
		Entries:  []types.SendMessageBatchRequestEntry{{Id: aws.String("empty"), MessageBody: aws.String("")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_entry_without_body", output)
}

const sqsTestTraceHeader = "Root=1-5759e988-bd862e3fe1be46a994272793;Parent=53995c3f42cd8ad8;Sampled=1"

func sqsTraceHeaderAttributes() map[string]types.MessageSystemAttributeValue {
	return map[string]types.MessageSystemAttributeValue{
		string(types.MessageSystemAttributeNameForSendsAWSTraceHeader): {
			DataType:    aws.String("String"),
			StringValue: aws.String(sqsTestTraceHeader),
		},
	}
}

func TestSQS_SendMessage_SystemAttributes(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-system-attributes", nil)

	// The SDK verifies MD5OfMessageSystemAttributes against its own checksum, so
	// a successful send also proves the algorithm matches AWS.
	sendOutput, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:                queueURL,
		MessageBody:             aws.String("traced message"),
		MessageSystemAttributes: sqsTraceHeaderAttributes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("MessageId", "MD5OfMessageBody", "ResultMetadata")).Assert(t.Name()+"_send", sendOutput)

	receiveOutput, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:                    queueURL,
		MaxNumberOfMessages:         1,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameAWSTraceHeader},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(receiveOutput.Messages) != 1 {
		t.Fatalf("ReceiveMessage returned %d messages, want 1", len(receiveOutput.Messages))
	}

	msg := receiveOutput.Messages[0]

	// Only the trace header is compared so the other system attributes, which
	// depend on the requested names, do not tie this golden to filtering.
	golden.New(t).Assert(t.Name()+"_receive", map[string]string{
		"Body":           aws.ToString(msg.Body),
		"AWSTraceHeader": msg.Attributes[string(types.MessageSystemAttributeNameAWSTraceHeader)],
	})
}

func TestSQS_SendMessageBatch_SystemAttributes(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-batch-system-attributes", nil)

	batchOutput, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: queueURL,
		Entries: []types.SendMessageBatchRequestEntry{
			{
				Id:                      aws.String("traced"),
				MessageBody:             aws.String("traced batch message"),
				MessageAttributes:       map[string]types.MessageAttributeValue{"kind": {DataType: aws.String("String"), StringValue: aws.String("order")}},
				MessageSystemAttributes: sqsTraceHeaderAttributes(),
			},
			{
				Id:          aws.String("plain"),
				MessageBody: aws.String("plain batch message"),
			},
			{
				Id:          aws.String("unsupported"),
				MessageBody: aws.String("unsupported system attribute"),
				MessageSystemAttributes: map[string]types.MessageSystemAttributeValue{
					"NotSupported": {DataType: aws.String("String"), StringValue: aws.String("v")},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("MessageId", "MD5OfMessageBody", "ResultMetadata")).Assert(t.Name(), batchOutput)

	received, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
		QueueUrl:              queueURL,
		MaxNumberOfMessages:   10,
		MessageAttributeNames: []string{"All"},
	})
	if err != nil {
		t.Fatal(err)
	}

	kinds := make(map[string]string, len(received.Messages))
	for _, message := range received.Messages {
		kinds[aws.ToString(message.Body)] = aws.ToString(message.MessageAttributes["kind"].StringValue)
	}

	golden.New(t).Assert(t.Name()+"_receive", kinds)
}

func TestSQS_SendMessage_InvalidSystemAttributes(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-invalid-system-attributes", nil)

	tests := []struct {
		name  string
		attrs map[string]types.MessageSystemAttributeValue
	}{
		{
			name:  "unsupported_name",
			attrs: map[string]types.MessageSystemAttributeValue{"NotSupported": {DataType: aws.String("String"), StringValue: aws.String("v")}},
		},
		{
			name:  "binary_type",
			attrs: map[string]types.MessageSystemAttributeValue{"AWSTraceHeader": {DataType: aws.String("Binary"), BinaryValue: []byte("v")}},
		},
		{
			name:  "empty_value",
			attrs: map[string]types.MessageSystemAttributeValue{"AWSTraceHeader": {DataType: aws.String("String"), StringValue: aws.String("")}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
				QueueUrl:                queueURL,
				MessageBody:             aws.String("body"),
				MessageSystemAttributes: tt.attrs,
			})

			var apiErr smithy.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected an API error, got %v", err)
			}

			golden.New(t).Assert(t.Name(), map[string]string{
				"Code":    apiErr.ErrorCode(),
				"Message": apiErr.ErrorMessage(),
			})
		})
	}
}

func TestSQS_ListQueuesPaging(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	prefix := aws.String("paging-boundary-")

	for _, suffix := range []string{"c", "a", "b"} {
		out, err := client.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: aws.String(*prefix + suffix)})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: out.QueueUrl})
		})
	}

	list := func(t *testing.T, limit int32, token *string) ([]string, *string, bool) {
		t.Helper()

		input := &sqs.ListQueuesInput{QueueNamePrefix: prefix, NextToken: token}
		if limit > 0 {
			input.MaxResults = aws.Int32(limit)
		}

		out, err := client.ListQueues(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		names := make([]string, 0, len(out.QueueUrls))
		for _, url := range out.QueueUrls {
			names = append(names, path.Base(url))
		}

		return names, out.NextToken, out.NextToken != nil
	}

	unsized, unsizedNext, _ := list(t, 0, nil)

	golden.New(t).Assert(t.Name(), map[string]any{
		"boundary":         pageAroundEnd(t, list, 3),
		"withoutMax":       strings.Join(unsized, ","),
		"withoutMaxNoNext": unsizedNext == nil,
	})

	for _, input := range []*sqs.ListQueuesInput{
		{MaxResults: aws.Int32(0)},
		{MaxResults: aws.Int32(1001)},
		{MaxResults: aws.Int32(1), NextToken: aws.String("not-a-token")},
	} {
		_, err := client.ListQueues(ctx, input)
		assertAPIErrorCode(t, err, "InvalidParameterValue")
	}
}
