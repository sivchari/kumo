//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/sivchari/golden"
)

// deliveredRuleNames returns the sorted names of the rules that delivered the
// event with eventID.
func deliveredRuleNames(t *testing.T, eventID string) []string {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, testEndpoint()+"/kumo/eventbridge/delivered-events", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	var delivered []struct {
		EventID  string `json:"EventId"`
		RuleName string `json:"RuleName"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&delivered); err != nil {
		t.Fatal(err)
	}

	var names []string

	for _, event := range delivered {
		if event.EventID == eventID {
			names = append(names, event.RuleName)
		}
	}

	slices.Sort(names)

	return names
}

// TestEventBridge_PutEvents_ScheduleOnlyRule verifies that events trigger a
// rule with an EventPattern, with or without a schedule, and never a rule that
// only has a schedule.
func TestEventBridge_PutEvents_ScheduleOnlyRule(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()

	const (
		bus    = "eb-schedule-rules"
		source = "test.schedule.rules"
	)

	if _, err := client.CreateEventBus(ctx, &eventbridge.CreateEventBusInput{Name: aws.String(bus)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{Name: aws.String(bus)})
	})

	pattern := aws.String(`{"source":["` + source + `"]}`)
	schedule := aws.String("rate(1 hour)")

	for _, rule := range []eventbridge.PutRuleInput{
		{Name: aws.String("pattern_only"), EventPattern: pattern},
		{Name: aws.String("schedule_and_pattern"), EventPattern: pattern, ScheduleExpression: schedule},
		{Name: aws.String("schedule_only"), ScheduleExpression: schedule},
	} {
		rule.EventBusName = aws.String(bus)

		if _, err := client.PutRule(ctx, &rule); err != nil {
			t.Fatal(err)
		}

		// Deliveries to a stream are only recorded.
		if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
			Rule:         rule.Name,
			EventBusName: aws.String(bus),
			Targets: []ebtypes.Target{{
				Id:  aws.String("target"),
				Arn: aws.String("arn:aws:kinesis:us-east-1:000000000000:stream/" + bus),
			}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.PutEvents(ctx, &eventbridge.PutEventsInput{Entries: []ebtypes.PutEventsRequestEntry{{
		EventBusName: aws.String(bus),
		Source:       aws.String(source),
		DetailType:   aws.String("Tick"),
		Detail:       aws.String(`{}`),
	}}})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), deliveredRuleNames(t, aws.ToString(out.Entries[0].EventId)))
}
