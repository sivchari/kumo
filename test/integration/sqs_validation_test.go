//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/sivchari/golden"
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

// TestSQS_BatchRefusals_Entries checks the rules the entries of a batch must
// meet together.
func TestSQS_BatchRefusals_Entries(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-batch-entries", nil)

	_, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: queueURL,
		Entries:  []types.SendMessageBatchRequestEntry{{Id: aws.String("bad id!"), MessageBody: aws.String("body")}},
	})
	golden.New(t).Assert(t.Name()+"_invalid_id", sqsErrorFields(t, err))

	same := types.ChangeMessageVisibilityBatchRequestEntry{Id: aws.String("same"), ReceiptHandle: aws.String("handle")}
	_, err = client.ChangeMessageVisibilityBatch(t.Context(), &sqs.ChangeMessageVisibilityBatchInput{
		QueueUrl: queueURL,
		Entries:  []types.ChangeMessageVisibilityBatchRequestEntry{same, same},
	})
	golden.New(t).Assert(t.Name()+"_visibility_duplicate_ids", sqsErrorFields(t, err))
}

// TestSQS_OutOfRangeParameters checks values that would pass here and fail on
// AWS.
func TestSQS_OutOfRangeParameters(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-out-of-range", nil)

	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("body")}); err != nil {
		t.Fatal(err)
	}

	handle := receiveOne(t, client, queueURL).Messages[0].ReceiptHandle

	receive := func(input sqs.ReceiveMessageInput) error {
		input.QueueUrl = queueURL
		_, err := client.ReceiveMessage(t.Context(), &input)

		return err
	}

	tests := []struct {
		name string
		call func() error
	}{
		{name: "max_number_of_messages", call: func() error { return receive(sqs.ReceiveMessageInput{MaxNumberOfMessages: 11}) }},
		{name: "receive_visibility_timeout", call: func() error { return receive(sqs.ReceiveMessageInput{VisibilityTimeout: 43201}) }},
		{name: "changed_visibility_timeout", call: func() error {
			_, err := client.ChangeMessageVisibility(t.Context(), &sqs.ChangeMessageVisibilityInput{QueueUrl: queueURL, ReceiptHandle: handle, VisibilityTimeout: -5})

			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			golden.New(t).Assert(t.Name(), sqsErrorFields(t, tt.call()))
		})
	}

	output, err := client.ChangeMessageVisibilityBatch(t.Context(), &sqs.ChangeMessageVisibilityBatchInput{
		QueueUrl: queueURL,
		Entries: []types.ChangeMessageVisibilityBatchRequestEntry{
			{Id: aws.String("too-long"), ReceiptHandle: handle, VisibilityTimeout: 43201},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_batch_entry", output)
}

// sendSQSRequest sends a request written by hand, for what the SDK cannot
// leave out, and returns the reply.
func sendSQSRequest(t *testing.T, action string, input map[string]any) map[string]any {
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

	var reply map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}

	return reply
}

// The Go SDK always sends VisibilityTimeout, so only a request written by hand
// can leave it out, which must not be read as "release the message".
func TestSQS_ChangeMessageVisibility_WithoutTimeout(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-without-timeout", nil)

	reply := sendSQSRequest(t, "ChangeMessageVisibility", map[string]any{"QueueUrl": *queueURL, "ReceiptHandle": "handle"})
	golden.New(t).Assert(t.Name(), reply)
}

// A batch entry may leave VisibilityTimeout out, which hides the message for
// the queue's timeout and does not release it.
func TestSQS_ChangeMessageVisibilityBatch_WithoutTimeout(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-batch-without-timeout", nil)

	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("kept")}); err != nil {
		t.Fatal(err)
	}

	received := receiveOne(t, client, queueURL).Messages
	if len(received) != 1 {
		t.Fatalf("received %d messages, want 1", len(received))
	}

	reply := sendSQSRequest(t, "ChangeMessageVisibilityBatch", map[string]any{
		"QueueUrl": *queueURL,
		"Entries":  []map[string]string{{"Id": "one", "ReceiptHandle": *received[0].ReceiptHandle}},
	})
	if _, ok := reply["Successful"]; !ok {
		t.Fatalf("ChangeMessageVisibilityBatch = %v, want the entry to succeed", reply)
	}

	if again := receiveOne(t, client, queueURL).Messages; len(again) != 0 {
		t.Errorf("received %d messages, want the message still hidden", len(again))
	}
}

// TestSQS_AddPermission_LoneStatement checks a policy whose Statement is one
// object, which the policy language allows.
func TestSQS_AddPermission_LoneStatement(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-lone-statement", map[string]string{
		"Policy": `{"Version":"2012-10-17","Id":"mine","Statement":{"Sid":"Existing","Effect":"Allow","Principal":"*","Action":"sqs:SendMessage","Resource":"*"}}`,
	})

	if _, err := client.AddPermission(t.Context(), &sqs.AddPermissionInput{
		QueueUrl:      queueURL,
		Label:         aws.String("Added"),
		AWSAccountIds: []string{"111111111111"},
		Actions:       []string{"ReceiveMessage"},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).
		Assert(t.Name(), getSQSAttributes(t, client, queueURL, types.QueueAttributeNamePolicy))
}

// TestSQS_SetQueueAttributes_PolicyNotAnObject checks a Policy that is JSON and
// no policy document.
func TestSQS_SetQueueAttributes_PolicyNotAnObject(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-policy-not-object", nil)

	_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
		QueueUrl:   queueURL,
		Attributes: map[string]string{"Policy": "[1]"},
	})

	golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
}

// TestSQS_SendMessage_RefusedContents checks the message rules of SQS.
func TestSQS_SendMessage_RefusedContents(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-refused-contents", nil)
	fifoURL := newSQSAttributeTestQueue(t, client, "test-queue-refused-contents.fifo", map[string]string{"FifoQueue": "true"})

	attribute := func(name, dataType, value string) *sqs.SendMessageInput {
		return &sqs.SendMessageInput{
			QueueUrl:          queueURL,
			MessageBody:       aws.String("body"),
			MessageAttributes: map[string]types.MessageAttributeValue{name: {DataType: aws.String(dataType), StringValue: aws.String(value)}},
		}
	}
	fifo := func(group, deduplicationID string) *sqs.SendMessageInput {
		return &sqs.SendMessageInput{
			QueueUrl:               fifoURL,
			MessageBody:            aws.String("body"),
			MessageGroupId:         aws.String(group),
			MessageDeduplicationId: aws.String(deduplicationID),
		}
	}

	tests := []struct {
		name  string
		input *sqs.SendMessageInput
	}{
		{name: "body_with_control_character", input: &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("a\x01b")}},
		{name: "unknown_data_type", input: attribute("kind", "Nope", "order")},
		{name: "empty_attribute_value", input: attribute("kind", "String", "")},
		{name: "reserved_attribute_name", input: attribute("AWS.kind", "String", "order")},
		{name: "group_id_with_space", input: fifo("group one", "dedup")},
		{name: "deduplication_id_too_long", input: fifo("group", strings.Repeat("d", 129))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.SendMessage(t.Context(), tt.input)

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
		})
	}
}
