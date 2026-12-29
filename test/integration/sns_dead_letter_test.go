//go:build integration

package integration

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/sivchari/golden"
)

// snsDeadLetter is what a dead-letter queue received, recorded in goldens.
type snsDeadLetter struct {
	// Enveloped reports whether the body is a notification rather than the
	// message alone.
	Enveloped bool
	Message   string
	Trace     string
}

// snsDeadLetterOf reads a message of a dead-letter queue.
func snsDeadLetterOf(message sqstypes.Message) snsDeadLetter {
	var envelope struct {
		Message           string
		MessageAttributes map[string]struct{ Value string }
	}

	body := aws.ToString(message.Body)
	if json.Unmarshal([]byte(body), &envelope) != nil {
		return snsDeadLetter{Message: body, Trace: aws.ToString(message.MessageAttributes["trace"].StringValue)}
	}

	return snsDeadLetter{Enveloped: true, Message: envelope.Message, Trace: envelope.MessageAttributes["trace"].Value}
}

// createSNSTestDeadLetterQueue creates a queue and returns its URL, its ARN and
// the RedrivePolicy naming it.
func createSNSTestDeadLetterQueue(t *testing.T, name string, attrs map[string]string) (url, arn, policy string) {
	t.Helper()

	url = createSNSTestQueue(t, name, attrs)
	arn = "arn:aws:sqs:us-east-1:000000000000:" + name

	return url, arn, `{"deadLetterTargetArn":"` + arn + `"}`
}

// One subscriber of each kind that cannot be delivered to: each message has to
// reach the dead-letter queue in the form its subscriber was to receive.
func TestSNS_DeadLetterQueue(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, uniqueName("dlq-topic"), nil)
	queueURL, deadLetterARN, policy := createSNSTestDeadLetterQueue(t, uniqueName("dlq"), nil)

	// The endpoint confirms its subscription and refuses every notification.
	confirmations := make(chan string, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Amz-Sns-Message-Type") != "SubscriptionConfirmation" {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		body, _ := io.ReadAll(r.Body)
		confirmations <- string(body)
	}))
	t.Cleanup(endpoint.Close)

	subscriptions := []sns.SubscribeInput{
		{Protocol: aws.String("sqs"), Endpoint: aws.String(deadLetterARN + "-gone")},
		{Protocol: aws.String("lambda"), Endpoint: aws.String("arn:aws:lambda:us-east-1:000000000000:function:" + uniqueName("gone"))},
		{Protocol: aws.String("http"), Endpoint: aws.String(endpoint.URL)},
	}

	for _, input := range subscriptions {
		input.TopicArn = topicARN
		input.Attributes = map[string]string{"RedrivePolicy": policy}

		if aws.ToString(input.Protocol) == "http" {
			input.Attributes["RawMessageDelivery"] = "true"
		}

		if _, err := client.Subscribe(ctx, &input); err != nil {
			t.Fatal(err)
		}
	}

	var confirmation snsConfirmationMessage
	if err := json.Unmarshal([]byte(<-confirmations), &confirmation); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ConfirmSubscription(ctx, &sns.ConfirmSubscriptionInput{TopicArn: topicARN, Token: aws.String(confirmation.Token)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: topicARN,
		Message:  aws.String("undeliverable"),
		MessageAttributes: map[string]snstypes.MessageAttributeValue{
			"trace": {DataType: aws.String("String"), StringValue: aws.String("abc")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	got := make([]snsDeadLetter, 0, len(subscriptions))
	for _, message := range receiveSNSTestMessages(t, queueURL, len(subscriptions)) {
		got = append(got, snsDeadLetterOf(message))
	}

	// The queue gets them in no particular order; the raw one is put first.
	slices.SortFunc(got, func(a, b snsDeadLetter) int {
		return cmp.Compare(strconv.FormatBool(a.Enveloped), strconv.FormatBool(b.Enveloped))
	})

	golden.New(t).Assert(t.Name(), got)
}

func TestSNS_FIFODeadLetterQueue(t *testing.T) {
	client := newSNSClient(t)
	topicARN := createSNSTestTopic(t, client, "test-fifo-dlq-topic.fifo", map[string]string{"FifoTopic": "true"})
	queueURL, deadLetterARN, policy := createSNSTestDeadLetterQueue(t, "test-fifo-dlq.fifo", map[string]string{"FifoQueue": "true"})

	// The subscribed queue does not exist.
	if _, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
		TopicArn:   topicARN,
		Protocol:   aws.String("sqs"),
		Endpoint:   aws.String(deadLetterARN[:len(deadLetterARN)-len(".fifo")] + "-gone.fifo"),
		Attributes: map[string]string{"RedrivePolicy": policy},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.Publish(t.Context(), &sns.PublishInput{
		TopicArn:               topicARN,
		Message:                aws.String("undeliverable"),
		MessageGroupId:         aws.String("orders"),
		MessageDeduplicationId: aws.String("first"),
	}); err != nil {
		t.Fatal(err)
	}

	received := receiveSNSTestMessages(t, queueURL, 1)[0]

	if got := received.Attributes[string(sqstypes.MessageSystemAttributeNameMessageGroupId)]; got != "orders" {
		t.Errorf("MessageGroupId of the dead letter = %q, want orders", got)
	}
}

func TestSNS_RedrivePolicy(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, "test-redrive-policy-topic", nil)

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-redrive-policy-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.Unsubscribe(ctx, &sns.UnsubscribeInput{SubscriptionArn: sub.SubscriptionArn})
	})

	set := func(value string) error {
		_, err := client.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
			SubscriptionArn: sub.SubscriptionArn,
			AttributeName:   aws.String("RedrivePolicy"),
			AttributeValue:  aws.String(value),
		})

		return err
	}

	targets := map[string]string{
		"a_topic":           aws.ToString(topicARN),
		"another_account":   "arn:aws:sqs:us-east-1:111111111111:dead",
		"another_region":    "arn:aws:sqs:eu-west-1:000000000000:dead",
		"fifo_for_standard": "arn:aws:sqs:us-east-1:000000000000:dead.fifo",
	}

	got := map[string]snsError{
		"not_json":  snsErrorOf(t, set("{")),
		"no_target": snsErrorOf(t, set("{}")),
	}

	for name, target := range targets {
		got[name] = snsErrorOf(t, set(`{"deadLetterTargetArn":"`+target+`"}`))
	}

	golden.New(t).Assert(t.Name(), got)

	// An empty value removes the policy.
	for _, value := range []string{`{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:000000000000:dead"}`, ""} {
		if err := set(value); err != nil {
			t.Fatalf("RedrivePolicy %q: %v", value, err)
		}
	}

	attributes := snsSubscriptionAttributes(t, client, topicARN, aws.ToString(sub.SubscriptionArn))
	if policy, ok := attributes["RedrivePolicy"]; ok {
		t.Errorf("RedrivePolicy = %q, want none", policy)
	}
}
