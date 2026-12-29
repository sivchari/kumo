//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver/types"
	"github.com/sivchari/golden"
)

// createListedRule creates a rule named name, which is deleted when the test
// ends.
func createListedRule(t *testing.T, client *route53resolver.Client, name string, input *route53resolver.CreateResolverRuleInput) string {
	t.Helper()

	input.CreatorRequestId = aws.String(uniqueName("resolver-list-rule"))
	input.Name = aws.String(name)

	out, err := client.CreateResolverRule(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{ResolverRuleId: out.ResolverRule.Id})
	})

	return aws.ToString(out.ResolverRule.Id)
}

// resolverFilter returns a filter for one value.
func resolverFilter(name, value string) types.Filter {
	return types.Filter{Name: aws.String(name), Values: []string{value}}
}

// checkListed checks that a list holds the wanted IDs and nothing else.
func checkListed[T any](t *testing.T, listing string, items []T, id func(T) *string, want ...string) {
	t.Helper()

	got := make([]string, 0, len(items))
	for _, item := range items {
		got = append(got, aws.ToString(id(item)))
	}

	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("%s: %v, want %v", listing, got, want)
	}
}

func TestRoute53Resolver_ListPagesAndFilters(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()
	name := uniqueName("resolver-list")

	endpoint := func(direction types.ResolverEndpointDirection, reference string) string {
		out := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
			CreatorRequestId: aws.String(reference),
			Name:             aws.String(name),
			SecurityGroupIds: []string{"sg-" + name},
			Direction:        direction,
			IpAddresses:      []types.IpAddressRequest{{SubnetId: aws.String("subnet-1")}, {SubnetId: aws.String("subnet-2")}},
		})

		return aws.ToString(out.ResolverEndpoint.Id)
	}

	reference := uniqueName("resolver-list-reference")
	outbound := endpoint(types.ResolverEndpointDirectionOutbound, reference)
	inbound := endpoint(types.ResolverEndpointDirectionInbound, uniqueName("resolver-list"))
	third := endpoint(types.ResolverEndpointDirectionInbound, uniqueName("resolver-list"))

	endpoints := func(filters ...types.Filter) []types.ResolverEndpoint {
		out, err := client.ListResolverEndpoints(ctx, &route53resolver.ListResolverEndpointsInput{Filters: filters})
		if err != nil {
			t.Fatal(err)
		}

		return out.ResolverEndpoints
	}
	endpointID := func(e types.ResolverEndpoint) *string { return e.Id }

	// Two pages of two hold the three endpoints of this name, none twice.
	var paged []types.ResolverEndpoint

	input := &route53resolver.ListResolverEndpointsInput{Filters: []types.Filter{resolverFilter("Name", name)}, MaxResults: aws.Int32(2)}

	first, err := client.ListResolverEndpoints(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if len(first.ResolverEndpoints) != 2 || aws.ToString(first.NextToken) == "" {
		t.Fatalf("first page: %d endpoints, NextToken %q", len(first.ResolverEndpoints), aws.ToString(first.NextToken))
	}

	input.NextToken = first.NextToken

	second, err := client.ListResolverEndpoints(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	paged = append(append(paged, first.ResolverEndpoints...), second.ResolverEndpoints...)
	checkListed(t, "pages", paged, endpointID, outbound, inbound, third)

	if second.NextToken != nil {
		t.Errorf("last page: NextToken %q", aws.ToString(second.NextToken))
	}

	checkListed(t, "direction", endpoints(resolverFilter("Name", name), resolverFilter("Direction", "INBOUND")), endpointID, inbound, third)
	checkListed(t, "upper case name", endpoints(resolverFilter("CREATOR_REQUEST_ID", reference)), endpointID, outbound)
	checkListed(t, "security group", endpoints(resolverFilter("SecurityGroupIds", "sg-"+name)), endpointID, outbound, inbound, third)
	checkListed(t, "address count", endpoints(resolverFilter("Name", name), resolverFilter("IpAddressCount", "3")), endpointID)

	domain := name + ".example.com"
	forward := createListedRule(t, client, name, &route53resolver.CreateResolverRuleInput{
		RuleType: types.RuleTypeOptionForward, DomainName: aws.String(domain + "."), ResolverEndpointId: aws.String(outbound),
	})
	system := createListedRule(t, client, name, &route53resolver.CreateResolverRuleInput{
		RuleType: types.RuleTypeOptionSystem, DomainName: aws.String("system." + domain + "."),
	})

	rules := func(filters ...types.Filter) []types.ResolverRule {
		out, err := client.ListResolverRules(ctx, &route53resolver.ListResolverRulesInput{Filters: filters})
		if err != nil {
			t.Fatal(err)
		}

		return out.ResolverRules
	}
	ruleID := func(r types.ResolverRule) *string { return r.Id }

	checkListed(t, "rule name", rules(resolverFilter("Name", name)), ruleID, forward, system)
	checkListed(t, "rule domain", rules(resolverFilter("DomainName", domain+".")), ruleID, forward)
	checkListed(t, "rule type", rules(resolverFilter("Name", name), resolverFilter("TYPE", "SYSTEM")), ruleID, system)
	checkListed(t, "rule endpoint", rules(resolverFilter("ResolverEndpointId", outbound)), ruleID, forward)

	associate := func(rule, vpc string) string {
		out, err := client.AssociateResolverRule(ctx, &route53resolver.AssociateResolverRuleInput{
			ResolverRuleId: aws.String(rule), VPCId: aws.String(vpc), Name: aws.String(name),
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DisassociateResolverRule(context.Background(), &route53resolver.DisassociateResolverRuleInput{
				ResolverRuleId: aws.String(rule), VPCId: aws.String(vpc),
			})
		})

		return aws.ToString(out.ResolverRuleAssociation.Id)
	}
	associations := func(filters ...types.Filter) []types.ResolverRuleAssociation {
		out, err := client.ListResolverRuleAssociations(ctx, &route53resolver.ListResolverRuleAssociationsInput{Filters: filters})
		if err != nil {
			t.Fatal(err)
		}

		return out.ResolverRuleAssociations
	}
	associationID := func(a types.ResolverRuleAssociation) *string { return a.Id }

	one, two := associate(forward, "vpc-"+name), associate(system, "vpc-"+name)

	checkListed(t, "association VPC", associations(resolverFilter("VPCId", "vpc-"+name)), associationID, one, two)
	checkListed(t, "association rule", associations(resolverFilter("ResolverRuleId", system)), associationID, two)

	_, none := client.ListResolverEndpoints(ctx, &route53resolver.ListResolverEndpointsInput{MaxResults: aws.Int32(0)})
	_, tooMany := client.ListResolverRules(ctx, &route53resolver.ListResolverRulesInput{MaxResults: aws.Int32(101)})
	_, badToken := client.ListResolverRuleAssociations(ctx, &route53resolver.ListResolverRuleAssociationsInput{NextToken: aws.String("junk")})
	_, badFilter := client.ListResolverEndpoints(ctx, &route53resolver.ListResolverEndpointsInput{
		Filters: []types.Filter{resolverFilter("Colour", "blue")},
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"refusal_no_results": route53RefusalOf(t, none),
		"refusal_too_many":   route53RefusalOf(t, tooMany),
		"refusal_token":      route53RefusalOf(t, badToken),
		"refusal_filter":     route53RefusalOf(t, badFilter),
	})
}
