//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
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

// callSQS posts an SQS request as written. The Go SDK leaves a zero
// DelaySeconds or VisibilityTimeout out of the request, which other SDKs send.
func callSQS(t *testing.T, action string, input map[string]any) {
	t.Helper()

	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, testEndpoint()+"/", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("X-Amz-Target", "AmazonSQS."+action)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		reply, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s: status %d: %s", action, resp.StatusCode, reply)
	}
}

func TestSQS_DelayQueue_ZeroMessageTimer(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-delivery-zero-timer", map[string]string{"DelaySeconds": "900"})

	callSQS(t, "SendMessage", map[string]any{"QueueUrl": *queueURL, "MessageBody": "single", "DelaySeconds": 0})
	callSQS(t, "SendMessageBatch", map[string]any{"QueueUrl": *queueURL, "Entries": []map[string]any{
		{"Id": "zero", "MessageBody": "batch", "DelaySeconds": 0},
		{"Id": "queue-default", "MessageBody": "delayed"},
	}})

	bodies, _ := receiveSQSBodies(t, client, queueURL)

	golden.New(t).Assert(t.Name(), bodies)
}

func TestSQS_SendMessage_DelaySecondsOutOfRange(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-delivery-timer-range", nil)

	_, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
		QueueUrl:     queueURL,
		MessageBody:  aws.String("too late"),
		DelaySeconds: 901,
	})
	golden.New(t).Assert(t.Name()+"_over", sqsErrorFields(t, err))

	batch, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: queueURL,
		Entries: []types.SendMessageBatchRequestEntry{
			{Id: aws.String("negative"), MessageBody: aws.String("too early"), DelaySeconds: -1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_batch", batch)
}

func TestSQS_FIFOQueue_MessageTimer(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-delivery-timer.fifo", map[string]string{"FifoQueue": "true"})

	_, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
		QueueUrl:               queueURL,
		MessageBody:            aws.String("refused"),
		MessageGroupId:         aws.String("group"),
		MessageDeduplicationId: aws.String("refused"),
		DelaySeconds:           5,
	})
	golden.New(t).Assert(t.Name()+"_send", sqsErrorFields(t, err))

	batch, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: queueURL,
		Entries: []types.SendMessageBatchRequestEntry{{
			Id:                     aws.String("refused"),
			MessageBody:            aws.String("refused"),
			MessageGroupId:         aws.String("group"),
			MessageDeduplicationId: aws.String("refused-batch"),
			DelaySeconds:           5,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_batch", batch)

	callSQS(t, "SendMessage", map[string]any{
		"QueueUrl": *queueURL, "MessageBody": "zero", "MessageGroupId": "group", "MessageDeduplicationId": "zero", "DelaySeconds": 0,
	})

	bodies, _ := receiveSQSBodies(t, client, queueURL)

	golden.New(t).Assert(t.Name()+"_receive", bodies)
}

// A changed queue delay affects the messages already in a FIFO queue, and not
// those in a standard queue.
func TestSQS_SetQueueAttributes_DelayOfQueuedMessages(t *testing.T) {
	client := newSQSClient(t)
	fifoURL := newSQSAttributeTestQueue(t, client, "test-delivery-redelay.fifo", map[string]string{"FifoQueue": "true", "DelaySeconds": "900"})
	standardURL := newSQSAttributeTestQueue(t, client, "test-delivery-redelay", map[string]string{"DelaySeconds": "900"})

	inputs := []*sqs.SendMessageInput{
		{QueueUrl: fifoURL, MessageBody: aws.String("fifo"), MessageGroupId: aws.String("group"), MessageDeduplicationId: aws.String("fifo")},
		{QueueUrl: standardURL, MessageBody: aws.String("standard")},
	}

	for _, input := range inputs {
		if _, err := client.SendMessage(t.Context(), input); err != nil {
			t.Fatal(err)
		}

		if _, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
			QueueUrl:   input.QueueUrl,
			Attributes: map[string]string{"DelaySeconds": "0"},
		}); err != nil {
			t.Fatal(err)
		}
	}

	fifo, _ := receiveSQSBodies(t, client, fifoURL)
	standard, _ := receiveSQSBodies(t, client, standardURL)

	golden.New(t).Assert(t.Name(), map[string][]string{"fifo": fifo, "standard": standard})
}

func TestSQS_ReceiveMessage_ZeroVisibilityTimeout(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-delivery-zero-visibility", map[string]string{"VisibilityTimeout": "900"})

	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("still visible")}); err != nil {
		t.Fatal(err)
	}

	callSQS(t, "ReceiveMessage", map[string]any{"QueueUrl": *queueURL, "VisibilityTimeout": 0})

	bodies, _ := receiveSQSBodies(t, client, queueURL)

	golden.New(t).Assert(t.Name(), bodies)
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

// AWS does not say what a long poll gets when its queue is deleted; kumo answers
// with the error for a queue that does not exist.
func TestSQS_DeleteQueue_EndsLongPoll(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-delivery-delete-polled", nil)

	results := make(chan error, 1)

	go func() {
		_, err := client.ReceiveMessage(context.Background(), &sqs.ReceiveMessageInput{
			QueueUrl:        queueURL,
			WaitTimeSeconds: 20,
		})
		results <- err
	}()

	// Give the receive time to reach the queue before deleting it.
	select {
	case err := <-results:
		t.Fatalf("ReceiveMessage returned before the queue was deleted: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	if _, err := client.DeleteQueue(t.Context(), &sqs.DeleteQueueInput{QueueUrl: queueURL}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), sqsErrorFields(t, <-results))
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
