package eventbridge

import (
	"reflect"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/storage"
)

// saved is what a restart must keep of the resources createSaved made, without
// their times.
type saved struct {
	bus  EventBus
	rule Rule
	// scheduled is a rule of the default bus, the only one with schedules.
	scheduled   Rule
	targets     []*Target
	connection  Connection
	destination APIDestination
	tags        []Tag
}

// createSaved creates a resource of every kind, named after name, with every
// setting that PutRule, PutTargets and the Create operations take.
func createSaved(t *testing.T, s *MemoryStorage, name string) {
	t.Helper()

	ctx := t.Context()
	attempts := int32(3)

	bus, err := s.CreateEventBus(ctx, &CreateEventBusRequest{Name: name, Description: "d"})
	if err != nil {
		t.Fatalf("CreateEventBus: %v", err)
	}

	if _, err := s.PutRule(ctx, &PutRuleRequest{
		Name: name, EventBusName: name, Description: "d", RoleArn: "role", State: string(RuleStateDisabled),
		EventPattern: `{"source":["a"]}`,
	}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	if _, err := s.PutRule(ctx, &PutRuleRequest{
		Name: name, State: string(RuleStateEnabledWithCloudTrail), ScheduleExpression: "rate(1 hour)",
	}); err != nil {
		t.Fatalf("PutRule with a schedule: %v", err)
	}

	if _, err := s.PutTargets(ctx, name, name, []TargetInput{
		{
			ID: "all", Arn: "arn:aws:sqs:us-east-1:000000000000:q", RoleArn: "role", InputPath: "$.detail",
			HTTPParameters:   &HTTPParameters{HeaderParameters: map[string]string{"h": "v"}},
			SQSParameters:    &SQSParameters{MessageGroupID: "g"},
			DeadLetterConfig: &DeadLetterConfig{Arn: "arn:aws:sqs:us-east-1:000000000000:dlq"},
			RetryPolicy:      &RetryPolicy{MaximumRetryAttempts: &attempts},
		},
		{ID: "input", Arn: testSNSTopicARN, Input: `{}`},
		{ID: "transformer", Arn: testSNSTopicARN, InputTransformer: &InputTransformerInput{InputTemplate: `{}`}},
	}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}

	connection, err := s.CreateConnection(ctx, &CreateConnectionRequest{
		Name: name, AuthorizationType: "API_KEY",
		AuthParameters: AuthParameters{APIKeyAuthParameters: &APIKeyAuthParameters{APIKeyName: "k", APIKeyValue: "v"}},
	})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}

	if _, err := s.CreateAPIDestination(ctx, &CreateAPIDestinationRequest{
		Name: name, ConnectionArn: connection.Arn, InvocationEndpoint: "http://example.com", HTTPMethod: "PUT",
	}); err != nil {
		t.Fatalf("CreateAPIDestination: %v", err)
	}

	if err := s.TagResource(ctx, bus.Arn, []Tag{{Key: "k", Value: "v"}}); err != nil {
		t.Fatalf("TagResource: %v", err)
	}
}

func readSaved(t *testing.T, s *MemoryStorage, name string) saved {
	t.Helper()

	ctx := t.Context()

	bus, err := s.DescribeEventBus(ctx, name)
	if err != nil {
		t.Fatalf("DescribeEventBus: %v", err)
	}

	rule, err := s.DescribeRule(ctx, name, name)
	if err != nil {
		t.Fatalf("DescribeRule: %v", err)
	}

	scheduled, err := s.DescribeRule(ctx, "", name)
	if err != nil {
		t.Fatalf("DescribeRule of the default bus: %v", err)
	}

	targets, _, err := s.ListTargetsByRule(ctx, name, name, 0, "")
	if err != nil {
		t.Fatalf("ListTargetsByRule: %v", err)
	}

	connection, err := s.DescribeConnection(ctx, name)
	if err != nil {
		t.Fatalf("DescribeConnection: %v", err)
	}

	destination, err := s.DescribeAPIDestination(ctx, name)
	if err != nil {
		t.Fatalf("DescribeAPIDestination: %v", err)
	}

	tags, err := s.ListTagsForResource(ctx, bus.Arn)
	if err != nil {
		t.Fatalf("ListTagsForResource: %v", err)
	}

	read := saved{
		bus: *bus, rule: *rule, scheduled: *scheduled, targets: targets, connection: *connection,
		destination: *destination, tags: tags,
	}
	read.bus.CreationTime, read.bus.LastModified = time.Time{}, time.Time{}
	read.rule.CreationTime, read.rule.LastModified = time.Time{}, time.Time{}
	read.scheduled.CreationTime, read.scheduled.LastModified = time.Time{}, time.Time{}
	read.connection.CreationTime, read.connection.LastModifiedTime = time.Time{}, time.Time{}
	read.connection.LastAuthorizedTime = time.Time{}
	read.destination.CreationTime, read.destination.LastModifiedTime = time.Time{}, time.Time{}

	return read
}

// A restart keeps everything that was created, and not the log of deliveries.
func TestNewMemoryStorage_RestoresState(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))
	restarted := func(name string) {
		t.Helper()

		want := readSaved(t, s, name)
		if got := readSaved(t, NewMemoryStorage(WithDataDir(dir)), name); !reflect.DeepEqual(got, want) {
			t.Errorf("after a restart = %+v, want %+v", got, want)
		}
	}

	createSaved(t, s, "first")

	if _, err := s.PutRule(t.Context(), &PutRuleRequest{Name: "log", EventPattern: `{"source":["a"]}`}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	if _, err := s.PutTargets(t.Context(), "", "log", []TargetInput{{ID: "t", Arn: "arn:aws:logs:::log-group:g"}}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}

	if _, err := s.PutEvents(t.Context(), []PutEventsRequestEntry{{Source: "a", DetailType: "b", Detail: `{}`}}); err != nil {
		t.Fatalf("PutEvents: %v", err)
	}

	// Changes are written in the background, without waiting for Close.
	storage.FlushSnapshots()
	restarted("first")

	createSaved(t, s, "second")

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restarted("second")

	if got := NewMemoryStorage(WithDataDir(dir)).GetDeliveredEvents(t.Context()); len(got) != 0 {
		t.Errorf("delivered events after a restart = %d, want none", len(got))
	}
}
