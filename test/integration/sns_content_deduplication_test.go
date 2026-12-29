//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// A FIFO queue without ContentBasedDeduplication gets the ID of a topic that
// has it.
func TestSNS_ContentBasedDeduplicationToQueueWithout(t *testing.T) {
	topics := newSNSClient(t)
	queues := newSQSClient(t)
	ctx := t.Context()
	suffix := uniqueSuffix()

	topic, err := topics.CreateTopic(ctx, &sns.CreateTopicInput{
		Name:       aws.String("dedup-topic-" + suffix + ".fifo"),
		Attributes: map[string]string{"FifoTopic": "true", "ContentBasedDeduplication": "true"},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = topics.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn})
	})

	queue, err := queues.CreateQueue(ctx, &sqs.CreateQueueInput{
		QueueName:  aws.String("dedup-" + suffix + ".fifo"),
		Attributes: map[string]string{"FifoQueue": "true"},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = queues.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: queue.QueueUrl})
	})

	attributes, err := queues.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       queue.QueueUrl,
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameQueueArn},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := topics.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topic.TopicArn,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String(attributes.Attributes[string(sqstypes.QueueAttributeNameQueueArn)]),
	}); err != nil {
		t.Fatal(err)
	}

	// The second publish has the same content, so the queue keeps one message.
	// The third names an ID of its own, so it is another message.
	for _, id := range []*string{nil, nil, aws.String("own-id")} {
		if _, err := topics.Publish(ctx, &sns.PublishInput{
			TopicArn:               topic.TopicArn,
			Message:                aws.String("once"),
			MessageGroupId:         aws.String("group"),
			MessageDeduplicationId: id,
		}); err != nil {
			t.Fatal(err)
		}
	}

	received, err := queues.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            queue.QueueUrl,
		MaxNumberOfMessages: 10,
		WaitTimeSeconds:     10,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(received.Messages) != 2 {
		t.Errorf("received %d messages, want 2", len(received.Messages))
	}
}
