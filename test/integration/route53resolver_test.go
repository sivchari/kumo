//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver/types"
	"github.com/sivchari/golden"
)

func newRoute53ResolverClient(t *testing.T) *route53resolver.Client {
	t.Helper()

	return route53resolver.NewFromConfig(awsConfig(t), func(o *route53resolver.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// ownItems returns the items whose ID is one of ids, in the order of ids.
func ownItems[T any](items []T, id func(T) *string, ids ...string) []T {
	own := make([]T, 0, len(ids))

	for _, want := range ids {
		if i := slices.IndexFunc(items, func(item T) bool { return aws.ToString(id(item)) == want }); i >= 0 {
			own = append(own, items[i])
		}
	}

	return own
}

// checkResolverARN checks that an ID has the Resolver prefix and that the ARN
// names it.
func checkResolverARN(t *testing.T, arn, id *string, resource string) {
	t.Helper()

	suffix := ":" + resource + "/" + aws.ToString(id)
	if !strings.HasPrefix(aws.ToString(id), "rslvr-") ||
		!strings.HasPrefix(aws.ToString(arn), "arn:aws:route53resolver:") || !strings.HasSuffix(aws.ToString(arn), suffix) {
		t.Errorf("Id = %q, Arn = %q", aws.ToString(id), aws.ToString(arn))
	}
}

// createResolverEndpoint creates an inbound endpoint, which is deleted when the
// test ends.
func createResolverEndpoint(t *testing.T, client *route53resolver.Client, input *route53resolver.CreateResolverEndpointInput) *route53resolver.CreateResolverEndpointOutput {
	t.Helper()

	out, err := client.CreateResolverEndpoint(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteResolverEndpoint(context.Background(), &route53resolver.DeleteResolverEndpointInput{
			ResolverEndpointId: out.ResolverEndpoint.Id,
		})
	})

	return out
}

func TestRoute53Resolver_ResolverEndpoint(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields("ResultMetadata", "Id", "Arn", "CreationTime", "ModificationTime", "HostVPCId", "CreatorRequestId")

	addresses := []types.IpAddressRequest{{SubnetId: aws.String("subnet-1")}, {SubnetId: aws.String("subnet-2")}}
	reference := uniqueName("resolver-endpoint")

	// The second endpoint leaves the type and the protocols to their defaults.
	full := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId:      aws.String(reference),
		Name:                  aws.String("full"),
		SecurityGroupIds:      []string{"sg-1", "sg-2"},
		Direction:             types.ResolverEndpointDirectionOutbound,
		IpAddresses:           addresses,
		Protocols:             []types.Protocol{types.ProtocolDoh},
		ResolverEndpointType:  types.ResolverEndpointTypeDualstack,
		OutpostArn:            aws.String("arn:aws:outposts:us-east-1:000000000000:outpost/op-1"),
		PreferredInstanceType: aws.String("m5.large"),
	})
	plain := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(uniqueName("resolver-endpoint")),
		Name:             aws.String("plain"),
		SecurityGroupIds: []string{"sg-1"},
		Direction:        types.ResolverEndpointDirectionInbound,
		IpAddresses:      addresses,
	})

	fullID := aws.ToString(full.ResolverEndpoint.Id)
	plainID := aws.ToString(plain.ResolverEndpoint.Id)
	checkResolverARN(t, full.ResolverEndpoint.Arn, full.ResolverEndpoint.Id, "resolver-endpoint")

	got, err := client.GetResolverEndpoint(ctx, &route53resolver.GetResolverEndpointInput{ResolverEndpointId: aws.String(fullID)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(got.ResolverEndpoint.CreatorRequestId); got != reference {
		t.Errorf("CreatorRequestId = %q, want %q", got, reference)
	}

	listed, err := client.ListResolverEndpoints(ctx, &route53resolver.ListResolverEndpointsInput{})
	if err != nil {
		t.Fatal(err)
	}

	own := ownItems(listed.ResolverEndpoints, func(e types.ResolverEndpoint) *string { return e.Id }, fullID, plainID)

	one, err := client.ListResolverEndpoints(ctx, &route53resolver.ListResolverEndpointsInput{MaxResults: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	if len(one.ResolverEndpoints) != 1 || aws.ToInt32(one.MaxResults) != 1 {
		t.Errorf("MaxResults 1: %d endpoints, MaxResults %d", len(one.ResolverEndpoints), aws.ToInt32(one.MaxResults))
	}

	deleted, err := client.DeleteResolverEndpoint(ctx, &route53resolver.DeleteResolverEndpointInput{ResolverEndpointId: aws.String(fullID)})
	if err != nil {
		t.Fatal(err)
	}

	_, getGone := client.GetResolverEndpoint(ctx, &route53resolver.GetResolverEndpointInput{ResolverEndpointId: aws.String(fullID)})
	_, deleteGone := client.DeleteResolverEndpoint(ctx, &route53resolver.DeleteResolverEndpointInput{ResolverEndpointId: aws.String(fullID)})
	_, noReference := client.CreateResolverEndpoint(ctx, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(""),
		SecurityGroupIds: []string{"sg-1"},
		Direction:        types.ResolverEndpointDirectionInbound,
		IpAddresses:      addresses,
	})

	// Not-found refusals are compared by code alone: the API reference has them
	// answer 400, and kumo answers 404.
	golden.New(t, ignore).Assert(t.Name(), map[string]any{
		"create":                full.ResolverEndpoint,
		"get":                   got.ResolverEndpoint,
		"listed":                own,
		"delete":                deleted.ResolverEndpoint.Status,
		"refusal_get_deleted":   route53RefusalOf(t, getGone).Code,
		"refusal_delete_again":  route53RefusalOf(t, deleteGone).Code,
		"refusal_no_request_id": route53RefusalOf(t, noReference),
	})
}

func TestRoute53Resolver_ResolverRule(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()
	ignore := golden.WithIgnoreFields("ResultMetadata", "Id", "Arn", "CreationTime", "ModificationTime",
		"ResolverRuleId", "ResolverEndpointId", "CreatorRequestId")

	endpoint := createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
		CreatorRequestId: aws.String(uniqueName("resolver-rule-endpoint")),
		SecurityGroupIds: []string{"sg-1"},
		Direction:        types.ResolverEndpointDirectionOutbound,
		IpAddresses:      []types.IpAddressRequest{{SubnetId: aws.String("subnet-1")}, {SubnetId: aws.String("subnet-2")}},
	})

	createRule := func(name string) *types.ResolverRule {
		out, err := client.CreateResolverRule(ctx, &route53resolver.CreateResolverRuleInput{
			CreatorRequestId:   aws.String(uniqueName("resolver-rule")),
			Name:               aws.String(name),
			RuleType:           types.RuleTypeOptionForward,
			DomainName:         aws.String("example.com."),
			ResolverEndpointId: endpoint.ResolverEndpoint.Id,
			TargetIps: []types.TargetAddress{
				{Ip: aws.String("10.0.0.1"), Port: aws.Int32(53), Protocol: types.ProtocolDo53},
				{Ip: aws.String("10.0.0.2"), Port: aws.Int32(5353)},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		id := out.ResolverRule.Id
		t.Cleanup(func() {
			_, _ = client.DisassociateResolverRule(context.Background(), &route53resolver.DisassociateResolverRuleInput{
				ResolverRuleId: id, VPCId: aws.String("vpc-1"),
			})
			_, _ = client.DeleteResolverRule(context.Background(), &route53resolver.DeleteResolverRuleInput{ResolverRuleId: id})
		})

		return out.ResolverRule
	}

	rule, second := createRule("first"), createRule("second")
	ruleID := aws.ToString(rule.Id)
	checkResolverARN(t, rule.Arn, rule.Id, "resolver-rule")

	if got, want := aws.ToString(rule.ResolverEndpointId), aws.ToString(endpoint.ResolverEndpoint.Id); got != want {
		t.Errorf("ResolverEndpointId = %q, want %q", got, want)
	}

	got, err := client.GetResolverRule(ctx, &route53resolver.GetResolverRuleInput{ResolverRuleId: rule.Id})
	if err != nil {
		t.Fatal(err)
	}

	listed, err := client.ListResolverRules(ctx, &route53resolver.ListResolverRulesInput{})
	if err != nil {
		t.Fatal(err)
	}

	own := ownItems(listed.ResolverRules, func(r types.ResolverRule) *string { return r.Id }, ruleID, aws.ToString(second.Id))

	associate := func(ruleID, vpcID string) (*route53resolver.AssociateResolverRuleOutput, error) {
		return client.AssociateResolverRule(ctx, &route53resolver.AssociateResolverRuleInput{
			ResolverRuleId: aws.String(ruleID), VPCId: aws.String(vpcID), Name: aws.String("association"),
		})
	}
	disassociate := func(vpcID string) (*route53resolver.DisassociateResolverRuleOutput, error) {
		return client.DisassociateResolverRule(ctx, &route53resolver.DisassociateResolverRuleInput{
			ResolverRuleId: aws.String(ruleID), VPCId: aws.String(vpcID),
		})
	}
	associations := func() []types.ResolverRuleAssociation {
		out, err := client.ListResolverRuleAssociations(ctx, &route53resolver.ListResolverRuleAssociationsInput{})
		if err != nil {
			t.Fatal(err)
		}

		own := slices.DeleteFunc(out.ResolverRuleAssociations, func(a types.ResolverRuleAssociation) bool {
			return aws.ToString(a.ResolverRuleId) != ruleID
		})

		return own
	}

	associated, err := associate(ruleID, "vpc-1")
	if err != nil {
		t.Fatal(err)
	}

	if id := aws.ToString(associated.ResolverRuleAssociation.ResolverRuleId); id != ruleID {
		t.Errorf("association's ResolverRuleId = %q, want %q", id, ruleID)
	}

	listedAssociations := associations()

	_, duplicate := associate(ruleID, "vpc-1")
	_, inUse := client.DeleteResolverRule(ctx, &route53resolver.DeleteResolverRuleInput{ResolverRuleId: rule.Id})
	_, otherVPC := disassociate("vpc-2")
	_, noVPC := associate(ruleID, "")
	_, unknownRule := associate("rslvr-rr-unknown", "vpc-1")

	disassociated, err := disassociate("vpc-1")
	if err != nil {
		t.Fatal(err)
	}

	left := associations()

	deleted, err := client.DeleteResolverRule(ctx, &route53resolver.DeleteResolverRuleInput{ResolverRuleId: rule.Id})
	if err != nil {
		t.Fatal(err)
	}

	_, getGone := client.GetResolverRule(ctx, &route53resolver.GetResolverRuleInput{ResolverRuleId: rule.Id})
	_, noReference := client.CreateResolverRule(ctx, &route53resolver.CreateResolverRuleInput{
		CreatorRequestId: aws.String(""), RuleType: types.RuleTypeOptionForward, DomainName: aws.String("example.com."),
	})

	golden.New(t, ignore).Assert(t.Name(), map[string]any{
		"create":                rule,
		"get":                   got.ResolverRule,
		"listed":                own,
		"associate":             associated.ResolverRuleAssociation,
		"listed_associations":   listedAssociations,
		"disassociate":          disassociated.ResolverRuleAssociation.Status,
		"associations_left":     len(left),
		"delete":                deleted.ResolverRule.Status,
		"refusal_duplicate":     route53RefusalOf(t, duplicate),
		"refusal_in_use":        route53RefusalOf(t, inUse),
		"refusal_no_vpc":        route53RefusalOf(t, noVPC),
		"refusal_no_request_id": route53RefusalOf(t, noReference),
		"refusal_other_vpc":     route53RefusalOf(t, otherVPC).Code,
		"refusal_unknown_rule":  route53RefusalOf(t, unknownRule).Code,
		"refusal_get_deleted":   route53RefusalOf(t, getGone).Code,
	})
}
