//go:build integration

package integration

import (
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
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

// sqsQueueARN reads the ARN of the queue.
func sqsQueueARN(t *testing.T, client *sqs.Client, queueURL *string) string {
	t.Helper()

	return getSQSAttributes(t, client, queueURL, types.QueueAttributeNameQueueArn).Attributes[string(types.QueueAttributeNameQueueArn)]
}

func TestSQS_CreateQueue_Refusals(t *testing.T) {
	client := newSQSClient(t)
	dlqARN := sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, "test-parity-dlq", nil))
	fifoDLQARN := sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, "test-parity-dlq.fifo", map[string]string{"FifoQueue": "true"}))
	newSQSAttributeTestQueue(t, client, "test-parity-existing", map[string]string{"VisibilityTimeout": "45"})
	newSQSAttributeTestQueue(t, client, "test-parity-tagged", nil)

	tests := []struct {
		name  string
		queue string
		attrs map[string]string
		tags  map[string]string
	}{
		{name: "fifo_name_without_attribute", queue: "test-parity-nodesignator.fifo"},
		{name: "fifo_attribute_on_standard_name", queue: "test-parity-notfifo", attrs: map[string]string{"FifoQueue": "true"}},
		{name: "fifo_attribute_false", queue: "test-parity-fifo-false", attrs: map[string]string{"FifoQueue": "false"}},
		{name: "name_with_invalid_character", queue: "test-parity.invalid"},
		{name: "name_too_long", queue: strings.Repeat("n", 81)},
		{name: "recreate_with_different_attribute", queue: "test-parity-existing", attrs: map[string]string{"VisibilityTimeout": "60"}},
		{name: "malformed_policy", queue: "test-parity-bad-policy", attrs: map[string]string{"Policy": "not a policy"}},
		{name: "malformed_redrive_policy", queue: "test-parity-bad-redrive", attrs: map[string]string{"RedrivePolicy": "not a document"}},
		{name: "redrive_policy_without_count", queue: "test-parity-no-count", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + dlqARN + `"}`}},
		{name: "redrive_policy_count_out_of_range", queue: "test-parity-count", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + dlqARN + `","maxReceiveCount":1001}`}},
		{name: "redrive_policy_missing_target", queue: "test-parity-ghost", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:000000000000:never-created","maxReceiveCount":3}`}},
		{name: "redrive_policy_type_mismatch", queue: "test-parity-mismatch", attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + fifoDLQARN + `","maxReceiveCount":3}`}},
		{name: "malformed_redrive_allow_policy", queue: "test-parity-bad-allow", attrs: map[string]string{"RedriveAllowPolicy": "allowAll"}},
		{name: "redrive_allow_policy_unknown_permission", queue: "test-parity-unknown-permission", attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"allowSome"}`}},
		{name: "redrive_allow_policy_by_queue_without_list", queue: "test-parity-no-list", attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"byQueue"}`}},
		{name: "redrive_allow_policy_list_under_deny_all", queue: "test-parity-deny-list", attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"denyAll","sourceQueueArns":["` + dlqARN + `"]}`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
				QueueName:  aws.String(tt.queue),
				Attributes: tt.attrs,
				Tags:       tt.tags,
			})

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
		})
	}
}

func TestSQS_CreateQueue_Recreate(t *testing.T) {
	client := newSQSClient(t)
	ignore := golden.WithIgnoreFields("QueueUrl", "ResultMetadata")

	first, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName:  aws.String("test-parity-recreate"),
		Attributes: map[string]string{"DelaySeconds": "5"},
		Tags:       map[string]string{"env": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _, _ = client.DeleteQueue(t.Context(), &sqs.DeleteQueueInput{QueueUrl: first.QueueUrl}) })

	// Naming the same attributes, the default of one the queue never changed, or
	// nothing at all is the same queue.
	for name, input := range map[string]*sqs.CreateQueueInput{
		"same_attributes":  {Attributes: map[string]string{"DelaySeconds": "5"}, Tags: map[string]string{"env": "test"}},
		"default_explicit": {Attributes: map[string]string{"VisibilityTimeout": "30"}},
		"nothing":          {},
	} {
		input.QueueName = aws.String("test-parity-recreate")

		again, err := client.CreateQueue(t.Context(), input)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if aws.ToString(again.QueueUrl) != aws.ToString(first.QueueUrl) {
			t.Errorf("%s: QueueUrl = %s, want %s", name, aws.ToString(again.QueueUrl), aws.ToString(first.QueueUrl))
		}
	}

	golden.New(t, ignore).Assert(t.Name()+"_same", first)

	_, err = client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName:  aws.String("test-parity-recreate"),
		Attributes: map[string]string{"DelaySeconds": "10"},
	})
	golden.New(t).Assert(t.Name()+"_different_attribute", sqsErrorFields(t, err))

	_, err = client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName: aws.String("test-parity-recreate"),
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
	fifoURL := newSQSAttributeTestQueue(t, client, "test-parity-set-source.fifo", map[string]string{"FifoQueue": "true"})

	tests := []struct {
		name  string
		queue *string
		attrs map[string]string
	}{
		{name: "malformed_policy", queue: standardURL, attrs: map[string]string{"Policy": `{"Version":`}},
		{name: "malformed_redrive_policy", queue: standardURL, attrs: map[string]string{"RedrivePolicy": "{"}},
		{name: "redrive_policy_without_target", queue: standardURL, attrs: map[string]string{"RedrivePolicy": `{"maxReceiveCount":3}`}},
		{name: "redrive_policy_count_below_range", queue: standardURL, attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + dlqARN + `","maxReceiveCount":0}`}},
		{name: "redrive_policy_missing_target", queue: standardURL, attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:000000000000:never-created","maxReceiveCount":3}`}},
		{name: "standard_source_fifo_target", queue: standardURL, attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + fifoDLQARN + `","maxReceiveCount":3}`}},
		{name: "fifo_source_standard_target", queue: fifoURL, attrs: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + dlqARN + `","maxReceiveCount":3}`}},
		{name: "malformed_redrive_allow_policy", queue: standardURL, attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":`}},
		{name: "redrive_allow_policy_too_many_arns", queue: standardURL, attrs: map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"byQueue","sourceQueueArns":["a","b","c","d","e","f","g","h","i","j","k"]}`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{QueueUrl: tt.queue, Attributes: tt.attrs})

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
		})
	}
}

func TestSQS_RedrivePolicy_ReportedCanonically(t *testing.T) {
	client := newSQSClient(t)
	dlqARN := sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, "test-parity-canonical-dlq", nil))
	queueURL := newSQSAttributeTestQueue(t, client, "test-parity-canonical", map[string]string{
		"RedrivePolicy":      `{ "maxReceiveCount" : "7", "deadLetterTargetArn" : "` + dlqARN + `" }`,
		"RedriveAllowPolicy": `{ "redrivePermission" : "denyAll" }`,
	})

	attributes := getSQSAttributes(t, client, queueURL, types.QueueAttributeNameRedrivePolicy, types.QueueAttributeNameRedriveAllowPolicy).Attributes

	// The ARN is not asserted through a golden file because it follows the account.
	wantRedrive := `{"deadLetterTargetArn":"` + dlqARN + `","maxReceiveCount":7}`
	if got := attributes[string(types.QueueAttributeNameRedrivePolicy)]; got != wantRedrive {
		t.Errorf("RedrivePolicy = %s, want %s", got, wantRedrive)
	}

	if got, want := attributes[string(types.QueueAttributeNameRedriveAllowPolicy)], `{"redrivePermission":"denyAll"}`; got != want {
		t.Errorf("RedriveAllowPolicy = %s, want %s", got, want)
	}
}

func TestSQS_FIFOQueue_DeduplicationScope(t *testing.T) {
	client := newSQSClient(t)
	ignore := golden.WithIgnoreFields("ResultMetadata")

	tests := []struct {
		name  string
		scope string
	}{
		{name: "queue", scope: "queue"},
		{name: "message_group", scope: "messageGroup"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			queueURL := newSQSAttributeTestQueue(t, client, "test-parity-scope-"+tt.name+".fifo", map[string]string{
				"FifoQueue":          "true",
				"DeduplicationScope": tt.scope,
			})

			// The same deduplication ID in two groups, then again in the first.
			for _, group := range []string{"group-1", "group-2", "group-1"} {
				if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
					QueueUrl:               queueURL,
					MessageBody:            aws.String("payload"),
					MessageGroupId:         aws.String(group),
					MessageDeduplicationId: aws.String("shared-id"),
				}); err != nil {
					t.Fatal(err)
				}
			}

			golden.New(t, ignore).Assert(t.Name(), getSQSAttributes(t, client, queueURL, types.QueueAttributeNameApproximateNumberOfMessages))
		})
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
