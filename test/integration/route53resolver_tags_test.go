//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver/types"
	"github.com/sivchari/golden"
)

func resolverTag(key, value string) types.Tag {
	return types.Tag{Key: aws.String(key), Value: aws.String(value)}
}

// Tags are added to and removed from endpoints and rules after their creation,
// as Terraform does when the tags of a resource change.
func TestRoute53Resolver_TagResource(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	endpoint := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(uniqueName("resolver-tags")),
		SecurityGroupIds: []string{"sg-1"},
		Direction:        types.ResolverEndpointDirectionInbound,
		IpAddresses:      resolverSubnets(2),
		Tags:             []types.Tag{resolverTag("kept", "1"), resolverTag("changed", "1")},
	}).ResolverEndpoint

	rule, err := client.CreateResolverRule(ctx, &route53resolver.CreateResolverRuleInput{
		CreatorRequestId: aws.String(uniqueName("resolver-tags")),
		RuleType:         types.RuleTypeOptionSystem,
		DomainName:       aws.String("tags.example.com"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{
			ResolverRuleId: rule.ResolverRule.Id,
		})
	})

	tag := func(arn *string, tags ...types.Tag) error {
		_, err := client.TagResource(ctx, &route53resolver.TagResourceInput{ResourceArn: arn, Tags: tags})

		return err
	}
	untag := func(arn *string, keys ...string) error {
		_, err := client.UntagResource(ctx, &route53resolver.UntagResourceInput{ResourceArn: arn, TagKeys: keys})

		return err
	}
	tagsOf := func(arn *string) []types.Tag {
		out, err := client.ListTagsForResource(ctx, &route53resolver.ListTagsForResourceInput{ResourceArn: arn})
		if err != nil {
			t.Fatal(err)
		}

		return out.Tags
	}

	// The limits count characters: 256 of them take more than 256 bytes here.
	if err := tag(endpoint.Arn, resolverTag("changed", "2"), resolverTag("long", strings.Repeat("é", 256))); err != nil {
		t.Fatal(err)
	}

	tagged := tagsOf(endpoint.Arn)

	if err := untag(endpoint.Arn, "long", "never-there"); err != nil {
		t.Fatal(err)
	}

	if err := tag(rule.ResolverRule.Arn, resolverTag("rule", "1"), resolverTag("removed", "1")); err != nil {
		t.Fatal(err)
	}

	if err := untag(rule.ResolverRule.Arn, "removed"); err != nil {
		t.Fatal(err)
	}

	unknown := aws.String(aws.ToString(rule.ResolverRule.Arn) + "-unknown")

	golden.New(t).Assert(t.Name(), map[string]any{
		"tagged":                tagged,
		"untagged":              tagsOf(endpoint.Arn),
		"rule":                  tagsOf(rule.ResolverRule.Arn),
		"refusal_unknown":       route53RefusalOf(t, tag(unknown, resolverTag("a", "1"))),
		"refusal_untag_unknown": route53RefusalOf(t, untag(unknown, "a")),
		"refusal_empty_key":     route53RefusalOf(t, tag(endpoint.Arn, resolverTag("", "1"))),
		"refusal_long_key":      route53RefusalOf(t, tag(endpoint.Arn, resolverTag(strings.Repeat("k", 129), "1"))),
		"refusal_long_value":    route53RefusalOf(t, tag(endpoint.Arn, resolverTag("a", strings.Repeat("v", 257)))),
		"refusal_long_untag":    route53RefusalOf(t, untag(endpoint.Arn, strings.Repeat("k", 129))),
	})
}
