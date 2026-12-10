//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/sivchari/golden"
)

// TestSQS_ReceiveMessage_AttributeSelection checks that ReceiveMessage returns
// only the system attributes and message attributes the caller asked for.
func TestSQS_ReceiveMessage_AttributeSelection(t *testing.T) {
	tests := []struct {
		name  string
		input sqs.ReceiveMessageInput
	}{
		{
			name:  "no_names",
			input: sqs.ReceiveMessageInput{},
		},
		{
			name: "system_specific",
			input: sqs.ReceiveMessageInput{
				MessageSystemAttributeNames: []types.MessageSystemAttributeName{
					types.MessageSystemAttributeNameApproximateReceiveCount,
					types.MessageSystemAttributeNameSentTimestamp,
				},
			},
		},
		{
			name: "system_all",
			input: sqs.ReceiveMessageInput{
				MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameAll},
			},
		},
		{
			name: "system_deprecated_attribute_names",
			input: sqs.ReceiveMessageInput{
				AttributeNames: []types.QueueAttributeName{"ApproximateReceiveCount"},
			},
		},
		{
			name: "system_union_of_both_fields",
			input: sqs.ReceiveMessageInput{
				AttributeNames:              []types.QueueAttributeName{"ApproximateReceiveCount"},
				MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameSentTimestamp},
			},
		},
		{
			name: "system_name_not_on_message",
			input: sqs.ReceiveMessageInput{
				MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameMessageGroupId},
			},
		},
		{
			name: "message_specific",
			input: sqs.ReceiveMessageInput{
				MessageAttributeNames: []string{"foo"},
			},
		},
		{
			name: "message_names_are_case_sensitive",
			input: sqs.ReceiveMessageInput{
				MessageAttributeNames: []string{"FOO"},
			},
		},
		{
			name: "message_prefix",
			input: sqs.ReceiveMessageInput{
				MessageAttributeNames: []string{"bar.*"},
			},
		},
		{
			name: "message_all",
			input: sqs.ReceiveMessageInput{
				MessageAttributeNames: []string{"All"},
			},
		},
		{
			name: "message_dot_star",
			input: sqs.ReceiveMessageInput{
				MessageAttributeNames: []string{".*"},
			},
		},
		{
			name: "system_and_message_together",
			input: sqs.ReceiveMessageInput{
				MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameAll},
				MessageAttributeNames:       []string{"All"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newSQSClient(t)
			ctx := t.Context()

			createOutput, err := client.CreateQueue(ctx, &sqs.CreateQueueInput{
				QueueName: aws.String("test-queue-receive-attrs-" + tt.name),
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: createOutput.QueueUrl})
			})

			stringAttr := func(v string) types.MessageAttributeValue {
				return types.MessageAttributeValue{DataType: aws.String("String"), StringValue: aws.String(v)}
			}

			if _, err := client.SendMessage(ctx, &sqs.SendMessageInput{
				QueueUrl:    createOutput.QueueUrl,
				MessageBody: aws.String("attribute selection"),
				MessageAttributes: map[string]types.MessageAttributeValue{
					"foo":     stringAttr("1"),
					"bar.one": stringAttr("2"),
					"bar.two": stringAttr("3"),
					"baz":     stringAttr("4"),
				},
			}); err != nil {
				t.Fatal(err)
			}

			input := tt.input
			input.QueueUrl = createOutput.QueueUrl
			input.MaxNumberOfMessages = 1

			output, err := client.ReceiveMessage(ctx, &input)
			if err != nil {
				t.Fatal(err)
			}

			if len(output.Messages) != 1 {
				t.Fatalf("expected 1 message, got %d", len(output.Messages))
			}

			golden.New(t, golden.WithIgnoreFields(
				"MessageId", "ReceiptHandle", "MD5OfBody", "ApproximateFirstReceiveTimestamp", "SentTimestamp", "ResultMetadata",
			)).Assert(t.Name(), output)
		})
	}
}
