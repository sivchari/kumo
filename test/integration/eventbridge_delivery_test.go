//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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

// createEventBridgeDestination creates an API destination with an API key
// connection, both deleted when the test ends, and returns its ARN.
func createEventBridgeDestination(
	t *testing.T, client *eventbridge.Client, name, endpoint string, method ebtypes.ApiDestinationHttpMethod,
) *string {
	t.Helper()

	connection, err := client.CreateConnection(t.Context(), &eventbridge.CreateConnectionInput{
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
		_, _ = client.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: aws.String(name)})
	})

	destination, err := client.CreateApiDestination(t.Context(), &eventbridge.CreateApiDestinationInput{
		Name:               aws.String(name),
		ConnectionArn:      connection.ConnectionArn,
		InvocationEndpoint: aws.String(endpoint),
		HttpMethod:         method,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: aws.String(name)})
	})

	return destination.ApiDestinationArn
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

			// The valid target comes first: one invalid target refuses them all.
			_, err := client.PutTargets(t.Context(), &eventbridge.PutTargetsInput{
				Rule: aws.String(rule),
				Targets: []ebtypes.Target{
					{Id: aws.String("valid"), Arn: aws.String(ebQueueARNPrefix + "eb-invalid-settings")},
					tt.target,
				},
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

// TestEventBridge_PutEvents_InputTransformer verifies that a delivery fills the
// variables of the event and the reserved ones of the rule that matched it.
func TestEventBridge_PutEvents_InputTransformer(t *testing.T) {
	client := newEventBridgeClient(t)
	queues := newSQSClient(t)
	queueURL := createEventBridgeQueue(t, queues, "eb-transform", nil)

	bus := putEventBridgeTargetRule(t, client, "eb-transform", "eb.transform", ebtypes.Target{
		Id:  aws.String("queue"),
		Arn: aws.String(ebQueueARNPrefix + "eb-transform"),
		InputTransformer: &ebtypes.InputTransformer{
			InputPathsMap: map[string]string{"order": "$.detail.orderId"},
			InputTemplate: aws.String(`{"order": "<order>", "rule": <aws.events.rule-name>, ` +
				`"arn": <aws.events.rule-arn>, "text": "<order> by <aws.events.rule-name>", ` +
				`"received": <aws.events.event.ingestion-time>}`),
		},
	})

	before := time.Now().Add(-time.Minute)

	putEventBridgeOrderEvent(t, client, bus, "eb.transform")

	var body string

	waitFor(t, ebTargetDeliveryTimeout, "the transformed event reaches the queue", func() bool {
		out, err := queues.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: aws.String(queueURL)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Messages) == 0 {
			return false
		}

		body = aws.ToString(out.Messages[0].Body)

		return true
	})

	var got map[string]string
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("message body is not the template: %v: %s", err, body)
	}

	received, err := time.Parse(time.RFC3339, got["received"])
	if err != nil || received.Before(before) {
		t.Errorf("ingestion time = %q, want the time of the PutEvents call", got["received"])
	}

	delete(got, "received")
	golden.New(t).Assert(t.Name(), got)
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

// TestEventBridge_PutEvents_DeadLetterEnvelope verifies that a dead-letter
// message carries the whole event, not the input of the target, and the ARN of
// its default-bus rule.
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
			Input:            aws.String(`{"constant": true}`),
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

			destination := createEventBridgeDestination(t, ebClient, name, endpoint.URL, ebtypes.ApiDestinationHttpMethodPost)

			dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)

			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:               aws.String("target"),
				Arn:              destination,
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

// receivedRequest is what a test endpoint saw of a request.
type receivedRequest struct {
	Method string
	Header map[string]string
	Query  string
	Body   string
}

// recordRequests starts an endpoint that answers reply and records the named
// headers of each request.
func recordRequests(t *testing.T, reply string, headers ...string) (string, chan receivedRequest) {
	t.Helper()

	received := make(chan receivedRequest, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}

		got := receivedRequest{Method: r.Method, Header: map[string]string{}, Query: r.URL.RawQuery, Body: string(body)}
		for _, name := range headers {
			got.Header[name] = r.Header.Get(name)
		}

		select {
		case received <- got:
		default:
		}

		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(endpoint.Close)

	return endpoint.URL, received
}

// TestEventBridge_PutEvents_APIDestinationOAuth verifies the token request of
// an OAuth connection, and the request that carries its token and the
// invocation parameters of the connection.
func TestEventBridge_PutEvents_APIDestinationOAuth(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()

	const name = "eb-oauth"

	tokenURL, tokenRequests := recordRequests(t,
		`{"access_token": "issued-token", "token_type": "Bearer", "expires_in": 3600}`,
		"Content-Type", "X-Token-Header")
	endpointURL, requests := recordRequests(t, "", "Authorization", "X-Shared", "X-Connection", "X-Target")

	connection, err := client.CreateConnection(ctx, &eventbridge.CreateConnectionInput{
		Name:              aws.String(name),
		AuthorizationType: ebtypes.ConnectionAuthorizationTypeOauthClientCredentials,
		AuthParameters: &ebtypes.CreateConnectionAuthRequestParameters{
			OAuthParameters: &ebtypes.CreateConnectionOAuthRequestParameters{
				AuthorizationEndpoint: aws.String(tokenURL + "/token?tenant=1"),
				HttpMethod:            ebtypes.ConnectionOAuthHttpMethodPost,
				ClientParameters: &ebtypes.CreateConnectionOAuthClientRequestParameters{
					ClientID: aws.String("client"), ClientSecret: aws.String("client secret"),
				},
				OAuthHttpParameters: &ebtypes.ConnectionHttpParameters{
					HeaderParameters:      []ebtypes.ConnectionHeaderParameter{{Key: aws.String("X-Token-Header"), Value: aws.String("token-header")}},
					QueryStringParameters: []ebtypes.ConnectionQueryStringParameter{{Key: aws.String("audience"), Value: aws.String("orders")}},
					BodyParameters:        []ebtypes.ConnectionBodyParameter{{Key: aws.String("scope"), Value: aws.String("read write")}},
				},
			},
			InvocationHttpParameters: &ebtypes.ConnectionHttpParameters{
				HeaderParameters: []ebtypes.ConnectionHeaderParameter{
					{Key: aws.String("X-Connection"), Value: aws.String("connection-header")},
					{Key: aws.String("X-Shared"), Value: aws.String("connection")},
				},
				QueryStringParameters: []ebtypes.ConnectionQueryStringParameter{{Key: aws.String("from"), Value: aws.String("connection")}},
				BodyParameters:        []ebtypes.ConnectionBodyParameter{{Key: aws.String("apiVersion"), Value: aws.String("2")}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: aws.String(name)})
	})

	destination, err := client.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
		Name: aws.String(name), ConnectionArn: connection.ConnectionArn,
		InvocationEndpoint: aws.String(endpointURL), HttpMethod: ebtypes.ApiDestinationHttpMethodPost,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: aws.String(name)})
	})

	bus := putEventBridgeTargetRule(t, client, name, "eb.oauth", ebtypes.Target{
		Id:             aws.String("target"),
		Arn:            destination.ApiDestinationArn,
		Input:          aws.String(`{"order":"o-1"}`),
		HttpParameters: &ebtypes.HttpParameters{HeaderParameters: map[string]string{"X-Shared": "target", "X-Target": "target"}},
	})

	putEventBridgeOrderEvent(t, client, bus, "eb.oauth")

	got := map[string]receivedRequest{}

	for name, ch := range map[string]chan receivedRequest{"token": tokenRequests, "invocation": requests} {
		select {
		case got[name] = <-ch:
		case <-time.After(ebTargetDeliveryTimeout):
			t.Fatalf("no %s request arrived", name)
		}
	}

	golden.New(t).Assert(t.Name(), got)
}

// TestEventBridge_PutEvents_APIDestinationRequest verifies the request that an
// API destination receives: its method, the path, query and header parameters
// of the target, and the event.
func TestEventBridge_PutEvents_APIDestinationRequest(t *testing.T) {
	client := newEventBridgeClient(t)

	const (
		name   = "eb-destination-request"
		source = "test.destination.request"
	)

	received := make(chan map[string]string, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var event struct {
			Source string `json:"source"`
		}

		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Errorf("request body is not the event: %v", err)
		}

		select {
		case received <- map[string]string{
			"method":      r.Method,
			"path":        r.URL.EscapedPath(),
			"query":       r.URL.RawQuery,
			"header":      r.Header.Get("X-Order"),
			"contentType": r.Header.Get("Content-Type"),
			"userAgent":   r.Header.Get("User-Agent"),
			"source":      event.Source,
		}:
		default:
		}
	}))
	t.Cleanup(endpoint.Close)

	destination := createEventBridgeDestination(t, client, name, endpoint.URL+"/orders/*", ebtypes.ApiDestinationHttpMethodPut)
	// The ARN of another region still finds the destination of that name.
	arn := strings.Replace(aws.ToString(destination), "us-east-1", "eu-west-1", 1)

	bus := putEventBridgeTargetRule(t, client, name, source, ebtypes.Target{
		Id:  aws.String("target"),
		Arn: aws.String(arn),
		HttpParameters: &ebtypes.HttpParameters{
			PathParameterValues:   []string{"o 1"},
			QueryStringParameters: map[string]string{"priority": "high"},
			HeaderParameters:      map[string]string{"X-Order": "o-1"},
		},
	})

	putEventBridgeOrderEvent(t, client, bus, source)

	select {
	case got := <-received:
		golden.New(t).Assert(t.Name(), got)
	case <-time.After(ebTargetDeliveryTimeout):
		t.Fatal("the endpoint received no request")
	}
}

// TestEventBridge_PutEvents_RetryPolicy verifies how often an API destination
// is called before the event reaches the dead-letter queue.
func TestEventBridge_PutEvents_RetryPolicy(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)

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

			destination := createEventBridgeDestination(t, ebClient, name, endpoint.URL, ebtypes.ApiDestinationHttpMethodPost)

			dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)

			bus := putEventBridgeTargetRule(t, ebClient, name, source, ebtypes.Target{
				Id:               aws.String("target"),
				Arn:              destination,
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
