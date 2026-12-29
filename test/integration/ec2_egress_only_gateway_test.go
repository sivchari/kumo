//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// createEgressOnlyGateway creates an egress-only internet gateway in the VPC
// and deletes it when the test ends.
func createEgressOnlyGateway(
	t *testing.T, client *ec2.Client, input *ec2.CreateEgressOnlyInternetGatewayInput,
) *ec2.CreateEgressOnlyInternetGatewayOutput {
	t.Helper()

	out, err := client.CreateEgressOnlyInternetGateway(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	id := out.EgressOnlyInternetGateway.EgressOnlyInternetGatewayId

	t.Cleanup(func() {
		_, _ = client.DeleteEgressOnlyInternetGateway(context.Background(),
			&ec2.DeleteEgressOnlyInternetGatewayInput{EgressOnlyInternetGatewayId: id})
	})

	return out
}

// TestEC2_EgressOnlyInternetGateway checks the life of a gateway and of a route
// to it.
func TestEC2_EgressOnlyInternetGateway(t *testing.T) {
	n := newRouteNetwork(t, "10.192.0.0/16", "10.192.1.0/24")
	ctx := t.Context()
	g := golden.New(t, golden.WithIgnoreFields("EgressOnlyInternetGatewayId", "VpcId", "ClientToken", "ResultMetadata"))

	input := &ec2.CreateEgressOnlyInternetGatewayInput{
		VpcId:       aws.String(n.vpcID),
		ClientToken: aws.String("kumo-eigw-" + n.vpcID),
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeEgressOnlyInternetGateway,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("kumo-eigw")}},
		}},
	}
	created := createEgressOnlyGateway(t, n.client, input)
	g.Assert(t.Name()+"_create", created)

	id := created.EgressOnlyInternetGateway.EgressOnlyInternetGatewayId

	again, err := n.client.CreateEgressOnlyInternetGateway(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(again.EgressOnlyInternetGateway.EgressOnlyInternetGatewayId); got != aws.ToString(id) {
		t.Errorf("gateway of a repeated client token = %s, want %s", got, aws.ToString(id))
	}

	byID := &ec2.DescribeEgressOnlyInternetGatewaysInput{EgressOnlyInternetGatewayIds: []string{aws.ToString(id)}}

	described, err := n.client.DescribeEgressOnlyInternetGateways(ctx, byID)
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_describe", described)
	checkEgressOnlyGatewayDependency(t, n)

	table := n.createRouteTable(t, n.vpcID)
	if _, err := n.client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId: aws.String(table), DestinationIpv6CidrBlock: aws.String("::/0"), EgressOnlyInternetGatewayId: id,
	}); err != nil {
		t.Fatal(err)
	}

	routes := golden.New(t, golden.WithIgnoreFields("EgressOnlyInternetGatewayId"), golden.WithIgnoreOrder(false))
	routes.Assert(t.Name()+"_route", n.describeRouteTable(t, table).Routes)

	deleted, err := n.client.DeleteEgressOnlyInternetGateway(ctx,
		&ec2.DeleteEgressOnlyInternetGatewayInput{EgressOnlyInternetGatewayId: id})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_delete", deleted)
	routes.Assert(t.Name()+"_route_blackhole", n.describeRouteTable(t, table).Routes)

	gone, err := n.client.DescribeEgressOnlyInternetGateways(ctx, byID)
	if err != nil {
		t.Fatal(err)
	}

	if len(gone.EgressOnlyInternetGateways) != 0 {
		t.Errorf("gateways after delete = %+v, want none", gone.EgressOnlyInternetGateways)
	}
}

// checkEgressOnlyGatewayDependency checks that the VPC of the network, which
// has a gateway, cannot be deleted.
func checkEgressOnlyGatewayDependency(t *testing.T, n *routeNetwork) {
	t.Helper()

	vpcID := newTestVpc(t, n.client, "10.193.0.0/16")
	createEgressOnlyGateway(t, n.client, &ec2.CreateEgressOnlyInternetGatewayInput{VpcId: aws.String(vpcID)})

	_, err := n.client.DeleteVpc(t.Context(), &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	golden.New(t).Assert(t.Name()+"_delete_vpc", asEC2APIErrorMasked(t, err, vpcID))
}

// TestEC2_EgressOnlyInternetGateway_Pages walks the gateways of a tag a page at
// a time.
func TestEC2_EgressOnlyInternetGateway_Pages(t *testing.T) {
	client := newEC2Client(t)
	run := uniqueSuffix()
	want := map[string]bool{}

	// A VPC has one gateway, so each gets its own.
	for i := range 6 {
		out := createEgressOnlyGateway(t, client, &ec2.CreateEgressOnlyInternetGatewayInput{
			VpcId: aws.String(newTestVpc(t, client, fmt.Sprintf("10.%d.0.0/16", 210+i))),
			TagSpecifications: []types.TagSpecification{{
				ResourceType: types.ResourceTypeEgressOnlyInternetGateway,
				Tags:         []types.Tag{{Key: aws.String("page-of"), Value: aws.String(run)}},
			}},
		})
		want[aws.ToString(out.EgressOnlyInternetGateway.EgressOnlyInternetGatewayId)] = true
	}

	input := &ec2.DescribeEgressOnlyInternetGatewaysInput{
		Filters:    []types.Filter{{Name: aws.String("tag:page-of"), Values: []string{run}}},
		MaxResults: aws.Int32(5),
	}

	var sizes []int

	for {
		page, err := client.DescribeEgressOnlyInternetGateways(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		sizes = append(sizes, len(page.EgressOnlyInternetGateways))

		for _, gateway := range page.EgressOnlyInternetGateways {
			delete(want, aws.ToString(gateway.EgressOnlyInternetGatewayId))
		}

		if page.NextToken == nil {
			break
		}

		input.NextToken = page.NextToken
	}

	golden.New(t).Assert(t.Name(), sizes)

	if len(want) != 0 {
		t.Errorf("gateways on no page: %v", want)
	}
}

func TestEC2_EgressOnlyInternetGateway_Errors(t *testing.T) {
	client := newEC2Client(t)
	first := newTestVpc(t, client, "10.195.0.0/16")
	second := newTestVpc(t, client, "10.196.0.0/16")
	token := aws.String("kumo-eigw-errors-" + first)

	createEgressOnlyGateway(t, client, &ec2.CreateEgressOnlyInternetGatewayInput{
		VpcId: aws.String(first), ClientToken: token,
	})

	create := func(input ec2.CreateEgressOnlyInternetGatewayInput) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := client.CreateEgressOnlyInternetGateway(ctx, &input)

			return err
		}
	}
	describe := func(input ec2.DescribeEgressOnlyInternetGatewaysInput) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := client.DescribeEgressOnlyInternetGateways(ctx, &input)

			return err
		}
	}

	tests := map[string]func(context.Context) error{
		"unknown_vpc": create(ec2.CreateEgressOnlyInternetGatewayInput{VpcId: aws.String("vpc-0123456789abcdef0")}),
		// The VPC has the gateway of the token already.
		"second_in_vpc": create(ec2.CreateEgressOnlyInternetGatewayInput{VpcId: aws.String(first)}),
		"token_of_another_vpc": create(ec2.CreateEgressOnlyInternetGatewayInput{
			VpcId: aws.String(second), ClientToken: token,
		}),
		"delete_unknown": func(ctx context.Context) error {
			_, err := client.DeleteEgressOnlyInternetGateway(ctx, &ec2.DeleteEgressOnlyInternetGatewayInput{
				EgressOnlyInternetGatewayId: aws.String("eigw-0123456789abcdef0"),
			})

			return err
		},
		"unknown_filter": describe(ec2.DescribeEgressOnlyInternetGatewaysInput{
			Filters: []types.Filter{{Name: aws.String("vpc-id"), Values: []string{first}}},
		}),
		"too_few_results": describe(ec2.DescribeEgressOnlyInternetGatewaysInput{MaxResults: aws.Int32(4)}),
	}

	// One golden file for the table: a file per subtest would be named after
	// the closure.
	got := make(map[string]ec2APIError, len(tests))
	for name, call := range tests {
		got[name] = asEC2APIErrorMasked(t, call(t.Context()), first)
	}

	golden.New(t).Assert(t.Name(), got)
}
