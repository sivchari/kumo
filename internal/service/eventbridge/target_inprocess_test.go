package eventbridge

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

const (
	testSNSTopicARN     = "arn:aws:sns:us-east-1:000000000000:orders"
	testStateMachineARN = "arn:aws:states:us-east-1:000000000000:stateMachine:order-flow"
	testDeliveryTimeout = 10 * time.Second
	testOrderIDPath     = "$.detail.orderId"
	testConstantInput   = `{"static":true}`
)

func TestIsSNSArn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		arn  string
		want bool
	}{
		{name: "topic", arn: testSNSTopicARN, want: true},
		{name: "FIFO topic", arn: "arn:aws:sns:us-east-1:000000000000:orders.fifo", want: true},
		{name: "subscription is not a topic", arn: "arn:aws:sns:us-east-1:000000000000:orders:1234", want: false},
		{name: "SQS queue", arn: "arn:aws:sqs:us-east-1:000000000000:orders", want: false},
		{name: "topic name containing sns", arn: "arn:aws:sqs:us-east-1:000000000000:sns", want: false},
		{name: "missing topic name", arn: "arn:aws:sns:us-east-1:000000000000:", want: false},
		{name: "truncated", arn: "arn:aws:sns", want: false},
		{name: "not an ARN", arn: "orders", want: false},
		{name: "empty", arn: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := isSNSArn(tt.arn); got != tt.want {
				t.Errorf("isSNSArn(%q) = %v, want %v", tt.arn, got, tt.want)
			}
		})
	}
}

func TestIsStateMachineArn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		arn  string
		want bool
	}{
		{name: "state machine", arn: testStateMachineARN, want: true},
		{name: "state machine alias", arn: testStateMachineARN + ":live", want: true},
		{name: "execution", arn: "arn:aws:states:us-east-1:000000000000:execution:order-flow:run-1", want: false},
		{name: "activity", arn: "arn:aws:states:us-east-1:000000000000:activity:worker", want: false},
		{name: "Lambda function", arn: "arn:aws:lambda:us-east-1:000000000000:function:order-flow", want: false},
		{name: "missing state machine name", arn: "arn:aws:states:us-east-1:000000000000:stateMachine:", want: false},
		{name: "truncated", arn: "arn:aws:states:us-east-1:000000000000:stateMachine", want: false},
		{name: "empty", arn: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := isStateMachineArn(tt.arn); got != tt.want {
				t.Errorf("isStateMachineArn(%q) = %v, want %v", tt.arn, got, tt.want)
			}
		})
	}
}

type deliveredCall struct {
	arn     string
	payload string
}

type fakeSNSPublisher struct {
	calls chan deliveredCall
}

func (f *fakeSNSPublisher) Publish(_ context.Context, topicARN, message string) error {
	f.calls <- deliveredCall{arn: topicARN, payload: message}

	return nil
}

type fakeStateMachineStarter struct {
	calls chan deliveredCall
}

func (f *fakeStateMachineStarter) StartExecution(_ context.Context, stateMachineARN, input string) error {
	f.calls <- deliveredCall{arn: stateMachineARN, payload: input}

	return nil
}

func receiveDelivery(t *testing.T, calls <-chan deliveredCall) deliveredCall {
	t.Helper()

	select {
	case call := <-calls:
		return call
	case <-time.After(testDeliveryTimeout):
		t.Fatal("timed out waiting for the target delivery")
	}

	return deliveredCall{}
}

// putRuleWithTarget creates a rule matching source and attaches target to it.
func putRuleWithTarget(t *testing.T, s *MemoryStorage, source string, target *TargetInput) {
	t.Helper()

	ctx := context.Background()

	if _, err := s.PutRule(ctx, &PutRuleRequest{
		Name:         "rule-" + source,
		EventPattern: `{"source":["` + source + `"]}`,
		State:        string(RuleStateEnabled),
	}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	if _, err := s.PutTargets(ctx, "", "rule-"+source, []TargetInput{*target}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}
}

func putOrderEvent(t *testing.T, s *MemoryStorage, source string) {
	t.Helper()

	if _, err := s.PutEvents(context.Background(), []PutEventsRequestEntry{
		{Source: source, DetailType: testDetailTypeOrder, Detail: `{"orderId":"o-1"}`},
	}); err != nil {
		t.Fatalf("PutEvents: %v", err)
	}
}

func TestPutEvents_DeliversToSNSTarget(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	publisher := &fakeSNSPublisher{calls: make(chan deliveredCall, 1)}
	s.SetSNSPublisher(publisher)

	putRuleWithTarget(t, s, "sns.target", &TargetInput{
		ID:  testTargetID1,
		Arn: testSNSTopicARN,
		InputTransformer: &InputTransformerInput{
			InputPathsMap: map[string]string{"order": testOrderIDPath},
			InputTemplate: `{"id":<order>}`,
		},
	})
	putOrderEvent(t, s, "sns.target")

	call := receiveDelivery(t, publisher.calls)

	if call.arn != testSNSTopicARN {
		t.Errorf("topic = %q, want %q", call.arn, testSNSTopicARN)
	}

	if want := `{"id":"o-1"}`; call.payload != want {
		t.Errorf("message = %q, want %q", call.payload, want)
	}
}

func TestPutEvents_DeliversToStateMachineTarget(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	starter := &fakeStateMachineStarter{calls: make(chan deliveredCall, 1)}
	s.SetStateMachineStarter(starter)

	putRuleWithTarget(t, s, "sfn.target", &TargetInput{ID: testTargetID1, Arn: testStateMachineARN})
	putOrderEvent(t, s, "sfn.target")

	call := receiveDelivery(t, starter.calls)

	if call.arn != testStateMachineARN {
		t.Errorf("state machine = %q, want %q", call.arn, testStateMachineARN)
	}

	var event struct {
		Source string `json:"source"`
		Detail struct {
			OrderID string `json:"orderId"`
		} `json:"detail"`
	}

	if err := json.Unmarshal([]byte(call.payload), &event); err != nil {
		t.Fatalf("input is not the event JSON: %v: %s", err, call.payload)
	}

	if event.Source != "sfn.target" || event.Detail.OrderID != "o-1" {
		t.Errorf("input = %s, want the full event", call.payload)
	}
}

func TestPutEvents_ConstantInputReplacesEvent(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	starter := &fakeStateMachineStarter{calls: make(chan deliveredCall, 1)}
	s.SetStateMachineStarter(starter)

	putRuleWithTarget(t, s, "input.target", &TargetInput{ID: testTargetID1, Arn: testStateMachineARN, Input: testConstantInput})
	putOrderEvent(t, s, "input.target")

	if call := receiveDelivery(t, starter.calls); call.payload != testConstantInput {
		t.Errorf("input = %q, want %q", call.payload, testConstantInput)
	}
}

type fakeFunctionInvoker struct {
	calls chan deliveredCall
}

func (f *fakeFunctionInvoker) InvokeAsync(_ context.Context, functionARN string, payload []byte) error {
	f.calls <- deliveredCall{arn: functionARN, payload: string(payload)}

	return nil
}

func TestPutEvents_DeliversToQueueTarget(t *testing.T) {
	t.Parallel()

	const queueARN = "arn:aws:sqs:us-east-1:000000000000:orders.fifo"

	s := NewMemoryStorage()
	queues := &queueLog{}
	s.SetQueueSender(queues)

	putRuleWithTarget(t, s, "sqs.target", &TargetInput{
		ID:            testTargetID1,
		Arn:           queueARN,
		Input:         testConstantInput,
		SQSParameters: &SQSParameters{MessageGroupID: testOrderIDPath},
	})
	putOrderEvent(t, s, "sqs.target")
	s.deliveries.Wait()

	got := queues.all()
	if len(got) != 1 {
		t.Fatalf("messages = %d, want 1", len(got))
	}

	want := sentMessage{queueARN: queueARN, body: testConstantInput, groupID: "o-1"}
	if got[0].queueARN != want.queueARN || got[0].body != want.body || got[0].groupID != want.groupID || len(got[0].attributes) != 0 {
		t.Errorf("message = %+v, want %+v", got[0], want)
	}
}

func TestPutEvents_DeliversToFunctionTarget(t *testing.T) {
	t.Parallel()

	const functionARN = "arn:aws:lambda:us-east-1:000000000000:function:ship"

	s := NewMemoryStorage()
	invoker := &fakeFunctionInvoker{calls: make(chan deliveredCall, 1)}
	s.SetFunctionInvoker(invoker)

	putRuleWithTarget(t, s, "lambda.target", &TargetInput{ID: testTargetID1, Arn: functionARN, Input: testConstantInput})
	putOrderEvent(t, s, "lambda.target")

	want := deliveredCall{arn: functionARN, payload: testConstantInput}
	if call := receiveDelivery(t, invoker.calls); call != want {
		t.Errorf("call = %+v, want %+v", call, want)
	}
}

// TestPutEvents_UnwiredTargetIsRecorded verifies that a target whose service
// is not wired still shows up in GetDeliveredEvents.
func TestPutEvents_UnwiredTargetIsRecorded(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()

	putRuleWithTarget(t, s, "unwired", &TargetInput{ID: testTargetID1, Arn: testStateMachineARN})
	putOrderEvent(t, s, "unwired")

	if got := s.GetDeliveredEvents(context.Background()); len(got) != 1 || got[0].TargetArn != testStateMachineARN {
		t.Errorf("DeliveredEvents = %+v, want one entry for %s", got, testStateMachineARN)
	}
}
