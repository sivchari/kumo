//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	sfntypes "github.com/aws/aws-sdk-go-v2/service/sfn/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/sivchari/golden"
)

const (
	ebTargetDeliveryTimeout = 15 * time.Second
	ebTargetPassDefinition  = `{"StartAt": "Pass", "States": {"Pass": {"Type": "Pass", "End": true}}}`
	ebTargetRoleARN         = "arn:aws:iam::000000000000:role/test-role"
)

// putEventBridgeTargetRule creates a custom event bus with a rule matching
// source and attaches target to it. Everything is deleted when the test ends.
// It returns the bus name.
func putEventBridgeTargetRule(t *testing.T, client *eventbridge.Client, name, source string, target ebtypes.Target) string {
	t.Helper()

	ctx := t.Context()
	bus := name + "-bus"
	rule := name + "-rule"

	if _, err := client.CreateEventBus(ctx, &eventbridge.CreateEventBusInput{Name: aws.String(bus)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name:         aws.String(rule),
		EventBusName: aws.String(bus),
		EventPattern: aws.String(`{"source": ["` + source + `"]}`),
		State:        ebtypes.RuleStateEnabled,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule:         aws.String(rule),
		EventBusName: aws.String(bus),
		Targets:      []ebtypes.Target{target},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanupCtx := context.Background()

		_, _ = client.RemoveTargets(cleanupCtx, &eventbridge.RemoveTargetsInput{
			EventBusName: aws.String(bus),
			Rule:         aws.String(rule),
			Ids:          []string{aws.ToString(target.Id)},
		})
		_, _ = client.DeleteRule(cleanupCtx, &eventbridge.DeleteRuleInput{EventBusName: aws.String(bus), Name: aws.String(rule)})
		_, _ = client.DeleteEventBus(cleanupCtx, &eventbridge.DeleteEventBusInput{Name: aws.String(bus)})
	})

	return bus
}

func putEventBridgeOrderEvent(t *testing.T, client *eventbridge.Client, bus, source string) {
	t.Helper()

	out, err := client.PutEvents(t.Context(), &eventbridge.PutEventsInput{
		Entries: []ebtypes.PutEventsRequestEntry{{
			EventBusName: aws.String(bus),
			Source:       aws.String(source),
			DetailType:   aws.String("OrderCreated"),
			Detail:       aws.String(`{"orderId": "o-1"}`),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if out.FailedEntryCount != 0 {
		t.Fatalf("PutEvents failed %d entries: %+v", out.FailedEntryCount, out.Entries)
	}
}

// createEventBridgeTargetStateMachine creates a pass-through state machine of
// the given type that is deleted when the test ends and returns its ARN. The
// name gets a unique suffix because DeleteStateMachine keeps the executions of
// the deleted machine, which a rerun against the same server would count.
func createEventBridgeTargetStateMachine(t *testing.T, client *sfn.Client, name string, smType sfntypes.StateMachineType) string {
	t.Helper()

	out, err := client.CreateStateMachine(t.Context(), &sfn.CreateStateMachineInput{
		Name:       aws.String(name + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)),
		Definition: aws.String(ebTargetPassDefinition),
		RoleArn:    aws.String(ebTargetRoleARN),
		Type:       smType,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteStateMachine(context.Background(), &sfn.DeleteStateMachineInput{StateMachineArn: out.StateMachineArn})
	})

	return aws.ToString(out.StateMachineArn)
}

// waitForSingleExecution waits for the state machine to have exactly one
// execution and returns its description once it has finished.
func waitForSingleExecution(t *testing.T, client *sfn.Client, stateMachineARN string) *sfn.DescribeExecutionOutput {
	t.Helper()

	var executionARN string

	waitFor(t, ebTargetDeliveryTimeout, "rule target starts an execution", func() bool {
		out, err := client.ListExecutions(t.Context(), &sfn.ListExecutionsInput{StateMachineArn: aws.String(stateMachineARN)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Executions) == 0 {
			return false
		}

		executionARN = aws.ToString(out.Executions[0].ExecutionArn)

		return true
	})

	list, err := client.ListExecutions(t.Context(), &sfn.ListExecutionsInput{StateMachineArn: aws.String(stateMachineARN)})
	if err != nil {
		t.Fatal(err)
	}

	if len(list.Executions) != 1 {
		t.Fatalf("got %d executions, want 1", len(list.Executions))
	}

	return waitForSFNExecutionTerminal(t, client, executionARN)
}

var ebTargetExecutionIgnoredFields = []string{"ExecutionArn", "StateMachineArn", "Name", "StartDate", "StopDate", "ResultMetadata"}

// TestEventBridge_PutEvents_StateMachineDelivery verifies that a rule target
// that is a Step Functions state machine starts an execution whose input is
// the event after the InputTransformer.
func TestEventBridge_PutEvents_StateMachineDelivery(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sfnClient := newSFNClient(t)

	const source = "eb.sfn.target"

	stateMachineARN := createEventBridgeTargetStateMachine(t, sfnClient, "eb-target-standard", sfntypes.StateMachineTypeStandard)

	bus := putEventBridgeTargetRule(t, ebClient, "eb-sfn-target", source, ebtypes.Target{
		Id:      aws.String("sfn-target"),
		Arn:     aws.String(stateMachineARN),
		RoleArn: aws.String(ebTargetRoleARN),
		InputTransformer: &ebtypes.InputTransformer{
			InputPathsMap: map[string]string{"order": "$.detail.orderId", "origin": "$.source"},
			InputTemplate: aws.String(`{"order": <order>, "origin": <origin>}`),
		},
	})

	putEventBridgeOrderEvent(t, ebClient, bus, source)

	exec := waitForSingleExecution(t, sfnClient, stateMachineARN)

	golden.New(t, golden.WithIgnoreFields(ebTargetExecutionIgnoredFields...)).Assert(t.Name(), exec)
}

// TestEventBridge_PutEvents_ExpressStateMachineDelivery verifies delivery to
// an EXPRESS state machine, with a constant Input that replaces the event.
func TestEventBridge_PutEvents_ExpressStateMachineDelivery(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	sfnClient := newSFNClient(t)

	const source = "eb.sfn.express.target"

	stateMachineARN := createEventBridgeTargetStateMachine(t, sfnClient, "eb-target-express", sfntypes.StateMachineTypeExpress)

	bus := putEventBridgeTargetRule(t, ebClient, "eb-sfn-express-target", source, ebtypes.Target{
		Id:    aws.String("sfn-express-target"),
		Arn:   aws.String(stateMachineARN),
		Input: aws.String(`{"static": true}`),
	})

	putEventBridgeOrderEvent(t, ebClient, bus, source)

	exec := waitForSingleExecution(t, sfnClient, stateMachineARN)

	golden.New(t, golden.WithIgnoreFields(ebTargetExecutionIgnoredFields...)).Assert(t.Name(), exec)
}

// TestEventBridge_PutEvents_SNSDelivery verifies that a rule target that is an
// SNS topic publishes the event after the InputTransformer, so the topic's SQS
// subscriptions receive it: as the bare message for a raw subscription and
// wrapped in the SNS notification for the other.
func TestEventBridge_PutEvents_SNSDelivery(t *testing.T) {
	ebClient := newEventBridgeClient(t)
	snsClient := newSNSClient(t)
	ctx := t.Context()

	const (
		source    = "eb.sns.target"
		rawQueue  = "eb-sns-target-raw-queue"
		wrapQueue = "eb-sns-target-wrapped-queue"
	)

	topicARN := createSNSTestTopic(t, snsClient, "eb-sns-target-topic", nil)
	rawQueueURL := createSNSTestQueue(t, rawQueue, nil)
	wrapQueueURL := createSNSTestQueue(t, wrapQueue, nil)

	subscribeSNSTestQueue(t, snsClient, topicARN, rawQueue)

	wrapSub, err := snsClient.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN,
		Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:" + wrapQueue),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = snsClient.Unsubscribe(context.Background(), &sns.UnsubscribeInput{SubscriptionArn: wrapSub.SubscriptionArn})
	})

	bus := putEventBridgeTargetRule(t, ebClient, "eb-sns-target", source, ebtypes.Target{
		Id:  aws.String("sns-target"),
		Arn: topicARN,
		InputTransformer: &ebtypes.InputTransformer{
			InputPathsMap: map[string]string{"order": "$.detail.orderId", "origin": "$.source"},
			InputTemplate: aws.String(`{"order": <order>, "origin": <origin>}`),
		},
	})

	putEventBridgeOrderEvent(t, ebClient, bus, source)

	raw := receiveSNSTestMessages(t, rawQueueURL, 1)
	golden.New(t).Assert(t.Name()+"_raw", snsDeliveredFrom(raw))

	wrapped := receiveSNSTestMessages(t, wrapQueueURL, 1)

	var notification struct {
		Type    string `json:"Type"`
		Message string `json:"Message"`
	}

	if err := json.Unmarshal([]byte(aws.ToString(wrapped[0].Body)), &notification); err != nil {
		t.Fatalf("subscription message is not an SNS notification: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_wrapped", notification)
}
