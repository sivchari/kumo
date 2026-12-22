//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	sfntypes "github.com/aws/aws-sdk-go-v2/service/sfn/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

const ebQueueARNPrefix = "arn:aws:sqs:us-east-1:000000000000:"

// ebQueueMessage is the part of a received message that does not change between
// runs.
type ebQueueMessage struct {
	Source         string
	DetailType     string
	Detail         map[string]any
	MessageGroupID string
	Attributes     map[string]string
}

// createEventBridgeQueue creates a queue that is deleted when the test ends and
// returns its URL.
func createEventBridgeQueue(t *testing.T, client *sqs.Client, name string, attributes map[string]string) string {
	t.Helper()

	out, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
		QueueName:  aws.String(name),
		Attributes: attributes,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: out.QueueUrl})
	})

	return aws.ToString(out.QueueUrl)
}

func createEventBridgeFIFOQueue(t *testing.T, client *sqs.Client, name string) string {
	t.Helper()

	return createEventBridgeQueue(t, client, name, map[string]string{
		"FifoQueue":                 "true",
		"ContentBasedDeduplication": "true",
	})
}

// receiveEventBridgeMessage waits for one message on the queue and returns it
// without its dynamic fields. Message attributes are rendered as type:value.
func receiveEventBridgeMessage(t *testing.T, client *sqs.Client, queueURL string) ebQueueMessage {
	t.Helper()

	var message sqstypes.Message

	waitFor(t, ebTargetDeliveryTimeout, "event reaches the queue", func() bool {
		out, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
			QueueUrl:                    aws.String(queueURL),
			MessageAttributeNames:       []string{"All"},
			MessageSystemAttributeNames: []sqstypes.MessageSystemAttributeName{sqstypes.MessageSystemAttributeNameAll},
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Messages) == 0 {
			return false
		}

		message = out.Messages[0]

		return true
	})

	var event struct {
		Source     string         `json:"source"`
		DetailType string         `json:"detail-type"`
		Detail     map[string]any `json:"detail"`
	}

	if err := json.Unmarshal([]byte(aws.ToString(message.Body)), &event); err != nil {
		t.Fatalf("message body is not the event: %v: %s", err, aws.ToString(message.Body))
	}

	got := ebQueueMessage{
		Source:         event.Source,
		DetailType:     event.DetailType,
		Detail:         event.Detail,
		MessageGroupID: message.Attributes[string(sqstypes.MessageSystemAttributeNameMessageGroupId)],
		Attributes:     map[string]string{},
	}

	for name, value := range message.MessageAttributes {
		got.Attributes[name] = aws.ToString(value.DataType) + ":" + aws.ToString(value.StringValue)
	}

	return got
}

func TestEventBridge_TargetDeliverySettings(t *testing.T) {
	client := newEventBridgeClient(t)

	const (
		name   = "eb-target-settings"
		source = "test.settings"
	)

	bus := putEventBridgeTargetRule(t, client, name, source, ebtypes.Target{
		Id:               aws.String("target"),
		Arn:              aws.String(ebQueueARNPrefix + name + ".fifo"),
		SqsParameters:    &ebtypes.SqsParameters{MessageGroupId: aws.String("orders")},
		DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + name + "-dlq")},
		RetryPolicy: &ebtypes.RetryPolicy{
			MaximumRetryAttempts:     aws.Int32(0),
			MaximumEventAgeInSeconds: aws.Int32(60),
		},
	})

	out, err := client.ListTargetsByRule(t.Context(), &eventbridge.ListTargetsByRuleInput{
		EventBusName: aws.String(bus),
		Rule:         aws.String(name + "-rule"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

func TestEventBridge_PutTargetsInvalidDeliverySettings(t *testing.T) {
	client := newEventBridgeClient(t)

	tests := []struct {
		name   string
		target ebtypes.Target
	}{
		{name: "retry_attempts_too_high", target: ebtypes.Target{
			RetryPolicy: &ebtypes.RetryPolicy{MaximumRetryAttempts: aws.Int32(186)},
		}},
		{name: "retry_attempts_negative", target: ebtypes.Target{
			RetryPolicy: &ebtypes.RetryPolicy{MaximumRetryAttempts: aws.Int32(-1)},
		}},
		{name: "event_age_too_low", target: ebtypes.Target{
			RetryPolicy: &ebtypes.RetryPolicy{MaximumEventAgeInSeconds: aws.Int32(59)},
		}},
		{name: "event_age_too_high", target: ebtypes.Target{
			RetryPolicy: &ebtypes.RetryPolicy{MaximumEventAgeInSeconds: aws.Int32(86401)},
		}},
		{name: "fifo_dead_letter_queue", target: ebtypes.Target{
			DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + "dlq.fifo")},
		}},
		{name: "dead_letter_topic", target: ebtypes.Target{
			DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String("arn:aws:sns:us-east-1:000000000000:dlq")},
		}},
		{name: "message_group_id_too_long", target: ebtypes.Target{
			SqsParameters: &ebtypes.SqsParameters{MessageGroupId: aws.String(strings.Repeat("g", 101))},
		}},
	}

	const rule = "eb-invalid-settings-rule"

	if _, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
		Name:         aws.String(rule),
		EventPattern: aws.String(`{"source": ["test.invalid-settings"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: aws.String(rule)})
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.target.Id = aws.String("target")
			tt.target.Arn = aws.String(ebQueueARNPrefix + "eb-invalid-settings")

			_, err := client.PutTargets(t.Context(), &eventbridge.PutTargetsInput{
				Rule:    aws.String(rule),
				Targets: []ebtypes.Target{tt.target},
			})

			var apiErr smithy.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected an API error, got %v", err)
			}

			golden.New(t).Assert(t.Name(), map[string]string{
				"code":    apiErr.ErrorCode(),
				"message": apiErr.ErrorMessage(),
			})
		})
	}

	out, err := client.ListTargetsByRule(t.Context(), &eventbridge.ListTargetsByRuleInput{Rule: aws.String(rule)})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Targets) != 0 {
		t.Errorf("rejected requests stored %d targets", len(out.Targets))
	}
}

func TestEventBridge_PutTargetsExclusiveInputs(t *testing.T) {
	client := newEventBridgeClient(t)

	const (
		input = `{"static": true}`
		path  = "$.detail"
		rule  = "eb-exclusive-inputs-rule"
	)

	transformer := &ebtypes.InputTransformer{InputTemplate: aws.String(`"constant"`)}

	tests := []struct {
		name   string
		target ebtypes.Target
	}{
		{name: "input_and_input_path", target: ebtypes.Target{Input: aws.String(input), InputPath: aws.String(path)}},
		{name: "input_and_transformer", target: ebtypes.Target{Input: aws.String(input), InputTransformer: transformer}},
		{name: "input_path_and_transformer", target: ebtypes.Target{InputPath: aws.String(path), InputTransformer: transformer}},
	}

	if _, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
		Name:         aws.String(rule),
		EventPattern: aws.String(`{"source": ["test.exclusive-inputs"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: aws.String(rule)})
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.target.Id = aws.String("target")
			tt.target.Arn = aws.String(ebQueueARNPrefix + "eb-exclusive-inputs")

			_, err := client.PutTargets(t.Context(), &eventbridge.PutTargetsInput{
				Rule:    aws.String(rule),
				Targets: []ebtypes.Target{tt.target},
			})

			var apiErr smithy.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected an API error, got %v", err)
			}

			golden.New(t).Assert(t.Name(), map[string]string{
				"code":    apiErr.ErrorCode(),
				"message": apiErr.ErrorMessage(),
			})
		})
	}

	out, err := client.ListTargetsByRule(t.Context(), &eventbridge.ListTargetsByRuleInput{Rule: aws.String(rule)})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Targets) != 0 {
		t.Errorf("rejected requests stored %d targets", len(out.Targets))
	}
}

func TestEventBridge_PutEvents_FIFOQueueTarget(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)

	tests := []struct {
		name    string
		groupID string
		detail  string
	}{
		{name: "static", groupID: "orders", detail: `{"orderId": "o-1"}`},
		{name: "json_path", groupID: "$.detail.orderId", detail: `{"orderId": "o-1"}`},
		{name: "json_path_array_index", groupID: "$.detail.ids[1]", detail: `{"ids": ["o-1", "o-2"]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "eb-fifo-" + strings.ReplaceAll(tt.name, "_", "-")
			source := "test.fifo." + tt.name
			queueURL := createEventBridgeFIFOQueue(t, sqsClient, name+".fifo")

			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:            aws.String("target"),
				Arn:           aws.String(ebQueueARNPrefix + name + ".fifo"),
				SqsParameters: &ebtypes.SqsParameters{MessageGroupId: aws.String(tt.groupID)},
			})

			out, err := ebClient.PutEvents(t.Context(), &eventbridge.PutEventsInput{
				Entries: []ebtypes.PutEventsRequestEntry{{
					EventBusName: aws.String(bus),
					Source:       aws.String(source),
					DetailType:   aws.String("OrderCreated"),
					Detail:       aws.String(tt.detail),
				}},
			})
			if err != nil {
				t.Fatal(err)
			}

			if out.FailedEntryCount != 0 {
				t.Fatalf("PutEvents rejected %d entries", out.FailedEntryCount)
			}

			golden.New(t).Assert(t.Name(), receiveEventBridgeMessage(t, sqsClient, queueURL))
		})
	}
}

// TestEventBridge_PutEvents_InputPathSelection verifies what a target with
// InputPath receives: the selected part of the event, and nothing of the event
// when the path selects nothing.
func TestEventBridge_PutEvents_InputPathSelection(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)

	tests := []struct {
		name string
		path string
	}{
		{name: "array_index", path: "$.detail.items[1].id"},
		{name: "null_value", path: "$.detail.note"},
		{name: "no_match", path: "$.detail.items[5].id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "eb-input-path-" + strings.ReplaceAll(tt.name, "_", "-")
			source := "test.inputpath." + tt.name
			queueURL := createEventBridgeQueue(t, sqsClient, name, nil)

			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:        aws.String("target"),
				Arn:       aws.String(ebQueueARNPrefix + name),
				InputPath: aws.String(tt.path),
			})

			out, err := ebClient.PutEvents(t.Context(), &eventbridge.PutEventsInput{
				Entries: []ebtypes.PutEventsRequestEntry{{
					EventBusName: aws.String(bus),
					Source:       aws.String(source),
					DetailType:   aws.String("OrderCreated"),
					Detail:       aws.String(`{"items": [{"id": "first"}, {"id": "second"}], "note": null}`),
				}},
			})
			if err != nil {
				t.Fatal(err)
			}

			if out.FailedEntryCount != 0 {
				t.Fatalf("PutEvents rejected %d entries", out.FailedEntryCount)
			}

			var body string

			waitFor(t, ebTargetDeliveryTimeout, "input reaches the queue", func() bool {
				received, err := sqsClient.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: aws.String(queueURL)})
				if err != nil {
					t.Fatal(err)
				}

				if len(received.Messages) == 0 {
					return false
				}

				body = aws.ToString(received.Messages[0].Body)

				return true
			})

			golden.New(t).Assert(t.Name(), body)
		})
	}
}

// TestEventBridge_PutEvents_DeadLetterQueue verifies the failures that reach
// the dead-letter queue without being retried.
func TestEventBridge_PutEvents_DeadLetterQueue(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)
	snsClient := newSNSClient(t)
	sfnClient := newSFNClient(t)

	tests := []struct {
		name      string
		targetARN func(t *testing.T) string
	}{
		{name: "missing_queue", targetARN: func(*testing.T) string {
			return ebQueueARNPrefix + "eb-dlq-no-such-queue"
		}},
		{name: "missing_function", targetARN: func(*testing.T) string {
			return "arn:aws:lambda:us-east-1:000000000000:function:eb-dlq-no-such-function"
		}},
		{name: "missing_api_destination", targetARN: func(*testing.T) string {
			return "arn:aws:events:us-east-1:000000000000:api-destination/eb-dlq-no-such-destination"
		}},
		{name: "fifo_without_group_id", targetARN: func(t *testing.T) string {
			createEventBridgeFIFOQueue(t, sqsClient, "eb-dlq-no-group.fifo")

			return ebQueueARNPrefix + "eb-dlq-no-group.fifo"
		}},
		{name: "deleted_topic", targetARN: func(t *testing.T) string {
			topic, err := snsClient.CreateTopic(t.Context(), &sns.CreateTopicInput{Name: aws.String("eb-dlq-deleted-topic")})
			if err != nil {
				t.Fatal(err)
			}

			if _, err := snsClient.DeleteTopic(t.Context(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn}); err != nil {
				t.Fatal(err)
			}

			return aws.ToString(topic.TopicArn)
		}},
		{name: "deleted_state_machine", targetARN: func(t *testing.T) string {
			arn := createEventBridgeTargetStateMachine(t, sfnClient, "eb-dlq-deleted-machine", sfntypes.StateMachineTypeStandard)

			if _, err := sfnClient.DeleteStateMachine(t.Context(), &sfn.DeleteStateMachineInput{StateMachineArn: aws.String(arn)}); err != nil {
				t.Fatal(err)
			}

			return arn
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "eb-dlq-" + strings.ReplaceAll(tt.name, "_", "-")
			source := "test.dlq." + tt.name
			dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)

			targetARN := tt.targetARN(t)
			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:               aws.String("target"),
				Arn:              aws.String(targetARN),
				DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + name + "-dlq")},
			})

			putEventBridgeOrderEvent(t, ebClient, bus, source)

			got := receiveEventBridgeMessage(t, sqsClient, dlqURL)

			// Checked here and left out of the golden file, because a state
			// machine ARN carries a per-run suffix.
			if want := "String:" + targetARN; got.Attributes["TARGET_ARN"] != want {
				t.Errorf("TARGET_ARN = %q, want %q", got.Attributes["TARGET_ARN"], want)
			}

			delete(got.Attributes, "TARGET_ARN")

			golden.New(t).Assert(t.Name(), got)
		})
	}
}

// TestEventBridge_PutEvents_DeletedAPIDestination verifies that retries to an
// API destination end once it is deleted, with the event dead-lettered.
func TestEventBridge_PutEvents_DeletedAPIDestination(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)
	ctx := t.Context()

	const (
		name   = "eb-deleted-destination"
		source = "test.deleted.destination"
	)

	called := make(chan struct{}, 1)
	var calls atomic.Int32

	// Retry-After leaves time to delete the destination before the retry.
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)

		select {
		case called <- struct{}{}:
		default:
		}
	}))
	t.Cleanup(endpoint.Close)

	connection, err := ebClient.CreateConnection(ctx, &eventbridge.CreateConnectionInput{
		Name:              aws.String(name),
		AuthorizationType: ebtypes.ConnectionAuthorizationTypeApiKey,
		AuthParameters: &ebtypes.CreateConnectionAuthRequestParameters{
			ApiKeyAuthParameters: &ebtypes.CreateConnectionApiKeyAuthRequestParameters{
				ApiKeyName:  aws.String("x-api-key"),
				ApiKeyValue: aws.String("secret"),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = ebClient.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: aws.String(name)})
	})

	destination, err := ebClient.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
		Name:               aws.String(name),
		ConnectionArn:      connection.ConnectionArn,
		InvocationEndpoint: aws.String(endpoint.URL),
		HttpMethod:         ebtypes.ApiDestinationHttpMethodPost,
	})
	if err != nil {
		t.Fatal(err)
	}

	dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)

	bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
		Id:               aws.String("target"),
		Arn:              destination.ApiDestinationArn,
		DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + name + "-dlq")},
	})

	putEventBridgeOrderEvent(t, ebClient, bus, source)

	select {
	case <-called:
	case <-time.After(ebTargetDeliveryTimeout):
		t.Fatal("the endpoint received no request")
	}

	if _, err := ebClient.DeleteApiDestination(ctx, &eventbridge.DeleteApiDestinationInput{Name: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), receiveEventBridgeMessage(t, sqsClient, dlqURL))

	if got := calls.Load(); got != 1 {
		t.Errorf("endpoint was called %d times, want 1", got)
	}
}

// TestEventBridge_PutEvents_DeadLetterEnvelope verifies that a dead-letter
// message carries the delivered envelope and the ARN of its default-bus rule.
func TestEventBridge_PutEvents_DeadLetterEnvelope(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)
	ctx := t.Context()

	const (
		name   = "eb-dlq-envelope"
		source = "test.dlq.envelope"
	)

	dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)

	if _, err := ebClient.PutRule(ctx, &eventbridge.PutRuleInput{
		Name:         aws.String(name),
		EventPattern: aws.String(`{"source":["` + source + `"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = ebClient.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{
			Rule: aws.String(name), Ids: []string{"target"},
		})
		_, _ = ebClient.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: aws.String(name)})
	})

	if _, err := ebClient.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule: aws.String(name),
		Targets: []ebtypes.Target{{
			Id:               aws.String("target"),
			Arn:              aws.String(ebQueueARNPrefix + name + "-missing"),
			DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + name + "-dlq")},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := ebClient.PutEvents(ctx, &eventbridge.PutEventsInput{
		Entries: []ebtypes.PutEventsRequestEntry{{
			Source:     aws.String(source),
			DetailType: aws.String("OrderCreated"),
			Detail:     aws.String(`{"orderId": "o-1"}`),
			Time:       aws.Time(time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC)),
			Resources:  []string{"arn:aws:s3:::orders"},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	var message sqstypes.Message

	waitFor(t, ebTargetDeliveryTimeout, "event reaches the dead-letter queue", func() bool {
		out, err := sqsClient.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
			QueueUrl:              aws.String(dlqURL),
			MessageAttributeNames: []string{"All"},
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Messages) == 0 {
			return false
		}

		message = out.Messages[0]

		return true
	})

	var body map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(message.Body)), &body); err != nil {
		t.Fatalf("message body is not the event: %v", err)
	}

	delete(body, "id")

	golden.New(t).Assert(t.Name(), map[string]any{
		"Body":    body,
		"RuleArn": aws.ToString(message.MessageAttributes["RULE_ARN"].StringValue),
	})
}

// TestEventBridge_PutEvents_APIDestinationRedirect verifies that a redirect is
// not followed, so that the connection's credentials reach no other host, and
// that the event is dead-lettered without a retry.
func TestEventBridge_PutEvents_APIDestinationRedirect(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)
	ctx := t.Context()

	tests := []struct {
		name   string
		status int
	}{
		{name: "found", status: http.StatusFound},
		{name: "temporary_redirect", status: http.StatusTemporaryRedirect},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "eb-redirect-" + strings.ReplaceAll(tt.name, "_", "-")
			source := "test.redirect." + tt.name

			var redirected, followed atomic.Int32

			other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				followed.Add(1)
			}))
			t.Cleanup(other.Close)

			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				redirected.Add(1)
				http.Redirect(w, r, other.URL, tt.status)
			}))
			t.Cleanup(endpoint.Close)

			connection, err := ebClient.CreateConnection(ctx, &eventbridge.CreateConnectionInput{
				Name:              aws.String(name),
				AuthorizationType: ebtypes.ConnectionAuthorizationTypeApiKey,
				AuthParameters: &ebtypes.CreateConnectionAuthRequestParameters{
					ApiKeyAuthParameters: &ebtypes.CreateConnectionApiKeyAuthRequestParameters{
						ApiKeyName:  aws.String("x-api-key"),
						ApiKeyValue: aws.String("secret"),
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = ebClient.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: aws.String(name)})
			})

			destination, err := ebClient.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
				Name:               aws.String(name),
				ConnectionArn:      connection.ConnectionArn,
				InvocationEndpoint: aws.String(endpoint.URL),
				HttpMethod:         ebtypes.ApiDestinationHttpMethodPost,
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = ebClient.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: aws.String(name)})
			})

			dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)

			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:               aws.String("target"),
				Arn:              destination.ApiDestinationArn,
				DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + name + "-dlq")},
			})

			putEventBridgeOrderEvent(t, ebClient, bus, source)

			golden.New(t).Assert(t.Name(), receiveEventBridgeMessage(t, sqsClient, dlqURL))

			if got := followed.Load(); got != 0 {
				t.Errorf("redirect target received %d requests, want none", got)
			}

			if got := redirected.Load(); got != 1 {
				t.Errorf("endpoint was called %d times, want 1", got)
			}
		})
	}
}

// TestEventBridge_PutEvents_APIDestinationAuthorization verifies that requests
// to an API destination carry the credentials of its connection.
func TestEventBridge_PutEvents_APIDestinationAuthorization(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	ctx := t.Context()

	tests := []struct {
		name          string
		authorization ebtypes.ConnectionAuthorizationType
		parameters    *ebtypes.CreateConnectionAuthRequestParameters
		header        string
		want          string
	}{
		{
			name:          "api_key",
			authorization: ebtypes.ConnectionAuthorizationTypeApiKey,
			parameters: &ebtypes.CreateConnectionAuthRequestParameters{
				ApiKeyAuthParameters: &ebtypes.CreateConnectionApiKeyAuthRequestParameters{
					ApiKeyName:  aws.String("x-api-key"),
					ApiKeyValue: aws.String("key-value"),
				},
			},
			header: "X-Api-Key",
			want:   "key-value",
		},
		{
			name:          "basic",
			authorization: ebtypes.ConnectionAuthorizationTypeBasic,
			parameters: &ebtypes.CreateConnectionAuthRequestParameters{
				BasicAuthParameters: &ebtypes.CreateConnectionBasicAuthRequestParameters{
					Username: aws.String("user"),
					Password: aws.String("pass"),
				},
			},
			header: "Authorization",
			want:   "Basic dXNlcjpwYXNz",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "eb-auth-" + strings.ReplaceAll(tt.name, "_", "-")
			source := "test.auth." + tt.name
			received := make(chan string, 1)

			endpoint := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				select {
				case received <- r.Header.Get(tt.header):
				default:
				}
			}))
			t.Cleanup(endpoint.Close)

			connection, err := ebClient.CreateConnection(ctx, &eventbridge.CreateConnectionInput{
				Name:              aws.String(name),
				AuthorizationType: tt.authorization,
				AuthParameters:    tt.parameters,
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = ebClient.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: aws.String(name)})
			})

			destination, err := ebClient.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
				Name:               aws.String(name),
				ConnectionArn:      connection.ConnectionArn,
				InvocationEndpoint: aws.String(endpoint.URL),
				HttpMethod:         ebtypes.ApiDestinationHttpMethodPost,
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = ebClient.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: aws.String(name)})
			})

			// The connection's value wins over the target's for the same header.
			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:             aws.String("target"),
				Arn:            destination.ApiDestinationArn,
				HttpParameters: &ebtypes.HttpParameters{HeaderParameters: map[string]string{tt.header: "from-target"}},
			})

			putEventBridgeOrderEvent(t, ebClient, bus, source)

			select {
			case got := <-received:
				if got != tt.want {
					t.Errorf("%s = %q, want %q", tt.header, got, tt.want)
				}
			case <-time.After(ebTargetDeliveryTimeout):
				t.Fatal("the endpoint received no request")
			}
		})
	}
}

// TestEventBridge_PutEvents_RetryPolicy verifies how often an API destination
// is called before the event reaches the dead-letter queue.
func TestEventBridge_PutEvents_RetryPolicy(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)
	ctx := t.Context()

	tests := []struct {
		name       string
		status     int
		maxRetries int32
		wantCalls  int32
		retryAfter string
		// minElapsed is the least time the calls must be spread over.
		minElapsed time.Duration
	}{
		{name: "retries_exhausted", status: http.StatusInternalServerError, maxRetries: 2, wantCalls: 3},
		{name: "no_retries_allowed", status: http.StatusTooManyRequests, maxRetries: 0, wantCalls: 1},
		{name: "not_retryable", status: http.StatusBadRequest, maxRetries: 2, wantCalls: 1},
		{name: "retry_after_negative", status: http.StatusServiceUnavailable, maxRetries: 2, wantCalls: 1, retryAfter: "-1"},
		{name: "retry_after_seconds", status: http.StatusTooManyRequests, maxRetries: 1, wantCalls: 2, retryAfter: "1", minElapsed: time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "eb-retry-" + strings.ReplaceAll(tt.name, "_", "-")
			source := "test.retry." + tt.name

			var calls atomic.Int32

			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)

				if tt.retryAfter != "" {
					w.Header().Set("Retry-After", tt.retryAfter)
				}

				w.WriteHeader(tt.status)
			}))
			t.Cleanup(endpoint.Close)

			connection, err := ebClient.CreateConnection(ctx, &eventbridge.CreateConnectionInput{
				Name:              aws.String(name),
				AuthorizationType: ebtypes.ConnectionAuthorizationTypeApiKey,
				AuthParameters: &ebtypes.CreateConnectionAuthRequestParameters{
					ApiKeyAuthParameters: &ebtypes.CreateConnectionApiKeyAuthRequestParameters{
						ApiKeyName:  aws.String("x-api-key"),
						ApiKeyValue: aws.String("secret"),
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = ebClient.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: aws.String(name)})
			})

			destination, err := ebClient.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
				Name:               aws.String(name),
				ConnectionArn:      connection.ConnectionArn,
				InvocationEndpoint: aws.String(endpoint.URL),
				HttpMethod:         ebtypes.ApiDestinationHttpMethodPost,
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = ebClient.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: aws.String(name)})
			})

			dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)

			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:               aws.String("target"),
				Arn:              destination.ApiDestinationArn,
				DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + name + "-dlq")},
				RetryPolicy:      &ebtypes.RetryPolicy{MaximumRetryAttempts: aws.Int32(tt.maxRetries)},
			})

			start := time.Now()

			putEventBridgeOrderEvent(t, ebClient, bus, source)

			golden.New(t).Assert(t.Name(), receiveEventBridgeMessage(t, sqsClient, dlqURL))

			if got := calls.Load(); got != tt.wantCalls {
				t.Errorf("endpoint was called %d times, want %d", got, tt.wantCalls)
			}

			if elapsed := time.Since(start); elapsed < tt.minElapsed {
				t.Errorf("delivery failed after %s, want at least %s", elapsed, tt.minElapsed)
			}
		})
	}
}
