//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// customerPrefixList is the ID of a prefix list that a customer would manage,
// which kumo does not emulate.
const customerPrefixList = "pl-0123456789abcdef0"

// TestEC2_Route_PrefixList checks creating, filtering, replacing and deleting a
// route to a prefix list.
func TestEC2_Route_PrefixList(t *testing.T) {
	n := newRouteNetwork(t, "10.199.0.0/16", "10.199.1.0/24")
	ctx := t.Context()
	table := n.createRouteTable(t, n.vpcID)

	if _, err := n.client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId: aws.String(table), DestinationPrefixListId: aws.String(customerPrefixList),
		GatewayId: aws.String(n.internetGateway(t)),
	}); err != nil {
		t.Fatal(err)
	}

	ordered := golden.New(t, golden.WithIgnoreFields("GatewayId"), golden.WithIgnoreOrder(false))
	ordered.Assert(t.Name()+"_created", n.describeRouteTable(t, table).Routes)

	cases := map[string]map[string]string{
		"held":     {"vpc-id": n.vpcID, "route.destination-prefix-list-id": customerPrefixList},
		"not held": {"vpc-id": n.vpcID, "route.destination-prefix-list-id": "pl-0123456789abcdef1"},
	}
	golden.New(t).Assert(t.Name()+"_matches", n.selected(t, map[string]string{table: "table"}, cases))

	if _, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId: aws.String(table), DestinationPrefixListId: aws.String(customerPrefixList),
		TransitGatewayId: aws.String("tgw-0123456789abcdef0"),
	}); err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_replaced", n.describeRouteTable(t, table).Routes)

	if _, err := n.client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
		RouteTableId: aws.String(table), DestinationPrefixListId: aws.String(customerPrefixList),
	}); err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_deleted", n.describeRouteTable(t, table).Routes)
}

func TestEC2_Route_PrefixListRefused(t *testing.T) {
	n := newRouteNetwork(t, "10.200.0.0/16", "10.200.1.0/24")
	table := n.createRouteTable(t, n.vpcID)
	gateway := aws.String(n.internetGateway(t))

	create := func(input ec2.CreateRouteInput) func(context.Context) error {
		return func(ctx context.Context) error {
			input.RouteTableId = aws.String(table)
			_, err := n.client.CreateRoute(ctx, &input)

			return err
		}
	}

	route := ec2.CreateRouteInput{DestinationPrefixListId: aws.String(customerPrefixList), GatewayId: gateway}
	if err := create(route)(t.Context()); err != nil {
		t.Fatal(err)
	}

	tests := map[string]func(context.Context) error{
		"duplicate": create(route),
		"to_vpc_endpoint": create(ec2.CreateRouteInput{
			DestinationPrefixListId: aws.String("pl-0123456789abcdef1"),
			VpcEndpointId:           aws.String("vpce-0123456789abcdef0"),
		}),
		"replace_to_vpc_endpoint": func(ctx context.Context) error {
			_, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
				RouteTableId: aws.String(table), DestinationPrefixListId: aws.String(customerPrefixList),
				VpcEndpointId: aws.String("vpce-0123456789abcdef0"),
			})

			return err
		},
		"malformed": create(ec2.CreateRouteInput{
			DestinationPrefixListId: aws.String("10.1.0.0/24"), GatewayId: gateway,
		}),
		"delete_malformed": func(ctx context.Context) error {
			_, err := n.client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
				RouteTableId: aws.String(table), DestinationPrefixListId: aws.String("10.200.0.0/16"),
			})

			return err
		},
	}

	// One golden file for the table: a file per subtest would be named after
	// the closure.
	got := make(map[string]ec2APIError, len(tests))
	for name, call := range tests {
		got[name] = asEC2APIError(t, call(t.Context()))
	}

	golden.New(t).Assert(t.Name(), got)
}

// TestEC2_Route_PrefixListOfEndpoint checks that the prefix list of a gateway
// endpoint keeps its one route.
func TestEC2_Route_PrefixListOfEndpoint(t *testing.T) {
	n := newRouteNetwork(t, "10.201.0.0/16", "10.201.1.0/24")
	ctx := t.Context()
	table := n.createRouteTable(t, n.vpcID)

	endpoint, err := n.client.CreateVpcEndpoint(ctx, &ec2.CreateVpcEndpointInput{
		VpcId: aws.String(n.vpcID), ServiceName: aws.String(gatewayEndpointService), RouteTableIds: []string{table},
		VpcEndpointType: types.VpcEndpointTypeGateway,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = n.client.DeleteVpcEndpoints(context.Background(), &ec2.DeleteVpcEndpointsInput{
			VpcEndpointIds: []string{aws.ToString(endpoint.VpcEndpoint.VpcEndpointId)},
		})
	})

	var list *string

	for _, route := range n.describeRouteTable(t, table).Routes {
		if route.DestinationPrefixListId != nil {
			list = route.DestinationPrefixListId
		}
	}

	_, err = n.client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId: aws.String(table), DestinationPrefixListId: list, GatewayId: aws.String(n.internetGateway(t)),
	})
	golden.New(t).Assert(t.Name(), asEC2APIError(t, err))

	// Deleting the endpoint takes its route out of the table.
	if _, err := n.client.DeleteVpcEndpoints(ctx, &ec2.DeleteVpcEndpointsInput{
		VpcEndpointIds: []string{aws.ToString(endpoint.VpcEndpoint.VpcEndpointId)},
	}); err != nil {
		t.Fatal(err)
	}

	for _, route := range n.describeRouteTable(t, table).Routes {
		if route.DestinationPrefixListId != nil {
			t.Errorf("route to %s stays after its endpoint was deleted", aws.ToString(route.DestinationPrefixListId))
		}
	}
}
