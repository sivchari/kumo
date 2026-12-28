//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/sivchari/golden"
)

// sendFIFO sends one message to a FIFO queue and fails the test on error.
func sendFIFO(t *testing.T, client *sqs.Client, queueURL *string, group, dedupID string) *sqs.SendMessageOutput {
	t.Helper()

	output, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
		QueueUrl:               queueURL,
		MessageBody:            aws.String("payload"),
		MessageGroupId:         aws.String(group),
		MessageDeduplicationId: aws.String(dedupID),
	})
	if err != nil {
		t.Fatal(err)
	}

	return output
}

// receiveOne receives at most one message without waiting.
func receiveOne(t *testing.T, client *sqs.Client, queueURL *string) *sqs.ReceiveMessageOutput {
	t.Helper()

	output, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
		QueueUrl:            queueURL,
		MaxNumberOfMessages: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	return output
}

// requireSameMessage reports an error unless got is an acknowledgement of the message first.
func requireSameMessage(t *testing.T, stage string, first, got *sqs.SendMessageOutput) {
	t.Helper()

	if aws.ToString(got.MessageId) != aws.ToString(first.MessageId) {
		t.Errorf("%s: MessageId = %s, want the original %s", stage, aws.ToString(got.MessageId), aws.ToString(first.MessageId))
	}

	if aws.ToString(got.SequenceNumber) != aws.ToString(first.SequenceNumber) {
		t.Errorf("%s: SequenceNumber = %s, want the original %s", stage, aws.ToString(got.SequenceNumber), aws.ToString(first.SequenceNumber))
	}
}

// TestSQS_FIFOQueue_DeduplicationAfterReceiveAndDelete covers "Amazon SQS continues
// to keep track of the message deduplication ID even after the message is received
// and deleted": a resend inside the interval is acknowledged with the original
// MessageId and is never delivered.
func TestSQS_FIFOQueue_DeduplicationAfterReceiveAndDelete(t *testing.T) {
	client := newSQSClient(t)
	ignore := golden.WithIgnoreFields("MessageId", "SequenceNumber", "ReceiptHandle", "ResultMetadata")
	queueURL := newSQSAttributeTestQueue(t, client, "test-dedup-after-delete.fifo", map[string]string{"FifoQueue": "true"})

	first := sendFIFO(t, client, queueURL, "group-1", "dedup-1")

	// The message is in flight: it is neither in the queue nor deleted.
	received := receiveOne(t, client, queueURL)
	if len(received.Messages) != 1 {
		t.Fatalf("received %d messages, want 1", len(received.Messages))
	}

	requireSameMessage(t, "resend while in flight", first, sendFIFO(t, client, queueURL, "group-1", "dedup-1"))

	if _, err := client.DeleteMessage(t.Context(), &sqs.DeleteMessageInput{QueueUrl: queueURL, ReceiptHandle: received.Messages[0].ReceiptHandle}); err != nil {
		t.Fatal(err)
	}

	duplicate := sendFIFO(t, client, queueURL, "group-1", "dedup-1")
	requireSameMessage(t, "resend after delete", first, duplicate)
	golden.New(t, ignore).Assert(t.Name()+"_duplicate", duplicate)

	// At the default queue scope the ID is remembered across message groups.
	requireSameMessage(t, "resend in another group", first, sendFIFO(t, client, queueURL, "group-2", "dedup-1"))

	// The duplicate was acknowledged, not delivered.
	golden.New(t, ignore).Assert(t.Name()+"_receive", receiveOne(t, client, queueURL))

	// A different deduplication ID is a new message.
	other := sendFIFO(t, client, queueURL, "group-1", "dedup-2")
	if aws.ToString(other.MessageId) == aws.ToString(first.MessageId) {
		t.Errorf("a new deduplication ID returned the original MessageId %s", aws.ToString(other.MessageId))
	}

	// The batch form answers a duplicate the same way.
	batch, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: queueURL,
		Entries: []types.SendMessageBatchRequestEntry{
			{Id: aws.String("duplicate"), MessageBody: aws.String("payload"), MessageGroupId: aws.String("group-1"), MessageDeduplicationId: aws.String("dedup-1")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(batch.Successful) != 1 || aws.ToString(batch.Successful[0].MessageId) != aws.ToString(first.MessageId) {
		t.Errorf("batch duplicate = %+v, want the original MessageId %s", batch.Successful, aws.ToString(first.MessageId))
	}

	golden.New(t, ignore).Assert(t.Name()+"_batch", batch)
}

// TestSQS_FIFOQueue_ReceiveRequestAttemptID checks a consumer that lost the
// response of a receive: retrying it hands over the same delivery, although the
// message is still hidden.
func TestSQS_FIFOQueue_ReceiveRequestAttemptID(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-receive-attempt.fifo", map[string]string{"FifoQueue": "true"})

	sendFIFO(t, client, queueURL, "group-1", "one")

	receive := func() []types.Message {
		output, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: queueURL, ReceiveRequestAttemptId: aws.String("attempt-1")})
		if err != nil {
			t.Fatal(err)
		}

		return output.Messages
	}

	first, retried := receive(), receive()
	if len(first) != 1 || len(retried) != 1 {
		t.Fatalf("received %d messages and %d on the retry, want 1 and 1", len(first), len(retried))
	}

	if got, want := aws.ToString(retried[0].ReceiptHandle), aws.ToString(first[0].ReceiptHandle); got != want {
		t.Errorf("retry returned receipt handle %s, want %s", got, want)
	}
}

// TestSQS_FIFOQueue_DeduplicationAfterDelete_MessageGroupScope checks that a
// resend after delete is judged per group when DeduplicationScope is messageGroup.
func TestSQS_FIFOQueue_DeduplicationAfterDelete_MessageGroupScope(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-dedup-after-delete-scope.fifo", map[string]string{
		"FifoQueue":          "true",
		"DeduplicationScope": "messageGroup",
	})

	first := sendFIFO(t, client, queueURL, "group-1", "shared-id")

	received := receiveOne(t, client, queueURL)
	if len(received.Messages) != 1 {
		t.Fatalf("received %d messages, want 1", len(received.Messages))
	}

	if _, err := client.DeleteMessage(t.Context(), &sqs.DeleteMessageInput{QueueUrl: queueURL, ReceiptHandle: received.Messages[0].ReceiptHandle}); err != nil {
		t.Fatal(err)
	}

	// The same group still remembers the ID.
	requireSameMessage(t, "same group", first, sendFIFO(t, client, queueURL, "group-1", "shared-id"))

	// Another group does not: the same ID there is a new message.
	otherGroup := sendFIFO(t, client, queueURL, "group-2", "shared-id")
	if aws.ToString(otherGroup.MessageId) == aws.ToString(first.MessageId) {
		t.Errorf("another group returned the original MessageId %s", aws.ToString(otherGroup.MessageId))
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSQSAttributes(t, client, queueURL, types.QueueAttributeNameApproximateNumberOfMessages))
}
