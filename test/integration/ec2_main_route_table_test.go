//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// mainRouteTable returns the main route table of the VPC, looked up as
// Terraform does.
func (n *routeNetwork) mainRouteTable(t *testing.T, vpcID string) types.RouteTable {
	t.Helper()

	out, err := n.client.DescribeRouteTables(t.Context(), &ec2.DescribeRouteTablesInput{
		Filters: []types.Filter{filter("vpc-id", vpcID), filter("association.main", "true")},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.RouteTables) != 1 {
		t.Fatalf("main route tables of %s = %d, want 1", vpcID, len(out.RouteTables))
	}

	return out.RouteTables[0]
}

func TestEC2_MainRouteTable(t *testing.T) {
	n := newRouteNetwork(t, "10.72.0.0/16", "10.72.1.0/24")
	main := n.mainRouteTable(t, n.vpcID)

	golden.New(t, golden.WithIgnoreFields("RouteTableId", "RouteTableAssociationId", "VpcId")).
		Assert(t.Name()+"_table", main)

	_, err := n.client.DeleteRouteTable(t.Context(), &ec2.DeleteRouteTableInput{RouteTableId: main.RouteTableId})
	golden.New(t).Assert(t.Name()+"_delete", asEC2APIError(t, err).Code)

	_, err = n.client.DisassociateRouteTable(t.Context(), &ec2.DisassociateRouteTableInput{
		AssociationId: main.Associations[0].RouteTableAssociationId,
	})
	golden.New(t).Assert(t.Name()+"_disassociate", asEC2APIError(t, err).Code)
}

// The main route table is associated with its VPC without a subnet, and holds
// the local route to the VPC's CIDR block.
func TestEC2_DescribeRouteTables_MainRouteTableFilters(t *testing.T) {
	n := newRouteNetwork(t, "10.75.0.0/16", "10.75.1.0/24")
	custom := n.createRouteTable(t, n.vpcID)
	main := n.mainRouteTable(t, n.vpcID)
	mainID := aws.ToString(main.RouteTableId)

	aliases := map[string]string{mainID: "main", custom: "custom"}
	cases := map[string]map[string]string{
		"main":                   {"vpc-id": n.vpcID, "association.main": "true"},
		"association ID":         {"association.route-table-association-id": aws.ToString(main.Associations[0].RouteTableAssociationId)},
		"association table":      {"association.route-table-id": mainID},
		"any subnet":             {"vpc-id": n.vpcID, "association.subnet-id": "*"},
		"VPC CIDR block":         {"vpc-id": n.vpcID, "route.destination-cidr-block": "10.75.0.0/16"},
		"main and VPC CIDR":      {"vpc-id": n.vpcID, "association.main": "true", "route.destination-cidr-block": "10.75.0.0/16"},
		"other CIDR block":       {"vpc-id": n.vpcID, "route.destination-cidr-block": "10.99.0.0/16"},
		"local gateway":          {"vpc-id": n.vpcID, "route.gateway-id": "local"},
		"created with a table":   {"vpc-id": n.vpcID, "route.origin": "CreateRouteTable"},
		"created by CreateRoute": {"vpc-id": n.vpcID, "route.origin": "CreateRoute"},
	}

	golden.New(t).Assert(t.Name()+"_matches", n.selected(t, aliases, cases))
}

func TestEC2_ReplaceMainRouteTable(t *testing.T) {
	n := newRouteNetwork(t, "10.73.0.0/16", "10.73.1.0/24")
	ctx := t.Context()
	original := n.mainRouteTable(t, n.vpcID)
	custom := n.createRouteTable(t, n.vpcID)

	replaced, err := n.client.ReplaceRouteTableAssociation(ctx, &ec2.ReplaceRouteTableAssociationInput{
		AssociationId: original.Associations[0].RouteTableAssociationId,
		RouteTableId:  aws.String(custom),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(n.mainRouteTable(t, n.vpcID).RouteTableId); got != custom {
		t.Errorf("main route table = %s, want %s", got, custom)
	}

	golden.New(t).Assert(t.Name()+"_original_associations",
		len(n.describeRouteTable(t, aws.ToString(original.RouteTableId)).Associations))

	// Restore, as destroying aws_main_route_table_association does.
	if _, err := n.client.ReplaceRouteTableAssociation(ctx, &ec2.ReplaceRouteTableAssociationInput{
		AssociationId: replaced.NewAssociationId, RouteTableId: original.RouteTableId,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEC2_DeleteVpc_DeletesMainRouteTable(t *testing.T) {
	n := &routeNetwork{client: newEC2Client(t)}
	vpcID := n.createVpc(t, "10.74.0.0/16")
	main := n.mainRouteTable(t, vpcID)

	if _, err := n.client.DeleteVpc(t.Context(), &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)}); err != nil {
		t.Fatal(err)
	}

	_, err := n.client.DescribeRouteTables(t.Context(), &ec2.DescribeRouteTablesInput{
		RouteTableIds: []string{aws.ToString(main.RouteTableId)},
	})
	golden.New(t).Assert(t.Name()+"_describe", asEC2APIError(t, err).Code)
}
