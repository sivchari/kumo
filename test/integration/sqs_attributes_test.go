//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// newSQSAttributeTestQueue creates a queue with attributes and removes it when the test ends.
func newSQSAttributeTestQueue(t *testing.T, client *sqs.Client, name string, attributes map[string]string) *string {
	t.Helper()

	output, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName:  aws.String(name),
		Attributes: attributes,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: output.QueueUrl})
	})

	return output.QueueUrl
}

func getSQSAttributes(t *testing.T, client *sqs.Client, queueURL *string, names ...types.QueueAttributeName) *sqs.GetQueueAttributesOutput {
	t.Helper()

	output, err := client.GetQueueAttributes(t.Context(), &sqs.GetQueueAttributesInput{
		QueueUrl:       queueURL,
		AttributeNames: names,
	})
	if err != nil {
		t.Fatal(err)
	}

	return output
}

func TestSQS_QueueAttributes_Encryption(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	queueURL := newSQSAttributeTestQueue(t, client, "test-queue-encryption", nil)

	encryption := []types.QueueAttributeName{
		types.QueueAttributeNameSqsManagedSseEnabled,
		types.QueueAttributeNameKmsMasterKeyId,
		types.QueueAttributeNameKmsDataKeyReusePeriodSeconds,
	}
	ignore := golden.WithIgnoreFields("ResultMetadata")

	// A new queue is encrypted with SSE-SQS.
	golden.New(t, ignore).Assert(t.Name()+"_default", getSQSAttributes(t, client, queueURL, encryption...))

	// A KMS key takes the queue off SSE-SQS.
	if _, err := client.SetQueueAttributes(ctx, &sqs.SetQueueAttributesInput{
		QueueUrl:   queueURL,
		Attributes: map[string]string{"KmsMasterKeyId": "alias/aws/sqs"},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_kms", getSQSAttributes(t, client, queueURL, encryption...))

	// Dropping the key does not put the queue back on SSE-SQS.
	if _, err := client.SetQueueAttributes(ctx, &sqs.SetQueueAttributesInput{
		QueueUrl:   queueURL,
		Attributes: map[string]string{"KmsMasterKeyId": ""},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_cleared", getSQSAttributes(t, client, queueURL, encryption...))

	// Enabling SSE-SQS again.
	if _, err := client.SetQueueAttributes(ctx, &sqs.SetQueueAttributesInput{
		QueueUrl:   queueURL,
		Attributes: map[string]string{"SqsManagedSseEnabled": "true"},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_sse_sqs", getSQSAttributes(t, client, queueURL, encryption...))
}

func TestSQS_FIFOQueue_HighThroughputAttributes(t *testing.T) {
	client := newSQSClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields("ResultMetadata")
	fifoAttributes := []types.QueueAttributeName{
		types.QueueAttributeNameFifoQueue,
		types.QueueAttributeNameDeduplicationScope,
		types.QueueAttributeNameFifoThroughputLimit,
		types.QueueAttributeNameContentBasedDeduplication,
	}

	// A FIFO queue reports the defaults of the high throughput attributes.
	defaultURL := newSQSAttributeTestQueue(t, client, "test-queue-fifo-default.fifo", map[string]string{"FifoQueue": "true"})
	golden.New(t, ignore).Assert(t.Name()+"_default", getSQSAttributes(t, client, defaultURL, fifoAttributes...))

	// High throughput mode is DeduplicationScope=messageGroup with FifoThroughputLimit=perMessageGroupId.
	highURL := newSQSAttributeTestQueue(t, client, "test-queue-fifo-high.fifo", map[string]string{
		"FifoQueue":                 "true",
		"ContentBasedDeduplication": "true",
		"DeduplicationScope":        "messageGroup",
		"FifoThroughputLimit":       "perMessageGroupId",
	})
	golden.New(t, ignore).Assert(t.Name()+"_high_throughput", getSQSAttributes(t, client, highURL, fifoAttributes...))

	// Leaving the message group scope while the per message group limit stands is refused.
	_, err := client.SetQueueAttributes(ctx, &sqs.SetQueueAttributesInput{
		QueueUrl:   highURL,
		Attributes: map[string]string{"DeduplicationScope": "queue"},
	})

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	golden.New(t).Assert(t.Name()+"_refused", map[string]string{
		"Code":    apiErr.ErrorCode(),
		"Message": apiErr.ErrorMessage(),
	})
}

func TestSQS_QueueAttributes_Errors(t *testing.T) {
	client := newSQSClient(t)
	standardURL := newSQSAttributeTestQueue(t, client, "test-queue-attribute-errors", nil)
	fifoURL := newSQSAttributeTestQueue(t, client, "test-queue-attribute-errors.fifo", map[string]string{"FifoQueue": "true"})

	tests := []struct {
		name string
		call func() error
	}{
		{
			name: "get_unknown_name",
			call: func() error {
				_, err := client.GetQueueAttributes(t.Context(), &sqs.GetQueueAttributesInput{
					QueueUrl:       standardURL,
					AttributeNames: []types.QueueAttributeName{"Bogus"},
				})

				return err
			},
		},
		{
			name: "set_both_encryption_options",
			call: func() error {
				_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
					QueueUrl:   standardURL,
					Attributes: map[string]string{"SqsManagedSseEnabled": "true", "KmsMasterKeyId": "alias/aws/sqs"},
				})

				return err
			},
		},
		{
			name: "set_maximum_message_size_above_range",
			call: func() error {
				_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
					QueueUrl:   standardURL,
					Attributes: map[string]string{"MaximumMessageSize": "1048577"},
				})

				return err
			},
		},
		{
			name: "set_fifo_attribute_on_standard_queue",
			call: func() error {
				_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
					QueueUrl:   standardURL,
					Attributes: map[string]string{"ContentBasedDeduplication": "true"},
				})

				return err
			},
		},
		{
			name: "set_queue_type_on_fifo_queue",
			call: func() error {
				_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
					QueueUrl:   fifoURL,
					Attributes: map[string]string{"FifoQueue": "true"},
				})

				return err
			},
		},
		{
			name: "set_boolean_that_is_neither",
			call: func() error {
				_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
					QueueUrl:   fifoURL,
					Attributes: map[string]string{"ContentBasedDeduplication": "yes"},
				})

				return err
			},
		},
		{
			name: "set_unknown_attribute",
			call: func() error {
				_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
					QueueUrl:   standardURL,
					Attributes: map[string]string{"VisibilityTimeOut": "10"},
				})

				return err
			},
		},
		{
			name: "create_both_encryption_options",
			call: func() error {
				_, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
					QueueName:  aws.String("test-queue-attribute-errors-create"),
					Attributes: map[string]string{"SqsManagedSseEnabled": "true", "KmsMasterKeyId": "alias/aws/sqs"},
				})

				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var apiErr smithy.APIError
			if err := tt.call(); !errors.As(err, &apiErr) {
				t.Fatalf("expected an API error, got %v", err)
			}

			golden.New(t).Assert(t.Name(), map[string]string{
				"Code":    apiErr.ErrorCode(),
				"Message": apiErr.ErrorMessage(),
			})
		})
	}
}
