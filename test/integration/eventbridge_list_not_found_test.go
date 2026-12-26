//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/sivchari/golden"
)

func TestEventBridge_ListsOfMissingResource(t *testing.T) {
	client := newEventBridgeClient(t)
	bus, rule := uniqueName("test-list-missing-bus"), uniqueName("test-list-missing-rule")

	_, err := client.CreateEventBus(t.Context(), &eventbridge.CreateEventBusInput{Name: aws.String(bus)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{Name: aws.String(bus)})
	})

	// A bus without rules is listed, not reported as missing.
	rules, err := client.ListRules(t.Context(), &eventbridge.ListRulesInput{EventBusName: aws.String(bus)})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.PutRule(t.Context(), &eventbridge.PutRuleInput{
		Name: aws.String(rule), EventBusName: aws.String(bus), EventPattern: aws.String(`{"source":["test"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Nor is a rule without targets.
	targets, err := client.ListTargetsByRule(t.Context(), &eventbridge.ListTargetsByRuleInput{
		Rule: aws.String(rule), EventBusName: aws.String(bus),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"rulesOfEmptyBus":    len(rules.Rules),
		"targetsOfEmptyRule": len(targets.Targets),
		"rulesNextToken":     rules.NextToken,
		"targetsNextToken":   targets.NextToken,
	})

	t.Run("rules of a missing bus", func(t *testing.T) {
		_, err := client.ListRules(t.Context(), &eventbridge.ListRulesInput{
			EventBusName: aws.String(uniqueName("test-no-bus")),
		})
		assertAPIErrorCode(t, err, "ResourceNotFoundException")
	})

	for name, input := range map[string]*eventbridge.ListTargetsByRuleInput{
		"targets on a missing bus":    {Rule: aws.String(rule), EventBusName: aws.String(uniqueName("test-no-bus"))},
		"targets of a missing rule":   {Rule: aws.String(uniqueName("test-no-rule")), EventBusName: aws.String(bus)},
		"targets of another bus rule": {Rule: aws.String(rule)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.ListTargetsByRule(t.Context(), input)
			assertAPIErrorCode(t, err, "ResourceNotFoundException")
		})
	}

	// The SDK only refuses a nil Rule, so an empty one reaches the server.
	t.Run("targets without a rule name", func(t *testing.T) {
		_, err := client.ListTargetsByRule(t.Context(), &eventbridge.ListTargetsByRuleInput{
			Rule: aws.String(""), EventBusName: aws.String(bus),
		})
		assertAPIErrorCode(t, err, "ValidationException")
	})

	_, err = client.DeleteRule(t.Context(), &eventbridge.DeleteRuleInput{
		Name: aws.String(rule), EventBusName: aws.String(bus),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("targets of a deleted rule", func(t *testing.T) {
		_, err := client.ListTargetsByRule(t.Context(), &eventbridge.ListTargetsByRuleInput{
			Rule: aws.String(rule), EventBusName: aws.String(bus),
		})
		assertAPIErrorCode(t, err, "ResourceNotFoundException")
	})
}
