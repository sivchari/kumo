//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/sivchari/golden"
)

const egressOnlyGatewayOfRoute = "eigw-0123456789abcdef0"

// TestEC2_Route_IPv6 checks creating, filtering, replacing and deleting the
// routes of IPv6 destinations.
func TestEC2_Route_IPv6(t *testing.T) {
	n := newRouteNetwork(t, "10.190.0.0/16", "10.190.1.0/24")
	ctx := t.Context()
	table := n.createRouteTable(t, n.vpcID)

	for _, input := range []ec2.CreateRouteInput{
		{DestinationIpv6CidrBlock: aws.String("::/0"), GatewayId: aws.String(n.internetGateway(t))},
		// EC2 reports the block in canonical form.
		{
			DestinationIpv6CidrBlock:    aws.String("2001:DB8:0:0:1::/64"),
			EgressOnlyInternetGatewayId: aws.String(egressOnlyGatewayOfRoute),
		},
		{DestinationIpv6CidrBlock: aws.String("64:ff9b::/96"), NatGatewayId: aws.String(n.natGateway(t))},
	} {
		input.RouteTableId = aws.String(table)
		if _, err := n.client.CreateRoute(ctx, &input); err != nil {
			t.Fatal(err)
		}
	}

	ordered := golden.New(t, golden.WithIgnoreFields("GatewayId", "NatGatewayId"), golden.WithIgnoreOrder(false))
	ordered.Assert(t.Name()+"_created", n.describeRouteTable(t, table).Routes)

	cases := map[string]map[string]string{
		"held":     {"vpc-id": n.vpcID, "route.destination-ipv6-cidr-block": "2001:db8::/64"},
		"not held": {"vpc-id": n.vpcID, "route.destination-ipv6-cidr-block": "2001:db8:1::/64"},
	}
	golden.New(t).Assert(t.Name()+"_matches", n.selected(t, map[string]string{table: "table"}, cases))

	if _, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId:                aws.String(table),
		DestinationIpv6CidrBlock:    aws.String("::/0"),
		EgressOnlyInternetGatewayId: aws.String(egressOnlyGatewayOfRoute),
	}); err != nil {
		t.Fatal(err)
	}

	// Another spelling of the block names the same route.
	if _, err := n.client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
		RouteTableId: aws.String(table), DestinationIpv6CidrBlock: aws.String("2001:db8:0::/64"),
	}); err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_replaced_and_deleted", n.describeRouteTable(t, table).Routes)
}

func TestEC2_Route_IPv6Refused(t *testing.T) {
	n := newRouteNetwork(t, "10.191.0.0/16", "10.191.1.0/24")
	table := aws.String(n.createRouteTable(t, n.vpcID))
	gateway := aws.String(n.internetGateway(t))

	create := func(input ec2.CreateRouteInput) func(context.Context) error {
		return func(ctx context.Context) error {
			input.RouteTableId = table
			_, err := n.client.CreateRoute(ctx, &input)

			return err
		}
	}

	everywhere := ec2.CreateRouteInput{DestinationIpv6CidrBlock: aws.String("::/0"), GatewayId: gateway}
	if err := create(everywhere)(t.Context()); err != nil {
		t.Fatal(err)
	}

	tests := map[string]func(context.Context) error{
		"duplicate": create(everywhere),
		"two_destinations": create(ec2.CreateRouteInput{
			DestinationCidrBlock: aws.String("10.1.0.0/24"), DestinationIpv6CidrBlock: aws.String("::/0"), GatewayId: gateway,
		}),
		"ipv4_block_as_ipv6": create(ec2.CreateRouteInput{
			DestinationIpv6CidrBlock: aws.String("10.1.0.0/24"), GatewayId: gateway,
		}),
		"prefix_list_only": create(ec2.CreateRouteInput{
			DestinationPrefixListId: aws.String("pl-0123456789abcdef0"), GatewayId: gateway,
		}),
		"replace_two_destinations": func(ctx context.Context) error {
			_, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
				RouteTableId:             table,
				DestinationCidrBlock:     aws.String("10.1.0.0/24"),
				DestinationIpv6CidrBlock: aws.String("::/0"),
				GatewayId:                gateway,
			})

			return err
		},
		"delete_two_destinations": func(ctx context.Context) error {
			_, err := n.client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
				RouteTableId:             table,
				DestinationIpv6CidrBlock: aws.String("::/0"),
				DestinationPrefixListId:  aws.String("pl-0123456789abcdef0"),
			})

			return err
		},
		"delete_unknown": func(ctx context.Context) error {
			_, err := n.client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
				RouteTableId: table, DestinationIpv6CidrBlock: aws.String("2001:db8::/32"),
			})

			return err
		},
	}

	// One golden file for the table: a file per subtest would be named after
	// the closure.
	got := make(map[string]ec2APIError, len(tests))
	for name, call := range tests {
		got[name] = asEC2APIErrorMasked(t, call(t.Context()), *table)
	}

	golden.New(t).Assert(t.Name(), got)
}
