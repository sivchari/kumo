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

// A delegation rule is made from a delegation record, a domain name, as the
// Terraform provider sends, or both.
func TestRoute53Resolver_DelegationRule(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	endpoint := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(uniqueName("resolver-delegation-endpoint")),
		SecurityGroupIds: []string{"sg-1"},
		Direction:        types.ResolverEndpointDirectionOutbound,
		IpAddresses:      resolverSubnets(2),
	})

	create := func(domain, record *string) *types.ResolverRule {
		out, err := client.CreateResolverRule(ctx, &route53resolver.CreateResolverRuleInput{
			CreatorRequestId:   aws.String(uniqueName("resolver-delegation")),
			RuleType:           types.RuleTypeOptionDelegate,
			DomainName:         domain,
			DelegationRecord:   record,
			ResolverEndpointId: endpoint.ResolverEndpoint.Id,
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{
				ResolverRuleId: out.ResolverRule.Id,
			})
		})

		return out.ResolverRule
	}

	created := create(nil, aws.String("delegated.example.com"))
	named := create(aws.String("named.example.com"), nil)
	both := create(aws.String("both.example.com"), aws.String("delegated.both.example.com"))

	got, err := client.GetResolverRule(ctx, &route53resolver.GetResolverRuleInput{ResolverRuleId: created.Id})
	if err != nil {
		t.Fatal(err)
	}

	root, err := client.ListResolverRules(ctx, &route53resolver.ListResolverRulesInput{
		Filters: []types.Filter{{Name: aws.String("DomainName"), Values: []string{"."}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Id", "Arn", "CreationTime", "ModificationTime",
		"ResolverEndpointId", "CreatorRequestId")).Assert(t.Name(), map[string]any{
		"create":           created,
		"get":              got.ResolverRule,
		"named":            named,
		"both":             both,
		"root_domain_hits": len(ownItems(root.ResolverRules, func(r types.ResolverRule) *string { return r.Id }, aws.ToString(created.Id))),
	})
}
