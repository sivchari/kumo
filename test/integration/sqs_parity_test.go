//go:build integration

package integration

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// sqsErrorFields returns the code and message of the API error err carries.
func sqsErrorFields(t *testing.T, err error) map[string]string {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return map[string]string{"Code": apiErr.ErrorCode(), "Message": apiErr.ErrorMessage()}
}

// sqsErrorWithStatus adds the HTTP status to sqsErrorFields: the SDK retries a
// 500, so a refusal that cannot succeed must not be answered with one.
func sqsErrorWithStatus(t *testing.T, err error) map[string]string {
	t.Helper()

	fields := sqsErrorFields(t, err)

	var responseErr *awshttp.ResponseError
	if !errors.As(err, &responseErr) {
		t.Fatalf("error = %v, want one with an HTTP status", err)
	}

	fields["Status"] = strconv.Itoa(responseErr.HTTPStatusCode())

	return fields
}

// sqsQueueARN reads the ARN of the queue.
func sqsQueueARN(t *testing.T, client *sqs.Client, queueURL *string) string {
	t.Helper()

	return getSQSAttributes(t, client, queueURL, types.QueueAttributeNameQueueArn).Attributes[string(types.QueueAttributeNameQueueArn)]
}

func TestSQS_CreateQueue_Refusals(t *testing.T) {
	client := newSQSClient(t)

	tests := []struct {
		name  string
		queue string
		attrs map[string]string
	}{
		{name: "fifo_name_without_attribute", queue: "test-parity-nodesignator.fifo"},
		{name: "fifo_attribute_on_standard_name", queue: "test-parity-notfifo", attrs: map[string]string{"FifoQueue": "true"}},
		{name: "fifo_attribute_false", queue: "test-parity-fifo-false", attrs: map[string]string{"FifoQueue": "false"}},
		{name: "name_with_invalid_character", queue: "test-parity.invalid"},
		{name: "name_too_long", queue: strings.Repeat("n", 81)},
		{name: "redrive_policy_missing_target", queue: "test-parity-ghost", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:000000000000:never-created","maxReceiveCount":3}`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
				QueueName:  aws.String(tt.queue),
				Attributes: tt.attrs,
			})

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
		})
	}
}

func TestSQS_CreateQueue_Recreate(t *testing.T) {
	client := newSQSClient(t)
	dlqARN := sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, "test-parity-recreate-dlq", nil))
	name := aws.String("test-parity-recreate-2")

	first, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName: name,
		Attributes: map[string]string{
			"DelaySeconds":  "5",
			"RedrivePolicy": `{ "maxReceiveCount" : "3", "deadLetterTargetArn" : "` + dlqARN + `" }`,
			"Policy":        `{"Version":"2012-10-17","Statement":[{"Sid":"send","Effect":"Allow","Principal":"*","Action":"sqs:SendMessage","Resource":"*"}]}`,
		},
		Tags: map[string]string{"env": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _, _ = client.DeleteQueue(t.Context(), &sqs.DeleteQueueInput{QueueUrl: first.QueueUrl}) })

	// Naming the same attributes however a document is spelled, the default of
	// one the queue never changed, or nothing at all is the same queue.
	for stage, input := range map[string]*sqs.CreateQueueInput{
		"same_attributes": {
			Attributes: map[string]string{
				"DelaySeconds":  "5",
				"RedrivePolicy": `{"deadLetterTargetArn":"` + dlqARN + `","maxReceiveCount":3}`,
				// A lone statement, members in another order and no Sid grant the same.
				"Policy": `{"Statement":{"Resource":"*","Action":"sqs:SendMessage","Principal":"*","Effect":"Allow"},"Version":"2012-10-17"}`,
			},
			Tags: map[string]string{"env": "test"},
		},
		"default_explicit": {Attributes: map[string]string{"VisibilityTimeout": "30"}},
		"nothing":          {},
	} {
		input.QueueName = name

		again, err := client.CreateQueue(t.Context(), input)
		if err != nil {
			t.Fatalf("%s: %v", stage, err)
		}

		if aws.ToString(again.QueueUrl) != aws.ToString(first.QueueUrl) {
			t.Errorf("%s: QueueUrl = %s, want %s", stage, aws.ToString(again.QueueUrl), aws.ToString(first.QueueUrl))
		}
	}

	_, err = client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName:  name,
		Attributes: map[string]string{"DelaySeconds": "10"},
	})
	golden.New(t).Assert(t.Name()+"_different_attribute", sqsErrorWithStatus(t, err))

	_, err = client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName: name,
		Tags:      map[string]string{"env": "other"},
	})
	golden.New(t).Assert(t.Name()+"_different_tags", sqsErrorFields(t, err))

	var exists *types.QueueNameExists
	if !errors.As(err, &exists) {
		t.Errorf("error = %v, want the modeled QueueNameExists", err)
	}
}

func TestSQS_SetQueueAttributes_RedriveRefusals(t *testing.T) {
	client := newSQSClient(t)
	dlqARN := sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, "test-parity-set-dlq", nil))
	fifoDLQARN := sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, "test-parity-set-dlq.fifo", map[string]string{"FifoQueue": "true"}))
	standardURL := newSQSAttributeTestQueue(t, client, "test-parity-set-source", nil)

	tests := []struct {
		name  string
		attrs map[string]string
	}{
		{name: "malformed_policy", attrs: map[string]string{"Policy": `{"Version":`}},
		{name: "malformed_redrive_policy", attrs: map[string]string{"RedrivePolicy": "{"}},
		{name: "redrive_policy_without_target", attrs: map[string]string{"RedrivePolicy": `{"maxReceiveCount":3}`}},
		{name: "redrive_policy_without_count", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + dlqARN + `"}`}},
		{name: "redrive_policy_count_below_range", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + dlqARN + `","maxReceiveCount":0}`}},
		{name: "redrive_policy_missing_target", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:000000000000:never-created","maxReceiveCount":3}`}},
		{name: "redrive_policy_other_account", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:123456789012:test-parity-set-dlq","maxReceiveCount":3}`}},
		{name: "standard_source_fifo_target", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + fifoDLQARN + `","maxReceiveCount":3}`}},
		{name: "redrive_allow_policy_unknown_permission", attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"allowSome"}`}},
		{name: "redrive_allow_policy_by_queue_without_list", attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"byQueue"}`}},
		{name: "redrive_allow_policy_list_under_deny_all", attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"denyAll","sourceQueueArns":["` + dlqARN + `"]}`}},
		{name: "redrive_allow_policy_too_many_arns", attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"byQueue","sourceQueueArns":["a","b","c","d","e","f","g","h","i","j","k"]}`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{QueueUrl: standardURL, Attributes: tt.attrs})

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
		})
	}
}

// TestSQS_RedrivePolicy_ReportedCanonically checks the one rendering Terraform
// compares, and that clearing the policy removes it.
func TestSQS_RedrivePolicy_ReportedCanonically(t *testing.T) {
	client := newSQSClient(t)
	dlqARN := sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, "test-parity-canonical-dlq", nil))
	queueURL := newSQSAttributeTestQueue(t, client, "test-parity-canonical", map[string]string{
		"RedrivePolicy":      `{ "maxReceiveCount" : "1", "deadLetterTargetArn" : "` + dlqARN + `" }`,
		"RedriveAllowPolicy": `{ "redrivePermission" : "denyAll" }`,
		// A receive hides the message for no time, so the test does not wait.
		"VisibilityTimeout": "0",
	})
	names := []types.QueueAttributeName{types.QueueAttributeNameRedrivePolicy, types.QueueAttributeNameRedriveAllowPolicy}

	attributes := getSQSAttributes(t, client, queueURL, names...).Attributes

	// The ARN is not asserted through a golden file because it follows the account.
	wantRedrive := `{"deadLetterTargetArn":"` + dlqARN + `","maxReceiveCount":1}`
	if got := attributes[string(types.QueueAttributeNameRedrivePolicy)]; got != wantRedrive {
		t.Errorf("RedrivePolicy = %s, want %s", got, wantRedrive)
	}

	if got, want := attributes[string(types.QueueAttributeNameRedriveAllowPolicy)], `{"redrivePermission":"denyAll"}`; got != want {
		t.Errorf("RedriveAllowPolicy = %s, want %s", got, want)
	}

	if _, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
		QueueUrl:   queueURL,
		Attributes: map[string]string{"RedrivePolicy": ""},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_cleared", getSQSAttributes(t, client, queueURL, names...))

	// Clearing stops the redrive itself, not only its report.
	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("stays")}); err != nil {
		t.Fatal(err)
	}

	for i := range 2 {
		if got := len(receiveOne(t, client, queueURL).Messages); got != 1 {
			t.Fatalf("receive %d returned %d messages, want 1", i+1, got)
		}
	}
}

func TestSQS_SendMessage_MaximumMessageSize(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-parity-size", map[string]string{"MaximumMessageSize": "1024"})

	// The body and every part of every attribute count toward the limit.
	attribute := map[string]types.MessageAttributeValue{
		"k": {DataType: aws.String("String"), StringValue: aws.String("v")},
	}
	attributeSize := len("k") + len("String") + len("v")

	_, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String(strings.Repeat("x", 1024))})
	if err != nil {
		t.Fatalf("a body at the limit: %v", err)
	}

	_, err = client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String(strings.Repeat("x", 1025))})
	golden.New(t).Assert(t.Name()+"_body", sqsErrorFields(t, err))

	_, err = client.SendMessage(t.Context(), &sqs.SendMessageInput{
		QueueUrl:          queueURL,
		MessageBody:       aws.String(strings.Repeat("x", 1024-attributeSize+1)),
		MessageAttributes: attribute,
	})
	golden.New(t).Assert(t.Name()+"_attributes", sqsErrorFields(t, err))

	_, err = client.SendMessage(t.Context(), &sqs.SendMessageInput{
		QueueUrl:          queueURL,
		MessageBody:       aws.String(strings.Repeat("x", 1024-attributeSize)),
		MessageAttributes: attribute,
	})
	if err != nil {
		t.Fatalf("a body and attributes at the limit: %v", err)
	}

	// A refused message leaves its deduplication ID free, so the shortened
	// resend is delivered and not taken for a duplicate.
	fifoURL := newSQSAttributeTestQueue(t, client, "test-parity-size.fifo", map[string]string{"FifoQueue": "true", "MaximumMessageSize": "1024"})
	input := &sqs.SendMessageInput{
		QueueUrl:               fifoURL,
		MessageBody:            aws.String(strings.Repeat("x", 1025)),
		MessageGroupId:         aws.String("group"),
		MessageDeduplicationId: aws.String("dedup"),
	}

	_, err = client.SendMessage(t.Context(), input)
	assertAPIErrorCode(t, err, "InvalidParameterValue")

	input.MessageBody = aws.String("shortened")
	if _, err := client.SendMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}

	if got := len(receiveOne(t, client, fifoURL).Messages); got != 1 {
		t.Errorf("received %d messages after the shortened resend, want 1", got)
	}
}

func TestSQS_SendMessageBatch_MaximumMessageSize(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-parity-batch-size", map[string]string{"MaximumMessageSize": "1024"})

	output, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{
		QueueUrl: queueURL,
		Entries: []types.SendMessageBatchRequestEntry{
			{Id: aws.String("fits"), MessageBody: aws.String("small")},
			{Id: aws.String("over"), MessageBody: aws.String(strings.Repeat("x", 1025))},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "MessageId", "MD5OfMessageBody")).Assert(t.Name(), output)
}

func TestSQS_SendMessageBatch_PayloadCeiling(t *testing.T) {
	client := newSQSClient(t)
	queueURL := newSQSAttributeTestQueue(t, client, "test-parity-batch-ceiling", nil)

	const half = 1048576 / 2

	entries := func(second int) []types.SendMessageBatchRequestEntry {
		return []types.SendMessageBatchRequestEntry{
			{Id: aws.String("a"), MessageBody: aws.String(strings.Repeat("x", half))},
			{Id: aws.String("b"), MessageBody: aws.String(strings.Repeat("y", second))},
		}
	}

	_, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{QueueUrl: queueURL, Entries: entries(half + 1)})
	golden.New(t).Assert(t.Name()+"_over", sqsErrorFields(t, err))

	var tooLong *types.BatchRequestTooLong
	if !errors.As(err, &tooLong) {
		t.Errorf("error = %v, want the modeled BatchRequestTooLong", err)
	}

	// Nothing of the refused batch was enqueued, and one at the ceiling is taken whole.
	if got := getSQSAttributes(t, client, queueURL, types.QueueAttributeNameApproximateNumberOfMessages).Attributes[string(types.QueueAttributeNameApproximateNumberOfMessages)]; got != "0" {
		t.Errorf("ApproximateNumberOfMessages = %s after a refused batch, want 0", got)
	}

	output, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{QueueUrl: queueURL, Entries: entries(half)})
	if err != nil {
		t.Fatal(err)
	}

	if len(output.Successful) != 2 || len(output.Failed) != 0 {
		t.Errorf("a batch at the ceiling: %d successful, %d failed, want 2 and 0", len(output.Successful), len(output.Failed))
	}
}
