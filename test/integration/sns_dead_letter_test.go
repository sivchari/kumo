//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
)

func TestSNS_DeadLetterQueue(t *testing.T) {
	topics := newSNSClient(t)
	queues := newSQSClient(t)
	ctx := t.Context()
	suffix := uniqueSuffix()

	topic, err := topics.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String("dlq-topic-" + suffix)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = topics.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn})
	})

	queue, err := queues.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: aws.String("dlq-" + suffix)})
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

	deadLetterARN := attributes.Attributes[string(sqstypes.QueueAttributeNameQueueArn)]

	// The subscribed queue does not exist, so nothing can be delivered to it.
	subscription, err := topics.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:   topic.TopicArn,
		Protocol:   aws.String("sqs"),
		Endpoint:   aws.String(deadLetterARN + "-gone"),
		Attributes: map[string]string{"RedrivePolicy": `{"deadLetterTargetArn":"` + deadLetterARN + `"}`},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := topics.Publish(ctx, &sns.PublishInput{TopicArn: topic.TopicArn, Message: aws.String("undeliverable")}); err != nil {
		t.Fatal(err)
	}

	received, err := queues.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{QueueUrl: queue.QueueUrl, WaitTimeSeconds: 10})
	if err != nil {
		t.Fatal(err)
	}

	if len(received.Messages) != 1 || !strings.Contains(aws.ToString(received.Messages[0].Body), `"Message":"undeliverable"`) {
		t.Fatalf("dead letters = %v, want the notification", received.Messages)
	}

	_, err = topics.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
		SubscriptionArn: subscription.SubscriptionArn,
		AttributeName:   aws.String("RedrivePolicy"),
		AttributeValue:  aws.String(`{"deadLetterTargetArn":"` + aws.ToString(topic.TopicArn) + `"}`),
	})

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "InvalidParameter" {
		t.Errorf("SetSubscriptionAttributes = %v, want InvalidParameter", err)
	}
}
