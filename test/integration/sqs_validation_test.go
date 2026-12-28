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
