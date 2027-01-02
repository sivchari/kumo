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

// A target keeps its ServerNameIndication, and one without a port or a protocol
// answers the defaults.
func TestRoute53Resolver_RuleTargets(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	endpoint := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(uniqueName("resolver-targets")),
		SecurityGroupIds: []string{"sg-1"},
		Direction:        types.ResolverEndpointDirectionOutbound,
		Protocols:        []types.Protocol{types.ProtocolDo53, types.ProtocolDoh},
		IpAddresses:      resolverSubnets(2),
	})

	created, err := client.CreateResolverRule(ctx, &route53resolver.CreateResolverRuleInput{
		CreatorRequestId:   aws.String(uniqueName("resolver-targets")),
		RuleType:           types.RuleTypeOptionForward,
		DomainName:         aws.String("targets.example.com"),
		ResolverEndpointId: endpoint.ResolverEndpoint.Id,
		TargetIps: []types.TargetAddress{
			{Ip: aws.String("10.0.0.8")},
			{
				Ip:                   aws.String("10.0.0.9"),
				Port:                 aws.Int32(443),
				Protocol:             types.ProtocolDoh,
				ServerNameIndication: aws.String("dns.example.com"),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{
			ResolverRuleId: created.ResolverRule.Id,
		})
	})

	got, err := client.GetResolverRule(ctx, &route53resolver.GetResolverRuleInput{ResolverRuleId: created.ResolverRule.Id})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), got.ResolverRule.TargetIps)
}
