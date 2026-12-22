//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/sivchari/golden"
)

// matchedRules returns, for each detail-type delivered on bus, the sorted names
// of the rules that matched.
func matchedRules(t *testing.T, bus string) map[string][]string {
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
		DetailType   string `json:"DetailType"`
		EventBusName string `json:"EventBusName"`
		RuleName     string `json:"RuleName"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&delivered); err != nil {
		t.Fatal(err)
	}

	matched := map[string][]string{}

	for _, event := range delivered {
		if event.EventBusName == bus {
			matched[event.DetailType] = append(matched[event.DetailType], event.RuleName)
		}
	}

	for _, rules := range matched {
		slices.Sort(rules)
	}

	return matched
}

// TestEventBridge_PutEvents_PatternEnvelopeFields verifies that rules match on
// every field of the event envelope.
func TestEventBridge_PutEvents_PatternEnvelopeFields(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()

	const bus = "eb-pattern-fields"

	if _, err := client.CreateEventBus(ctx, &eventbridge.CreateEventBusInput{Name: aws.String(bus)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{Name: aws.String(bus)})
	})

	patterns := map[string]string{
		"resources_one_of":   `{"resources":["arn:aws:s3:::orders"]}`,
		"resources_other":    `{"resources":["arn:aws:s3:::other"]}`,
		"resources_prefix":   `{"resources":[{"prefix":"arn:aws:ec2:"}]}`,
		"resources_absent":   `{"resources":[{"exists":false}]}`,
		"time_prefix":        `{"time":[{"prefix":"2020-01-02"}]}`,
		"account_own":        `{"account":["000000000000"]}`,
		"account_other":      `{"account":["111111111111"]}`,
		"region_own":         `{"region":["us-east-1"]}`,
		"region_other":       `{"region":["eu-west-1"]}`,
		"unknown_field":      `{"nope":["x"]}`,
		"or_fields":          `{"$or":[{"resources":["arn:aws:s3:::orders"]},{"detail-type":["Bare"]}]}`,
		"detail_array_value": `{"detail":{"tags":["b"]}}`,
	}

	for name, pattern := range patterns {
		if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
			Name:         aws.String(name),
			EventBusName: aws.String(bus),
			EventPattern: aws.String(pattern),
		}); err != nil {
			t.Fatal(err)
		}

		// Deliveries to a stream are only recorded.
		if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
			Rule:         aws.String(name),
			EventBusName: aws.String(bus),
			Targets: []ebtypes.Target{{
				Id:  aws.String("target"),
				Arn: aws.String("arn:aws:kinesis:us-east-1:000000000000:stream/eb-pattern-fields"),
			}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.PutEvents(ctx, &eventbridge.PutEventsInput{
		Entries: []ebtypes.PutEventsRequestEntry{
			{
				EventBusName: aws.String(bus),
				Source:       aws.String("test.pattern.fields"),
				DetailType:   aws.String("Full"),
				Detail:       aws.String(`{"tags":["a","b"]}`),
				Time:         aws.Time(time.Date(2020, time.January, 2, 3, 4, 5, 0, time.UTC)),
				Resources:    []string{"arn:aws:s3:::orders", "arn:aws:ec2:us-east-1:000000000000:instance/i-1"},
			},
			{
				EventBusName: aws.String(bus),
				Source:       aws.String("test.pattern.fields"),
				DetailType:   aws.String("Bare"),
				Detail:       aws.String(`{}`),
				Time:         aws.Time(time.Date(2021, time.January, 2, 3, 4, 5, 0, time.UTC)),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if out.FailedEntryCount != 0 {
		t.Fatalf("PutEvents rejected %d entries", out.FailedEntryCount)
	}

	golden.New(t).Assert(t.Name(), matchedRules(t, bus))
}
