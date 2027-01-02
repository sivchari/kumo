//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver/types"
	"github.com/sivchari/golden"
)

// A rule takes a new name, endpoint and target addresses, and keeps what an
// update leaves out.
func TestRoute53Resolver_UpdateResolverRule(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	endpoint := func(direction types.ResolverEndpointDirection) *string {
		return createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
			CreatorRequestId: aws.String(uniqueName("resolver-update-rule")),
			SecurityGroupIds: []string{"sg-1"},
			Direction:        direction,
			IpAddresses:      resolverSubnets(2),
		}).ResolverEndpoint.Id
	}
	first := endpoint(types.ResolverEndpointDirectionOutbound)
	second := endpoint(types.ResolverEndpointDirectionOutbound)
	inbound := endpoint(types.ResolverEndpointDirectionInbound)

	createRule := func(ruleType types.RuleTypeOption) *string {
		out, err := client.CreateResolverRule(ctx, &route53resolver.CreateResolverRuleInput{
			CreatorRequestId:   aws.String(uniqueName("resolver-update-rule")),
			Name:               aws.String("before"),
			RuleType:           ruleType,
			DomainName:         aws.String("update.example.com"),
			ResolverEndpointId: first,
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{
				ResolverRuleId: out.ResolverRule.Id,
			})
		})

		return out.ResolverRule.Id
	}
	forward, system := createRule(types.RuleTypeOptionForward), createRule(types.RuleTypeOptionSystem)

	update := func(id *string, config types.ResolverRuleConfig) (*types.ResolverRule, error) {
		out, err := client.UpdateResolverRule(ctx, &route53resolver.UpdateResolverRuleInput{
			ResolverRuleId: id, Config: &config,
		})
		if err != nil {
			return nil, err
		}

		return out.ResolverRule, nil
	}
	refusal := func(id *string, config types.ResolverRuleConfig) route53Refusal {
		_, err := update(id, config)

		return route53RefusalOf(t, err)
	}
	get := func(id *string) *types.ResolverRule {
		out, err := client.GetResolverRule(ctx, &route53resolver.GetResolverRuleInput{ResolverRuleId: id})
		if err != nil {
			t.Fatal(err)
		}

		return out.ResolverRule
	}
	targets := []types.TargetAddress{{Ip: aws.String("10.0.0.9"), Port: aws.Int32(5353), Protocol: types.ProtocolDo53}}

	updated, err := update(forward, types.ResolverRuleConfig{
		Name: aws.String("after"), ResolverEndpointId: second, TargetIps: targets,
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := aws.ToString(updated.ResolverEndpointId), aws.ToString(second); got != want {
		t.Errorf("updated ResolverEndpointId = %q, want %q", got, want)
	}

	// A refused update changes nothing, and neither does one that names nothing.
	refusals := map[string]any{
		"inbound_endpoint": refusal(forward, types.ResolverRuleConfig{Name: aws.String("refused"), ResolverEndpointId: inbound}),
		"unknown_endpoint": refusal(forward, types.ResolverRuleConfig{ResolverEndpointId: aws.String("rslvr-out-unknown")}),
		"no_targets":       refusal(forward, types.ResolverRuleConfig{TargetIps: []types.TargetAddress{}}),
		"name":             refusal(forward, types.ResolverRuleConfig{Name: aws.String("42")}),
		"system_targets":   refusal(system, types.ResolverRuleConfig{TargetIps: targets}),
		"unknown_rule":     refusal(aws.String("rslvr-rr-unknown"), types.ResolverRuleConfig{}),
	}

	if _, err := update(forward, types.ResolverRuleConfig{}); err != nil {
		t.Fatal(err)
	}

	kept := get(forward)
	if got, want := aws.ToString(kept.ResolverEndpointId), aws.ToString(second); got != want {
		t.Errorf("kept ResolverEndpointId = %q, want %q", got, want)
	}

	unnamed, err := update(forward, types.ResolverRuleConfig{Name: aws.String("")})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Id", "Arn", "CreationTime", "ModificationTime",
		"ResolverEndpointId", "CreatorRequestId")).Assert(t.Name(), map[string]any{
		"updated":  updated,
		"kept":     kept,
		"unnamed":  unnamed.Name,
		"refusals": refusals,
	})
}
