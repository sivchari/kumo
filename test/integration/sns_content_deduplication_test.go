//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// A FIFO topic answers a duplicate with what it gave the first message, and
// does not deliver it, even to a standard queue.
func TestSNS_FIFODeduplication(t *testing.T) {
	topics := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, topics, "test-fifo-dedup-topic.fifo", map[string]string{"FifoTopic": "true"})
	queueURL := createSNSTestQueue(t, "test-fifo-dedup-queue", nil)
	subscribeSNSTestQueue(t, topics, topicARN, "test-fifo-dedup-queue")

	// A rerun within the deduplication window needs IDs of its own.
	id := aws.String("id-" + uniqueSuffix())

	publish := func(group string) *sns.PublishOutput {
		out, err := topics.Publish(ctx, &sns.PublishInput{
			TopicArn: topicARN, Message: aws.String("once"), MessageGroupId: aws.String(group), MessageDeduplicationId: id,
		})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	first := publish("a")
	// The scope of an ID is the topic unless FifoThroughputScope says otherwise.
	again := publish("b")

	batch, err := topics.PublishBatch(ctx, &sns.PublishBatchInput{
		TopicArn: topicARN,
		PublishBatchRequestEntries: []snstypes.PublishBatchRequestEntry{
			{Id: aws.String("e"), Message: aws.String("once"), MessageGroupId: aws.String("a"), MessageDeduplicationId: id},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(batch.Successful) != 1 {
		t.Fatalf("batch result = %+v, want one success", batch)
	}

	want := [2]string{aws.ToString(first.MessageId), aws.ToString(first.SequenceNumber)}

	for name, got := range map[string][2]string{
		"Publish":      {aws.ToString(again.MessageId), aws.ToString(again.SequenceNumber)},
		"PublishBatch": {aws.ToString(batch.Successful[0].MessageId), aws.ToString(batch.Successful[0].SequenceNumber)},
	} {
		if got != want {
			t.Errorf("%s of a duplicate answered %v, want %v", name, got, want)
		}
	}

	if got := len(receiveSNSTestMessages(t, queueURL, 1)); got != 1 {
		t.Errorf("received %d messages, want 1", got)
	}

	expectNoSNSTestMessages(t, queueURL)
}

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
