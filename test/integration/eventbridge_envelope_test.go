//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/sivchari/golden"
)

// putEventAndReceiveEnvelope routes an entry through a rule to a queue and
// returns the envelope the queue receives. source must match the entry's.
func putEventAndReceiveEnvelope(t *testing.T, name string, entry *ebtypes.PutEventsRequestEntry) map[string]any {
	t.Helper()

	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)

	queue, err := sqsClient.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = sqsClient.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: queue.QueueUrl})
	})

	bus := putEventBridgeTargetRule(t, ebClient, name, aws.ToString(entry.Source), ebtypes.Target{
		Id:  aws.String("target"),
		Arn: aws.String("arn:aws:sqs:us-east-1:000000000000:" + name),
	})
	entry.EventBusName = aws.String(bus)

	if _, err := ebClient.PutEvents(t.Context(), &eventbridge.PutEventsInput{
		Entries: []ebtypes.PutEventsRequestEntry{*entry},
	}); err != nil {
		t.Fatal(err)
	}

	var body string

	waitFor(t, ebTargetDeliveryTimeout, "event reaches the queue", func() bool {
		out, err := sqsClient.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: queue.QueueUrl})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Messages) == 0 {
			return false
		}

		body = aws.ToString(out.Messages[0].Body)

		return true
	})

	var envelope map[string]any
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		t.Fatalf("message body is not the event: %v: %s", err, body)
	}

	return envelope
}

func TestEventBridge_PutEvents_EnvelopeTimeAndResources(t *testing.T) {
	envelope := putEventAndReceiveEnvelope(t, "eb-envelope-given", &ebtypes.PutEventsRequestEntry{
		Source:     aws.String("test.envelope.given"),
		DetailType: aws.String("OrderCreated"),
		Detail:     aws.String(`{"orderId": "o-1"}`),
		Time:       aws.Time(time.Date(2020, 1, 2, 3, 4, 5, 0, time.FixedZone("JST", 9*60*60))),
		Resources:  []string{"arn:aws:s3:::orders", "arn:aws:s3:::invoices"},
	})

	delete(envelope, "id")

	golden.New(t).Assert(t.Name(), envelope)
}

func TestEventBridge_PutEvents_EnvelopeDefaults(t *testing.T) {
	// The envelope time has second precision.
	before := time.Now().Truncate(time.Second)

	envelope := putEventAndReceiveEnvelope(t, "eb-envelope-default", &ebtypes.PutEventsRequestEntry{
		Source:     aws.String("test.envelope.default"),
		DetailType: aws.String("OrderCreated"),
		Detail:     aws.String(`{"orderId": "o-1"}`),
	})

	value, ok := envelope["time"].(string)
	if !ok || !strings.HasSuffix(value, "Z") {
		t.Fatalf("time = %v, want a UTC timestamp", envelope["time"])
	}

	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}

	if at.Before(before) || at.After(time.Now()) {
		t.Errorf("time = %s, want the time of the PutEvents call", value)
	}

	delete(envelope, "id")
	delete(envelope, "time")

	golden.New(t).Assert(t.Name(), envelope)
}
