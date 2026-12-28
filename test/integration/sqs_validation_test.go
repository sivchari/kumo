//go:build integration

package integration

import (
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// TestSQS_MissingQueue_IsTheModeledError checks that a caller can tell a missing
// queue by its type, which "create it if it is not there" code does.
func TestSQS_MissingQueue_IsTheModeledError(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-missing-type", nil)

	var missing *types.QueueDoesNotExist

	_, err := client.GetQueueUrl(t.Context(), &sqs.GetQueueUrlInput{QueueName: aws.String("test-queue-missing-type-gone")})
	if !errors.As(err, &missing) {
		t.Errorf("GetQueueUrl error = %v, want the modeled QueueDoesNotExist", err)
	}

	// A batch sent to a queue that is not there fails as a whole.
	_, err = client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: aws.String(*queueURL + "-gone"),
		Entries:  []types.SendMessageBatchRequestEntry{{Id: aws.String("one"), MessageBody: aws.String("body")}},
	})
	if !errors.As(err, &missing) {
		t.Errorf("SendMessageBatch error = %v, want the modeled QueueDoesNotExist", err)
	}
}

// TestSQS_DeleteMessage_EarlierReceiptHandle checks a consumer that outlived its
// visibility timeout: it deletes with the handle it has, and SQS takes it.
func TestSQS_DeleteMessage_EarlierReceiptHandle(t *testing.T) {
	client := newSQSClient(t)
	// A receive hides the message for no time, so the test does not wait.
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-earlier-handle", map[string]string{"VisibilityTimeout": "0"})

	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("slow")}); err != nil {
		t.Fatal(err)
	}

	first := receiveOne(t, client, queueURL)
	second := receiveOne(t, client, queueURL)

	// The second delete repeats one that already took the message.
	for _, handle := range []*string{first.Messages[0].ReceiptHandle, second.Messages[0].ReceiptHandle} {
		if _, err := client.DeleteMessage(t.Context(), &sqs.DeleteMessageInput{QueueUrl: queueURL, ReceiptHandle: handle}); err != nil {
			t.Fatal(err)
		}
	}

	if left := receiveOne(t, client, queueURL).Messages; len(left) != 0 {
		t.Errorf("received %d messages after the delete, want none", len(left))
	}
}
