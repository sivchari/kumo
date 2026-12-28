//go:build go1.27

package kumo_test

import (
	"net/http/httptest"
	"testing"
	"testing/synctest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/sivchari/kumo"
)

// The services of NewTestServer live as long as the process, so what a test
// inside a testing/synctest bubble leaves in them has to work outside of it.
// Each test here uses one resource in a bubble and then outside of it.

// bubbleConfig returns the configuration of a client of srv.
func bubbleConfig(srv *httptest.Server) aws.Config {
	return aws.Config{
		Region:       "us-east-1",
		Credentials:  credentials.NewStaticCredentialsProvider("test", "test", ""),
		HTTPClient:   srv.Client(),
		BaseEndpoint: aws.String("http://example.com"),
	}
}

// Not parallel: see TestNewTestServerHealth.
func TestNewTestServerAfterSynctestSQS(t *testing.T) {
	use := func(t *testing.T) {
		t.Helper()

		client := sqs.NewFromConfig(bubbleConfig(kumo.NewTestServer(t)))

		queue, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String("kumo-bubble")})
		if err != nil {
			t.Fatalf("create queue: %v", err)
		}

		send := &sqs.SendMessageInput{QueueUrl: queue.QueueUrl, MessageBody: aws.String("m")}
		receive := &sqs.ReceiveMessageInput{QueueUrl: queue.QueueUrl, WaitTimeSeconds: 20}

		if _, err := client.SendMessage(t.Context(), send); err != nil {
			t.Fatalf("send message: %v", err)
		}

		out, err := client.ReceiveMessage(t.Context(), receive)
		if err != nil || len(out.Messages) != 1 {
			t.Fatalf("receive message: %d messages, %v", len(out.Messages), err)
		}

		// Deleted, so that it does not come back to the next use.
		if _, err := client.DeleteMessage(t.Context(), &sqs.DeleteMessageInput{
			QueueUrl: queue.QueueUrl, ReceiptHandle: out.Messages[0].ReceiptHandle,
		}); err != nil {
			t.Fatalf("delete message: %v", err)
		}

		// A long poll that finds nothing and times out.
		out, err = client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: queue.QueueUrl, WaitTimeSeconds: 1})
		if err != nil || len(out.Messages) != 0 {
			t.Fatalf("receive message: %d messages, %v", len(out.Messages), err)
		}
	}

	synctest.Test(t, use)
	use(t)
}
