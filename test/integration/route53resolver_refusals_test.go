//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver/types"
	"github.com/sivchari/golden"
)

// resolverSubnets returns n address requests.
func resolverSubnets(n int) []types.IpAddressRequest {
	addresses := make([]types.IpAddressRequest, n)
	for i := range addresses {
		addresses[i] = types.IpAddressRequest{SubnetId: aws.String("subnet-1")}
	}

	return addresses
}

func TestRoute53Resolver_CreateRefusals(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	// endpointWith returns a request that is accepted as it is, after change.
	endpointWith := func(change func(*route53resolver.CreateResolverEndpointInput)) *route53resolver.CreateResolverEndpointInput {
		input := &route53resolver.CreateResolverEndpointInput{
			CreatorRequestId: aws.String(uniqueName("resolver-refusal")),
			Direction:        types.ResolverEndpointDirectionOutbound,
			IpAddresses:      resolverSubnets(2),
			SecurityGroupIds: []string{"sg-1"},
		}
		change(input)

		return input
	}
	// The largest values are accepted.
	reference := uniqueName("resolver-refusal")
	reference += strings.Repeat("x", 255-len(reference))
	outbound := createResolverEndpoint(t, client, endpointWith(func(in *route53resolver.CreateResolverEndpointInput) {
		in.CreatorRequestId = aws.String(reference)
		in.Name = aws.String(strings.Repeat("n", 64))
		in.IpAddresses = resolverSubnets(20)
	})).ResolverEndpoint.Id
	inbound := createResolverEndpoint(t, client, endpointWith(func(in *route53resolver.CreateResolverEndpointInput) {
		in.Direction = types.ResolverEndpointDirectionInboundDelegation
	})).ResolverEndpoint.Id

	refusals := map[string]any{}
	refuseEndpoint := func(name string, change func(*route53resolver.CreateResolverEndpointInput)) {
		out, err := client.CreateResolverEndpoint(ctx, endpointWith(change))
		if err == nil {
			t.Errorf("%s: created %s", name, aws.ToString(out.ResolverEndpoint.Id))

			return
		}

		refusals[name] = route53RefusalOf(t, err)
	}

	refuseEndpoint("direction", func(in *route53resolver.CreateResolverEndpointInput) { in.Direction = "SIDEWAYS" })
	refuseEndpoint("short_direction", func(in *route53resolver.CreateResolverEndpointInput) { in.Direction = "I" })
	refuseEndpoint("one_address", func(in *route53resolver.CreateResolverEndpointInput) { in.IpAddresses = resolverSubnets(1) })
	refuseEndpoint("too_many_addresses", func(in *route53resolver.CreateResolverEndpointInput) { in.IpAddresses = resolverSubnets(21) })
	refuseEndpoint("no_subnet", func(in *route53resolver.CreateResolverEndpointInput) {
		in.IpAddresses = []types.IpAddressRequest{{SubnetId: aws.String("subnet-1")}, {SubnetId: aws.String("")}}
	})
	refuseEndpoint("no_security_group", func(in *route53resolver.CreateResolverEndpointInput) { in.SecurityGroupIds = []string{} })
	refuseEndpoint("long_reference", func(in *route53resolver.CreateResolverEndpointInput) {
		in.CreatorRequestId = aws.String(strings.Repeat("r", 256))
	})
	refuseEndpoint("reused_reference", func(in *route53resolver.CreateResolverEndpointInput) { in.CreatorRequestId = aws.String(reference) })
	refuseEndpoint("long_name", func(in *route53resolver.CreateResolverEndpointInput) { in.Name = aws.String(strings.Repeat("n", 65)) })
	refuseEndpoint("numeric_name", func(in *route53resolver.CreateResolverEndpointInput) { in.Name = aws.String("123") })
	refuseEndpoint("name_characters", func(in *route53resolver.CreateResolverEndpointInput) { in.Name = aws.String("a/b") })
	refuseEndpoint("endpoint_type", func(in *route53resolver.CreateResolverEndpointInput) { in.ResolverEndpointType = "IPV5" })
	refuseEndpoint("protocol", func(in *route53resolver.CreateResolverEndpointInput) { in.Protocols = []types.Protocol{"Do54"} })
	refuseEndpoint("three_protocols", func(in *route53resolver.CreateResolverEndpointInput) {
		in.Protocols = []types.Protocol{types.ProtocolDo53, types.ProtocolDoh, types.ProtocolDo53}
	})

	ruleWith := func(change func(*route53resolver.CreateResolverRuleInput)) *route53resolver.CreateResolverRuleInput {
		input := &route53resolver.CreateResolverRuleInput{
			CreatorRequestId: aws.String(uniqueName("resolver-refusal")),
			RuleType:         types.RuleTypeOptionForward,
			DomainName:       aws.String("refusals.example.com."),
		}
		change(input)

		return input
	}
	refuseRule := func(name string, change func(*route53resolver.CreateResolverRuleInput)) {
		out, err := client.CreateResolverRule(ctx, ruleWith(change))
		if err == nil {
			t.Errorf("%s: created %s", name, aws.ToString(out.ResolverRule.Id))

			return
		}

		refusals[name] = route53RefusalOf(t, err)
	}

	ruleReference := uniqueName("resolver-refusal")
	createListedRule(t, client, "kept", ruleWith(func(in *route53resolver.CreateResolverRuleInput) {
		in.ResolverEndpointId = outbound
	}))

	accepted, err := client.CreateResolverRule(ctx, ruleWith(func(in *route53resolver.CreateResolverRuleInput) {
		in.CreatorRequestId = aws.String(ruleReference)
		in.DomainName = aws.String(strings.Repeat("d.", 128))
	}))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteResolverRule(t.Context(), &route53resolver.DeleteResolverRuleInput{ResolverRuleId: accepted.ResolverRule.Id})
	})

	refuseRule("rule_type", func(in *route53resolver.CreateResolverRuleInput) { in.RuleType = "BOGUS" })
	refuseRule("recursive_rule", func(in *route53resolver.CreateResolverRuleInput) { in.RuleType = types.RuleTypeOptionRecursive })
	refuseRule("unknown_endpoint", func(in *route53resolver.CreateResolverRuleInput) {
		in.ResolverEndpointId = aws.String("rslvr-out-unknown")
	})
	refuseRule("inbound_endpoint", func(in *route53resolver.CreateResolverRuleInput) { in.ResolverEndpointId = inbound })
	refuseRule("system_rule_targets", func(in *route53resolver.CreateResolverRuleInput) {
		in.RuleType = types.RuleTypeOptionSystem
		in.TargetIps = []types.TargetAddress{{Ip: aws.String("10.0.0.1")}}
	})
	refuseRule("long_domain", func(in *route53resolver.CreateResolverRuleInput) {
		in.DomainName = aws.String(strings.Repeat("d", 257))
	})
	// Only DELEGATE rules take a DelegationRecord, and they can have a
	// DomainName instead of one.
	delegate := func(in *route53resolver.CreateResolverRuleInput) {
		in.RuleType = types.RuleTypeOptionDelegate
		in.DomainName = nil
		in.DelegationRecord = aws.String("refusals.example.com")
	}
	refuseRule("forward_without_domain", func(in *route53resolver.CreateResolverRuleInput) { in.DomainName = nil })
	refuseRule("system_without_domain", func(in *route53resolver.CreateResolverRuleInput) {
		in.RuleType = types.RuleTypeOptionSystem
		in.DomainName = nil
	})
	refuseRule("forward_delegation_record", func(in *route53resolver.CreateResolverRuleInput) {
		in.DelegationRecord = aws.String("refusals.example.com")
	})
	refuseRule("delegate_without_either", func(in *route53resolver.CreateResolverRuleInput) {
		delegate(in)
		in.DelegationRecord = nil
	})
	refuseRule("long_delegate_domain", func(in *route53resolver.CreateResolverRuleInput) {
		delegate(in)
		in.DomainName = aws.String(strings.Repeat("d", 257))
	})
	refuseRule("delegate_targets", func(in *route53resolver.CreateResolverRuleInput) {
		delegate(in)
		in.TargetIps = []types.TargetAddress{{Ip: aws.String("10.0.0.1")}}
	})
	refuseRule("long_delegation_record", func(in *route53resolver.CreateResolverRuleInput) {
		delegate(in)
		in.DelegationRecord = aws.String(strings.Repeat("d", 257))
	})
	refuseRule("rule_name", func(in *route53resolver.CreateResolverRuleInput) { in.Name = aws.String("42") })
	refuseRule("reused_rule_reference", func(in *route53resolver.CreateResolverRuleInput) { in.CreatorRequestId = aws.String(ruleReference) })

	tagged := func(key, value string) []types.Tag {
		return []types.Tag{{Key: aws.String(key), Value: aws.String(value)}}
	}
	refuseEndpoint("long_tag_key", func(in *route53resolver.CreateResolverEndpointInput) {
		in.Tags = tagged(strings.Repeat("k", 129), "v")
	})
	refuseRule("empty_tag_key", func(in *route53resolver.CreateResolverRuleInput) { in.Tags = tagged("", "v") })
	refuseRule("long_tag_value", func(in *route53resolver.CreateResolverRuleInput) {
		in.Tags = tagged("k", strings.Repeat("v", 257))
	})

	golden.New(t).Assert(t.Name(), refusals)
}
