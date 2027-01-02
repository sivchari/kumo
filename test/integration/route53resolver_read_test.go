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

// resolverTags returns the tags the read tests create resources with.
func resolverTags() []types.Tag {
	return []types.Tag{{Key: aws.String("team"), Value: aws.String("dns")}, {Key: aws.String("env"), Value: aws.String("test")}}
}

func TestRoute53Resolver_ListResolverEndpointIpAddresses(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	id := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(uniqueName("resolver-addresses")),
		Direction:        types.ResolverEndpointDirectionInbound,
		SecurityGroupIds: []string{"sg-1"},
		IpAddresses: []types.IpAddressRequest{
			{SubnetId: aws.String("subnet-1"), Ip: aws.String("10.1.0.10")},
			{SubnetId: aws.String("subnet-2"), Ip: aws.String("10.1.1.10")},
		},
	}).ResolverEndpoint.Id

	all, err := client.ListResolverEndpointIpAddresses(ctx, &route53resolver.ListResolverEndpointIpAddressesInput{ResolverEndpointId: id})
	if err != nil {
		t.Fatal(err)
	}

	// The paginator is how the Terraform provider reads the addresses.
	pages := route53resolver.NewListResolverEndpointIpAddressesPaginator(client,
		&route53resolver.ListResolverEndpointIpAddressesInput{ResolverEndpointId: id, MaxResults: aws.Int32(1)})

	var paged []types.IpAddressResponse

	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if len(page.IpAddresses) != 1 {
			t.Fatalf("page of %d addresses", len(page.IpAddresses))
		}

		paged = append(paged, page.IpAddresses...)
	}

	_, unknown := client.ListResolverEndpointIpAddresses(ctx, &route53resolver.ListResolverEndpointIpAddressesInput{
		ResolverEndpointId: aws.String("rslvr-in-unknown"),
	})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "IpId", "CreationTime", "ModificationTime")).Assert(t.Name(), map[string]any{
		"addresses":       all.IpAddresses,
		"paged":           paged,
		"refusal_unknown": route53RefusalOf(t, unknown),
	})
}

func TestRoute53Resolver_ListTagsForResource(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	endpoint := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(uniqueName("resolver-tags")),
		Direction:        types.ResolverEndpointDirectionOutbound,
		SecurityGroupIds: []string{"sg-1"},
		IpAddresses:      resolverSubnets(2),
		Tags:             resolverTags(),
	}).ResolverEndpoint

	rule := func(tags []types.Tag) *types.ResolverRule {
		out, err := client.CreateResolverRule(ctx, &route53resolver.CreateResolverRuleInput{
			CreatorRequestId: aws.String(uniqueName("resolver-tags")),
			RuleType:         types.RuleTypeOptionSystem,
			DomainName:       aws.String("tags.example.com."),
			Tags:             tags,
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{ResolverRuleId: out.ResolverRule.Id})
		})

		return out.ResolverRule
	}
	tagged, untagged := rule(resolverTags()), rule(nil)

	list := func(arn *string) []types.Tag {
		out, err := client.ListTagsForResource(ctx, &route53resolver.ListTagsForResourceInput{ResourceArn: arn})
		if err != nil {
			t.Fatal(err)
		}

		return out.Tags
	}

	first, err := client.ListTagsForResource(ctx, &route53resolver.ListTagsForResourceInput{
		ResourceArn: endpoint.Arn, MaxResults: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	rest, err := client.ListTagsForResource(ctx, &route53resolver.ListTagsForResourceInput{
		ResourceArn: endpoint.Arn, MaxResults: aws.Int32(1), NextToken: first.NextToken,
	})
	if err != nil {
		t.Fatal(err)
	}

	if first.NextToken == nil || rest.NextToken != nil {
		t.Errorf("NextToken %q then %q", aws.ToString(first.NextToken), aws.ToString(rest.NextToken))
	}

	_, unknown := client.ListTagsForResource(ctx, &route53resolver.ListTagsForResourceInput{
		ResourceArn: aws.String(aws.ToString(tagged.Arn) + "x"),
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"endpoint":        list(endpoint.Arn),
		"pages":           append(first.Tags, rest.Tags...),
		"rule":            list(tagged.Arn),
		"untagged":        list(untagged.Arn),
		"refusal_unknown": route53RefusalOf(t, unknown),
	})
}

func TestRoute53Resolver_GetResolverRuleAssociation(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	rule := createListedRule(t, client, "association", &route53resolver.CreateResolverRuleInput{
		RuleType: types.RuleTypeOptionSystem, DomainName: aws.String("association.example.com."),
	})

	associated, err := client.AssociateResolverRule(ctx, &route53resolver.AssociateResolverRuleInput{
		ResolverRuleId: aws.String(rule), VPCId: aws.String("vpc-association"),
	})
	if err != nil {
		t.Fatal(err)
	}

	disassociate := func() error {
		_, err := client.DisassociateResolverRule(context.Background(), &route53resolver.DisassociateResolverRuleInput{
			ResolverRuleId: aws.String(rule), VPCId: aws.String("vpc-association"),
		})

		return err
	}
	// The rule cannot be deleted while it is associated.
	t.Cleanup(func() { _ = disassociate() })

	get := &route53resolver.GetResolverRuleAssociationInput{ResolverRuleAssociationId: associated.ResolverRuleAssociation.Id}

	got, err := client.GetResolverRuleAssociation(ctx, get)
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(got.ResolverRuleAssociation.Id) != aws.ToString(associated.ResolverRuleAssociation.Id) ||
		aws.ToString(got.ResolverRuleAssociation.ResolverRuleId) != rule {
		t.Errorf("association = %+v", got.ResolverRuleAssociation)
	}

	if err := disassociate(); err != nil {
		t.Fatal(err)
	}

	_, gone := client.GetResolverRuleAssociation(ctx, get)

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Id", "ResolverRuleId")).Assert(t.Name(), map[string]any{
		"get":          got.ResolverRuleAssociation,
		"refusal_gone": route53RefusalOf(t, gone),
	})
}
