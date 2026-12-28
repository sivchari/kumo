//go:build integration

package integration

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// notificationQueue creates a queue for the test and returns a function that
// waits for its first message.
func notificationQueue(t *testing.T, name string) (arn string, receive func() string) {
	t.Helper()

	client := newSQSClient(t)

	created, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String(name)})
	if err != nil {
		t.Fatalf("CreateQueue: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: created.QueueUrl})
	})

	return "arn:aws:sqs:us-east-1:000000000000:" + name, func() string {
		t.Helper()

		var body string

		waitFor(t, 10*time.Second, "a message in "+name, func() bool {
			out, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: created.QueueUrl, WaitTimeSeconds: 1})
			if err != nil {
				t.Fatalf("ReceiveMessage: %v", err)
			}

			if len(out.Messages) == 0 {
				return false
			}

			body = aws.ToString(out.Messages[0].Body)

			return true
		})

		return body
	}
}

// notificationTopic creates a topic that forwards to the queue of queueARN.
func notificationTopic(t *testing.T, name, queueARN string) string {
	t.Helper()

	client := newSNSClient(t)

	topic, err := client.CreateTopic(t.Context(), &sns.CreateTopicInput{Name: aws.String(name)})
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	subscription, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
		TopicArn: topic.TopicArn, Protocol: aws.String("sqs"), Endpoint: aws.String(queueARN),
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: subscription.SubscriptionArn})
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn})
	})

	return aws.ToString(topic.TopicArn)
}

// notificationRule sends the Object Created events of bucket to queueARN
// through EventBridge.
func notificationRule(t *testing.T, bucket, queueARN string) {
	t.Helper()

	client := newEventBridgeClient(t)
	rule := aws.String(bucket + "-rule")

	if _, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
		Name:         rule,
		EventPattern: aws.String(`{"source":["aws.s3"],"detail-type":["Object Created"],"detail":{"bucket":{"name":["` + bucket + `"]}}}`),
		State:        ebtypes.RuleStateEnabled,
	}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{Rule: rule, Ids: []string{"queue"}})
		_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: rule})
	})

	if _, err := client.PutTargets(t.Context(), &eventbridge.PutTargetsInput{
		Rule: rule, Targets: []ebtypes.Target{{Id: aws.String("queue"), Arn: aws.String(queueARN)}},
	}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}
}

// notificationFunction creates a function and returns a function that waits
// for the payload of its first invocation.
func notificationFunction(t *testing.T, name string) (arn string, receive func() string) {
	t.Helper()

	received := make(chan string, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)

		select {
		case received <- string(body):
		default:
		}
	}))
	t.Cleanup(endpoint.Close)

	createLambdaWithEndpoint(t, name, endpoint.URL)

	return "arn:aws:lambda:us-east-1:000000000000:function:" + name, func() string {
		t.Helper()

		select {
		case body := <-received:
			return body
		case <-time.After(10 * time.Second):
			t.Fatalf("%s was not invoked", name)

			return ""
		}
	}
}

func keyPrefix(prefix string) *types.NotificationConfigurationFilter {
	return &types.NotificationConfigurationFilter{Key: &types.S3KeyFilter{
		FilterRules: []types.FilterRule{{Name: types.FilterRuleNamePrefix, Value: aws.String(prefix)}},
	}}
}

// An uploaded object reaches each kind of destination configured for its
// bucket: a queue, a topic, a function and EventBridge.
func TestS3_Notification_Destinations(t *testing.T) {
	client := newS3Client(t)
	ctx := t.Context()
	bucket := "s3-notif-destinations"

	if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket: %v", err)
	}

	keys := []string{"queue-key", "topic-key", "function-key"}

	t.Cleanup(func() {
		for _, key := range keys {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	queueARN, fromQueue := notificationQueue(t, bucket+"-direct")
	topicQueueARN, fromTopic := notificationQueue(t, bucket+"-topic-queue")
	ruleQueueARN, fromRule := notificationQueue(t, bucket+"-rule-queue")
	functionARN, fromFunction := notificationFunction(t, bucket+"-fn")
	notificationRule(t, bucket, ruleQueueARN)

	created := []types.Event{"s3:ObjectCreated:*"}
	if _, err := client.PutBucketNotificationConfiguration(ctx, &s3.PutBucketNotificationConfigurationInput{
		Bucket: aws.String(bucket),
		NotificationConfiguration: &types.NotificationConfiguration{
			QueueConfigurations: []types.QueueConfiguration{{QueueArn: aws.String(queueARN), Events: created, Filter: keyPrefix("queue-")}},
			TopicConfigurations: []types.TopicConfiguration{{
				TopicArn: aws.String(notificationTopic(t, bucket+"-topic", topicQueueARN)), Events: created, Filter: keyPrefix("topic-"),
			}},
			LambdaFunctionConfigurations: []types.LambdaFunctionConfiguration{{
				LambdaFunctionArn: aws.String(functionARN), Events: created, Filter: keyPrefix("function-"),
			}},
			EventBridgeConfiguration: &types.EventBridgeConfiguration{},
		},
	}); err != nil {
		t.Fatalf("PutBucketNotificationConfiguration: %v", err)
	}

	for _, key := range keys {
		if _, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader("x")}); err != nil {
			t.Fatalf("PutObject(%s): %v", key, err)
		}
	}

	for destination, delivered := range map[string]struct {
		message string
		want    []string
	}{
		"queue":       {fromQueue(), []string{"aws:s3", "ObjectCreated:Put", bucket, "queue-key"}},
		"topic":       {fromTopic(), []string{"Amazon S3 Notification", "ObjectCreated:Put", "topic-key"}},
		"function":    {fromFunction(), []string{"aws:s3", "ObjectCreated:Put", "function-key"}},
		"EventBridge": {fromRule(), []string{"aws.s3", "Object Created", bucket}},
	} {
		for _, want := range delivered.want {
			if !strings.Contains(delivered.message, want) {
				t.Errorf("%s got %s, want it to name %q", destination, delivered.message, want)
			}
		}
	}
}
