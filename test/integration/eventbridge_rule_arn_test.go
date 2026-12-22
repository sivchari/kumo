//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/sivchari/golden"
)

func TestEventBridge_RuleARN(t *testing.T) {
	client := newEventBridgeClient(t)

	const (
		customBus = "eb-rule-arn-bus"
		rule      = "eb-rule-arn-rule"
	)

	if _, err := client.CreateEventBus(t.Context(), &eventbridge.CreateEventBusInput{Name: aws.String(customBus)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{Name: aws.String(customBus)})
	})

	for name, bus := range map[string]string{"default_bus": "default", "custom_bus": customBus} {
		t.Run(name, func(t *testing.T) {
			put, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
				Name:         aws.String(rule),
				EventBusName: aws.String(bus),
				EventPattern: aws.String(`{"source": ["test.rule-arn"]}`),
				Tags:         []ebtypes.Tag{{Key: aws.String("bus"), Value: aws.String(bus)}},
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = client.UntagResource(context.Background(), &eventbridge.UntagResourceInput{
					ResourceARN: put.RuleArn,
					TagKeys:     []string{"bus"},
				})
				_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{
					Name:         aws.String(rule),
					EventBusName: aws.String(bus),
				})
			})

			described, err := client.DescribeRule(t.Context(), &eventbridge.DescribeRuleInput{
				Name:         aws.String(rule),
				EventBusName: aws.String(bus),
			})
			if err != nil {
				t.Fatal(err)
			}

			listed, err := client.ListRules(t.Context(), &eventbridge.ListRulesInput{
				EventBusName: aws.String(bus),
				NamePrefix:   aws.String(rule),
			})
			if err != nil {
				t.Fatal(err)
			}

			if len(listed.Rules) != 1 {
				t.Fatalf("ListRules returned %d rules, want 1", len(listed.Rules))
			}

			tags, err := client.ListTagsForResource(t.Context(), &eventbridge.ListTagsForResourceInput{ResourceARN: put.RuleArn})
			if err != nil {
				t.Fatal(err)
			}

			golden.New(t).Assert(t.Name(), map[string]any{
				"put":      aws.ToString(put.RuleArn),
				"describe": aws.ToString(described.Arn),
				"list":     aws.ToString(listed.Rules[0].Arn),
				"tags":     tags.Tags,
			})
		})
	}
}
