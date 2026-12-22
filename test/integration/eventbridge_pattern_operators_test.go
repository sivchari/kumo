//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// TestEventBridge_PutEvents_PatternOperators verifies which rules the
// comparison operators select.
func TestEventBridge_PutEvents_PatternOperators(t *testing.T) {
	client := newEventBridgeClient(t)

	const bus = "eb-pattern-operators"

	putRecordedRules(t, client, bus, map[string]string{
		"wildcard":                 `{"detail":{"file":[{"wildcard":"*/lib/*.png"}]}}`,
		"cidr":                     `{"detail":{"ip":[{"cidr":"10.0.0.0/24"}]}}`,
		"cidr_outside":             `{"detail":{"ip":[{"cidr":"10.0.1.0/24"}]}}`,
		"prefix_ignore_case":       `{"detail":{"service":[{"prefix":{"equals-ignore-case":"eventb"}}]}}`,
		"suffix_ignore_case":       `{"detail":{"service":[{"suffix":{"equals-ignore-case":"BRIDGE"}}]}}`,
		"anything_but_prefix":      `{"detail":{"service":[{"anything-but":{"prefix":"Event"}}]}}`,
		"anything_but_suffix":      `{"detail":{"file":[{"anything-but":{"suffix":[".txt",".rtf"]}}]}}`,
		"anything_but_wildcard":    `{"detail":{"file":[{"anything-but":{"wildcard":"*/bin/*"}}]}}`,
		"anything_but_ignore_case": `{"detail":{"service":[{"anything-but":{"equals-ignore-case":"eventbridge"}}]}}`,
		"anything_but_other_type":  `{"detail":{"count":[{"anything-but":"7"}]}}`,
		"numeric_on_null":          `{"detail":{"none":[{"numeric":["<",5]}]}}`,
		"absent_under_no_parent":   `{"detail":{"missing":{"child":[{"exists":false}]}}}`,
		"object_is_not_a_leaf":     `{"detail":{"node":[{"exists":false}]}}`,
		"resources_wildcard":       `{"resources":[{"wildcard":"arn:aws:s3:::*"}]}`,
		"event_bus_name":           `{"event-bus-name":[{"exists":true}]}`,
	})

	matched := matchedRules(t, client, []ebtypes.PutEventsRequestEntry{{
		EventBusName: aws.String(bus),
		Source:       aws.String("test.pattern.operators"),
		DetailType:   aws.String("Operators"),
		Detail:       aws.String(`{"file":"dir/lib/a.png","ip":"10.0.0.17","service":"EventBridge","count":7,"none":null,"node":{"child":1}}`),
		Resources:    []string{"arn:aws:s3:::orders"},
	}})

	golden.New(t).Assert(t.Name(), matched)
}

// TestEventBridge_PutRule_InvalidEventPattern verifies the error of a pattern
// PutRule refuses.
func TestEventBridge_PutRule_InvalidEventPattern(t *testing.T) {
	client := newEventBridgeClient(t)

	codes := map[string]string{}

	for name, pattern := range map[string]string{
		"not_json":              `{`,
		"scalar_value":          `{"source":"a"}`,
		"empty_array":           `{"source":[]}`,
		"unknown_operator":      `{"source":[{"regex":"a"}]}`,
		"consecutive_wildcards": `{"source":[{"wildcard":"a**"}]}`,
		"cidr_without_mask":     `{"source":[{"cidr":"10.0.0.1"}]}`,
		"numeric_bounds":        `{"source":[{"numeric":["<",1,">",0]}]}`,
		"null_in_or":            `{"$or":[null,{"source":["a"]}]}`,
	} {
		_, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
			Name:         aws.String("eb-invalid-pattern"),
			EventPattern: aws.String(pattern),
		})

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("%s: PutRule() error = %v, want an API error", name, err)
		}

		codes[name] = apiErr.ErrorCode()
	}

	golden.New(t).Assert(t.Name(), codes)
}

// TestEventBridge_PutRule_NoPatternOrSchedule verifies that a rule needs an
// EventPattern or a ScheduleExpression, also when it replaces one.
func TestEventBridge_PutRule_NoPatternOrSchedule(t *testing.T) {
	client := newEventBridgeClient(t)
	name := aws.String("eb-no-pattern-or-schedule")

	if _, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
		Name:         name,
		EventPattern: aws.String(`{"source":["kumo.test"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: name})
	})

	_, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{Name: name, Description: aws.String("replaced")})

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("PutRule() error = %v, want an API error", err)
	}

	rule, err := client.DescribeRule(t.Context(), &eventbridge.DescribeRuleInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]string{
		"error":   apiErr.ErrorCode(),
		"message": apiErr.ErrorMessage(),
		"pattern": aws.ToString(rule.EventPattern),
	})
}

// TestEventBridge_PutEvents_FailedEntries verifies that the entries that cannot
// be sent fail on their own.
func TestEventBridge_PutEvents_FailedEntries(t *testing.T) {
	client := newEventBridgeClient(t)

	entry := func(source, detailType, detail string) ebtypes.PutEventsRequestEntry {
		return ebtypes.PutEventsRequestEntry{
			Source:     aws.String(source),
			DetailType: aws.String(detailType),
			Detail:     aws.String(detail),
		}
	}

	out, err := client.PutEvents(t.Context(), &eventbridge.PutEventsInput{Entries: []ebtypes.PutEventsRequestEntry{
		entry("test.failed.entries", "Sent", `{}`),
		entry("", "NoSource", `{}`),
		entry("test.failed.entries", "", `{}`),
		entry("test.failed.entries", "NoDetail", ""),
		entry("test.failed.entries", "Malformed", `{"a":`),
		entry("test.failed.entries", "NotAnObject", `[1]`),
	}})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("EventId", "ResultMetadata")).Assert(t.Name(), out)

	for i, result := range out.Entries {
		if (result.EventId == nil) == (result.ErrorCode == nil) {
			t.Errorf("entry %d has EventId %q and ErrorCode %q, want one of them", i, aws.ToString(result.EventId), aws.ToString(result.ErrorCode))
		}
	}

	_, err = client.PutEvents(t.Context(), &eventbridge.PutEventsInput{Entries: []ebtypes.PutEventsRequestEntry{
		entry("test.failed.entries", "NoDetail", ""),
	}})
	assertAPIErrorCode(t, err, "ValidationException")
}
