package eventbridge

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

// Literals shared across the tests of the package.
const (
	testEventSourceMyApp = "my.app"
	testDetailTypeOrder  = "OrderCreated"
	testTargetID1        = "target-1"
	testSNSTopicARN      = "arn:aws:sns:us-east-1:000000000000:orders"
)

// TestValidateBusName verifies which names CreateEventBus takes, with and
// without a partner event source.
func TestValidateBusName(t *testing.T) {
	t.Parallel()

	const (
		partner = "aws.partner/example.com/orders"
		slashed = "a/b"
	)

	tests := []struct {
		name, eventSource string
		valid             bool
	}{
		{name: "orders.v2_eu-1", valid: true},
		{name: strings.Repeat("a", 256), valid: true},
		{name: strings.Repeat("a", 257)},
		{name: ""},
		{name: "a b"},
		{name: "a:b"},
		{name: slashed},
		{name: partner},
		{name: partner, eventSource: partner, valid: true},
		{name: partner, eventSource: "aws.partner/example.com/other"},
		{name: slashed, eventSource: slashed},
	}

	for _, tt := range tests {
		if err := validateBusName(tt.name, tt.eventSource); (err == nil) != tt.valid {
			t.Errorf("validateBusName(%q, %q) = %v, want valid %v", tt.name, tt.eventSource, err, tt.valid)
		}
	}
}

// TestNewMemoryStorage_RegionFromEnv verifies that ARNs carry
// AWS_DEFAULT_REGION, and us-east-1 when it is empty.
func TestNewMemoryStorage_RegionFromEnv(t *testing.T) {
	for env, want := range map[string]string{"eu-west-1": "eu-west-1", "": "us-east-1"} {
		t.Setenv("AWS_DEFAULT_REGION", env)

		wantARN := "arn:aws:events:" + want + ":000000000000:event-bus/default"
		if got := NewMemoryStorage().EventBuses[defaultEventBusName].Arn; got != wantARN {
			t.Errorf("default event bus ARN with AWS_DEFAULT_REGION %q = %q, want %q", env, got, wantARN)
		}
	}
}

// TestDeliveredEventsCapped verifies that DeliveredEvents never grows past
// maxDeliveredEvents and that the oldest entries are the ones dropped.
func TestDeliveredEventsCapped(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	ctx := context.Background()

	if _, err := s.PutRule(ctx, &PutRuleRequest{
		Name:         "cap-test-rule",
		EventPattern: `{"source":["cap.test"]}`,
		State:        string(RuleStateEnabled),
	}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	// A target ARN that matches none of the SQS/Lambda/API-destination
	// dispatch paths, so PutEvents only records the delivery without
	// spawning any goroutine delivery.
	if _, err := s.PutTargets(ctx, "", "cap-test-rule", []TargetInput{
		{ID: testTargetID1, Arn: "arn:aws:events:us-east-1:000000000000:target/cap-test"},
	}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}

	const totalEvents = maxDeliveredEvents + 50

	var firstEventID, lastEventID string

	for i := range totalEvents {
		result, err := s.PutEvents(ctx, []PutEventsRequestEntry{
			{Source: "cap.test", DetailType: "CapEvent", Detail: `{"i":` + strconv.Itoa(i) + `}`},
		})
		if err != nil {
			t.Fatalf("PutEvents[%d]: %v", i, err)
		}

		if i == 0 {
			firstEventID = result[0].EventID
		}

		lastEventID = result[0].EventID
	}

	got := s.GetDeliveredEvents(ctx)
	if len(got) != maxDeliveredEvents {
		t.Fatalf("len(DeliveredEvents) = %d, want %d", len(got), maxDeliveredEvents)
	}

	if got[0].EventID == firstEventID || got[len(got)-1].EventID != lastEventID {
		t.Error("the entries kept are not the newest")
	}
}
