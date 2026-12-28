//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

func TestSQS_ReceiveMessage_LongPolls(t *testing.T) {
	client := newSQSClient(t)

	tests := []struct {
		name      string
		queueWait string
		wait      int32
	}{
		// The queue's ReceiveMessageWaitTimeSeconds applies to a request that names none.
		{name: "by_queue_attribute", queueWait: "5"},
		{name: "by_request", queueWait: "0", wait: 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			queueURL := newSQSAttributeTestQueue(t, client, "test-queue-receive-wait-"+tt.name, map[string]string{
				"ReceiveMessageWaitTimeSeconds": tt.queueWait,
			})

			type receiveResult struct {
				output *sqs.ReceiveMessageOutput
				err    error
			}

			results := make(chan receiveResult, 1)

			go func() {
				output, err := client.ReceiveMessage(context.Background(), &sqs.ReceiveMessageInput{
					QueueUrl:        queueURL,
					WaitTimeSeconds: tt.wait,
				})
				results <- receiveResult{output: output, err: err}
			}()

			// The queue is empty, so a short poll would have returned already.
			select {
			case result := <-results:
				t.Fatalf("ReceiveMessage returned before its wait elapsed: %v (err=%v)", result.output, result.err)
			case <-time.After(200 * time.Millisecond):
			}

			if _, err := client.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: queueURL, MessageBody: aws.String("arrived")}); err != nil {
				t.Fatal(err)
			}

			select {
			case result := <-results:
				if result.err != nil {
					t.Fatal(result.err)
				}

				if len(result.output.Messages) != 1 || aws.ToString(result.output.Messages[0].Body) != "arrived" {
					t.Fatalf("ReceiveMessage returned %v, want the message sent while polling", result.output.Messages)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("long poll did not return the message that arrived while it was polling")
			}
		})
	}

	t.Run("wait_over_twenty_seconds", func(t *testing.T) {
		queueURL := newSQSAttributeTestQueue(t, client, "test-queue-receive-wait-over", nil)

		_, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: queueURL, WaitTimeSeconds: 21})
		assertAPIErrorCode(t, err, "InvalidParameterValue")
	})
}
