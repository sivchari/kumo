//go:build go1.27

package kumo_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/sivchari/kumo"
)

// newEndpoint starts a loopback endpoint that reports the path of each request
// it receives. It runs outside of any bubble, as the endpoint of a delivery
// does: the in-memory network of NewTestServer reaches only the emulator.
func newEndpoint(t *testing.T, status int) (string, <-chan string) {
	t.Helper()

	paths := make(chan string, 16)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)

		paths <- r.URL.Path
	}))
	t.Cleanup(endpoint.Close)

	return endpoint.URL, paths
}

// awaitPath fails the test unless the next request the endpoint received, or
// receives within a few seconds, is for path.
func awaitPath(t *testing.T, paths <-chan string, path string) {
	t.Helper()

	select {
	case got := <-paths:
		if got != path {
			t.Fatalf("request for %q, want %q", got, path)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no request for %q", path)
	}
}

// Not parallel: see TestNewTestServerHealth.
func TestNewTestServerAfterSynctestSNS(t *testing.T) {
	endpoint, paths := newEndpoint(t, http.StatusOK)

	// Subscribing posts a confirmation to the endpoint.
	subscribe := func(t *testing.T, path string) (*sns.Client, *string) {
		t.Helper()

		client := sns.NewFromConfig(bubbleConfig(kumo.NewTestServer(t)))

		topic, err := client.CreateTopic(t.Context(), &sns.CreateTopicInput{Name: aws.String("kumo-bubble")})
		if err != nil {
			t.Fatalf("create topic: %v", err)
		}

		if _, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
			TopicArn: topic.TopicArn, Protocol: aws.String("http"), Endpoint: aws.String(endpoint + path),
		}); err != nil {
			t.Fatalf("subscribe: %v", err)
		}

		return client, topic.TopicArn
	}

	synctest.Test(t, func(t *testing.T) { subscribe(t, "/bubble") })
	awaitPath(t, paths, "/bubble")

	client, topicARN := subscribe(t, "/outside")
	awaitPath(t, paths, "/outside")

	if _, err := client.DeleteTopic(t.Context(), &sns.DeleteTopicInput{TopicArn: topicARN}); err != nil {
		t.Fatalf("delete topic: %v", err)
	}
}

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
func TestNewTestServerAfterSynctestEventBridge(t *testing.T) {
	const name = "kumo-bubble-events"

	// An event goes through a rule to a topic, and from there to a queue.
	use := func(t *testing.T) {
		t.Helper()

		config := bubbleConfig(kumo.NewTestServer(t))
		queues := sqs.NewFromConfig(config)
		topics := sns.NewFromConfig(config)
		events := eventbridge.NewFromConfig(config)

		queue, err := queues.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String(name)})
		if err != nil {
			t.Fatalf("create queue: %v", err)
		}

		topic, err := topics.CreateTopic(t.Context(), &sns.CreateTopicInput{Name: aws.String(name)})
		if err != nil {
			t.Fatalf("create topic: %v", err)
		}

		subscription, err := topics.Subscribe(t.Context(), &sns.SubscribeInput{
			TopicArn: topic.TopicArn, Protocol: aws.String("sqs"),
			Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:" + name),
		})
		if err != nil {
			t.Fatalf("subscribe: %v", err)
		}

		if _, err := events.PutRule(t.Context(), &eventbridge.PutRuleInput{
			Name: aws.String(name), EventPattern: aws.String(`{"source":["kumo.bubble"]}`),
		}); err != nil {
			t.Fatalf("put rule: %v", err)
		}

		if _, err := events.PutTargets(t.Context(), &eventbridge.PutTargetsInput{
			Rule: aws.String(name), Targets: []types.Target{{Id: aws.String("topic"), Arn: topic.TopicArn}},
		}); err != nil {
			t.Fatalf("put targets: %v", err)
		}

		if _, err := events.PutEvents(t.Context(), &eventbridge.PutEventsInput{Entries: []types.PutEventsRequestEntry{
			{Source: aws.String("kumo.bubble"), DetailType: aws.String("test"), Detail: aws.String("{}")},
		}}); err != nil {
			t.Fatalf("put events: %v", err)
		}

		out, err := queues.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: queue.QueueUrl, WaitTimeSeconds: 20})
		if err != nil || len(out.Messages) != 1 {
			t.Fatalf("receive message: %d messages, %v", len(out.Messages), err)
		}

		if _, err := queues.DeleteMessage(t.Context(), &sqs.DeleteMessageInput{
			QueueUrl: queue.QueueUrl, ReceiptHandle: out.Messages[0].ReceiptHandle,
		}); err != nil {
			t.Fatalf("delete message: %v", err)
		}

		// Removed, so that the next use does not get the event twice.
		if _, err := topics.Unsubscribe(t.Context(), &sns.UnsubscribeInput{SubscriptionArn: subscription.SubscriptionArn}); err != nil {
			t.Fatalf("unsubscribe: %v", err)
		}
	}

	synctest.Test(t, use)
	use(t)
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
