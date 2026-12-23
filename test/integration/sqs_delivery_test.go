//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/sivchari/golden"
)

// receiveSQSBodies receives up to ten messages and returns their bodies with the
// receipt handles to act on them.
func receiveSQSBodies(t *testing.T, client *sqs.Client, queueURL *string) (bodies []string, handles []*string) {
	t.Helper()

	output, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
		QueueUrl:            queueURL,
		MaxNumberOfMessages: 10,
	})
	if err != nil {
		t.Fatal(err)
	}

	bodies = make([]string, 0, len(output.Messages))

	for _, message := range output.Messages {
		bodies = append(bodies, aws.ToString(message.Body))
		handles = append(handles, message.ReceiptHandle)
	}

	return bodies, handles
}

// releaseSQSMessage ends the visibility timeout of a received message.
func releaseSQSMessage(t *testing.T, client *sqs.Client, queueURL, receiptHandle *string) {
	t.Helper()

	if _, err := client.ChangeMessageVisibility(t.Context(), &sqs.ChangeMessageVisibilityInput{
		QueueUrl:          queueURL,
		ReceiptHandle:     receiptHandle,
		VisibilityTimeout: 0,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSQS_DeletedDeadLetterQueue_KeepsMessage(t *testing.T) {
	client := newSQSClient(t)
	dlqURL := newSQSAttributeTestQueue(t, client, "test-delivery-gone-dlq", nil)
	queueURL := newSQSAttributeTestQueue(t, client, "test-delivery-gone-source", map[string]string{
		"RedrivePolicy": `{"deadLetterTargetArn":"` + sqsQueueARN(t, client, dlqURL) + `","maxReceiveCount":1}`,
	})

	if _, err := client.DeleteQueue(t.Context(), &sqs.DeleteQueueInput{QueueUrl: dlqURL}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("kept")}); err != nil {
		t.Fatal(err)
	}

	_, handles := receiveSQSBodies(t, client, queueURL)

	for _, handle := range handles {
		releaseSQSMessage(t, client, queueURL, handle)
	}

	redelivered, _ := receiveSQSBodies(t, client, queueURL)

	golden.New(t).Assert(t.Name(), redelivered)
}

func TestSQS_FIFOQueue_RedeliveryKeepsOrder(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-delivery-order.fifo", map[string]string{"FifoQueue": "true"})

	for _, body := range []string{"1", "2", "3"} {
		if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
			QueueUrl:               queueURL,
			MessageBody:            aws.String(body),
			MessageGroupId:         aws.String("group"),
			MessageDeduplicationId: aws.String(body),
		}); err != nil {
			t.Fatal(err)
		}
	}

	_, handles := receiveSQSBodies(t, client, queueURL)

	for _, handle := range handles {
		releaseSQSMessage(t, client, queueURL, handle)
	}

	redelivered, _ := receiveSQSBodies(t, client, queueURL)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), redelivered)
}
