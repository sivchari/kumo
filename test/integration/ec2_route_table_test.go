//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// routeNetwork is a VPC with one subnet for a route table test.
type routeNetwork struct {
	client   *ec2.Client
	vpcID    string
	subnetID string
}

func newRouteNetwork(t *testing.T, vpcCIDR, subnetCIDR string) *routeNetwork {
	t.Helper()

	n := &routeNetwork{client: newEC2Client(t)}
	n.vpcID = n.createVpc(t, vpcCIDR)

	out, err := n.client.CreateSubnet(t.Context(), &ec2.CreateSubnetInput{
		VpcId:     aws.String(n.vpcID),
		CidrBlock: aws.String(subnetCIDR),
	})
	if err != nil {
		t.Fatal(err)
	}

	n.subnetID = aws.ToString(out.Subnet.SubnetId)

	t.Cleanup(func() {
		_, _ = n.client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(n.subnetID)})
	})

	return n
}

func (n *routeNetwork) createVpc(t *testing.T, cidr string) string {
	t.Helper()

	out, err := n.client.CreateVpc(t.Context(), &ec2.CreateVpcInput{CidrBlock: aws.String(cidr)})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.Vpc.VpcId)

	t.Cleanup(func() {
		_, _ = n.client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: aws.String(id)})
	})

	return id
}

func (n *routeNetwork) createRouteTable(t *testing.T, vpcID string) string {
	t.Helper()

	out, err := n.client.CreateRouteTable(t.Context(), &ec2.CreateRouteTableInput{VpcId: aws.String(vpcID)})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.RouteTable.RouteTableId)

	t.Cleanup(func() { deleteRouteTable(n.client, id) })

	return id
}

// deleteRouteTable removes the associations of a route table and deletes it,
// ignoring what is already gone.
func deleteRouteTable(client *ec2.Client, routeTableID string) {
	ctx := context.Background()

	out, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{RouteTableIds: []string{routeTableID}})
	if err != nil {
		return
	}

	for _, rt := range out.RouteTables {
		for _, a := range rt.Associations {
			_, _ = client.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{AssociationId: a.RouteTableAssociationId})
		}
	}

	_, _ = client.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{RouteTableId: aws.String(routeTableID)})
}

// routes summarizes the routes of the table as "destination target origin
// state", naming targets by kind as their IDs differ on every run.
func (n *routeNetwork) routes(t *testing.T, routeTableID string) []string {
	t.Helper()

	var out []string

	for _, r := range n.describeRouteTable(t, routeTableID).Routes {
		target := aws.ToString(r.GatewayId)
		if strings.HasPrefix(target, "igw-") {
			target = "internet-gateway"
		}

		if r.NatGatewayId != nil {
			target += "nat-gateway"
		}

		out = append(out, strings.Join([]string{
			aws.ToString(r.DestinationCidrBlock), target, string(r.Origin), string(r.State),
		}, " "))
	}

	return out
}

func (n *routeNetwork) describeRouteTable(t *testing.T, routeTableID string) types.RouteTable {
	t.Helper()

	out, err := n.client.DescribeRouteTables(t.Context(), &ec2.DescribeRouteTablesInput{
		RouteTableIds: []string{routeTableID},
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.RouteTables[0]
}

// internetGateway creates an internet gateway attached to the VPC.
func (n *routeNetwork) internetGateway(t *testing.T) string {
	t.Helper()

	out, err := n.client.CreateInternetGateway(t.Context(), &ec2.CreateInternetGatewayInput{})
	if err != nil {
		t.Fatal(err)
	}

	id := out.InternetGateway.InternetGatewayId

	if _, err := n.client.AttachInternetGateway(t.Context(), &ec2.AttachInternetGatewayInput{
		InternetGatewayId: id, VpcId: aws.String(n.vpcID),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = n.client.DetachInternetGateway(context.Background(), &ec2.DetachInternetGatewayInput{
			InternetGatewayId: id, VpcId: aws.String(n.vpcID),
		})
		_, _ = n.client.DeleteInternetGateway(context.Background(), &ec2.DeleteInternetGatewayInput{InternetGatewayId: id})
	})

	return aws.ToString(id)
}

// natGateway creates a private NAT gateway in the subnet.
func (n *routeNetwork) natGateway(t *testing.T) string {
	t.Helper()

	out, err := n.client.CreateNatGateway(t.Context(), &ec2.CreateNatGatewayInput{
		SubnetId: aws.String(n.subnetID), ConnectivityType: types.ConnectivityTypePrivate,
	})
	if err != nil {
		t.Fatal(err)
	}

	id := out.NatGateway.NatGatewayId

	t.Cleanup(func() {
		_, _ = n.client.DeleteNatGateway(context.Background(), &ec2.DeleteNatGatewayInput{NatGatewayId: id})
	})

	return aws.ToString(id)
}

func (n *routeNetwork) associate(t *testing.T, routeTableID, subnetID string) (*ec2.AssociateRouteTableOutput, error) {
	t.Helper()

	return n.client.AssociateRouteTable(t.Context(), &ec2.AssociateRouteTableInput{
		RouteTableId: aws.String(routeTableID),
		SubnetId:     aws.String(subnetID),
	})
}

func TestEC2_AssociateRouteTable_Errors(t *testing.T) {
	n := newRouteNetwork(t, "10.61.0.0/16", "10.61.1.0/24")
	first := n.createRouteTable(t, n.vpcID)
	second := n.createRouteTable(t, n.vpcID)
	foreign := n.createRouteTable(t, n.createVpc(t, "10.62.0.0/16"))

	if _, err := n.associate(t, first, n.subnetID); err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct{ routeTableID, subnetID string }{
		"same table":           {first, n.subnetID},
		"another table":        {second, n.subnetID},
		"table of another VPC": {foreign, n.subnetID},
		"unknown subnet":       {first, "subnet-00000000000000000"},
		"unknown route table":  {"rtb-00000000000000000", n.subnetID},
	}

	got := map[string]string{}

	for name, c := range cases {
		_, err := n.associate(t, c.routeTableID, c.subnetID)
		got[name] = asEC2APIError(t, err).Code
	}

	golden.New(t).Assert(t.Name()+"_codes", got)
}

// selected describes the route tables once for every case and returns the
// aliases each case selects.
func (n *routeNetwork) selected(t *testing.T, aliases map[string]string, cases map[string]map[string]string) map[string][]string {
	t.Helper()

	got := make(map[string][]string, len(cases))

	for name, filters := range cases {
		input := &ec2.DescribeRouteTablesInput{}
		for key, value := range filters {
			input.Filters = append(input.Filters, filter(key, value))
		}

		out, err := n.client.DescribeRouteTables(t.Context(), input)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		got[name] = []string{}
		for _, rt := range out.RouteTables {
			got[name] = append(got[name], aliases[aws.ToString(rt.RouteTableId)])
		}

		slices.Sort(got[name])
	}

	return got
}

func TestEC2_DescribeRouteTables_LookupFilters(t *testing.T) {
	n := newRouteNetwork(t, "10.71.0.0/16", "10.71.1.0/24")
	associated := n.createRouteTable(t, n.vpcID)
	tagged := n.createRouteTable(t, n.vpcID)

	if _, err := n.client.CreateTags(t.Context(), &ec2.CreateTagsInput{
		Resources: []string{tagged},
		Tags:      []types.Tag{{Key: aws.String("Name"), Value: aws.String("kumo-test-lookup-" + tagged)}},
	}); err != nil {
		t.Fatal(err)
	}

	association, err := n.associate(t, associated, n.subnetID)
	if err != nil {
		t.Fatal(err)
	}

	aliases := map[string]string{associated: "associated", tagged: "tagged"}
	cases := map[string]map[string]string{
		"association ID": {"association.route-table-association-id": aws.ToString(association.AssociationId)},
		"subnet":         {"association.subnet-id": n.subnetID},
		"not main":       {"vpc-id": n.vpcID, "association.main": "false"},
		"route table ID": {"vpc-id": n.vpcID, "route-table-id": tagged},
		"tag":            {"tag:Name": "kumo-test-lookup-" + tagged},
		"tag key":        {"vpc-id": n.vpcID, "tag-key": "Name"},
		"no match":       {"vpc-id": n.vpcID, "association.subnet-id": "subnet-00000000000000000"},
	}

	golden.New(t).Assert(t.Name()+"_matches", n.selected(t, aliases, cases))
}

func TestEC2_CreateRoute_Targets(t *testing.T) {
	n := newRouteNetwork(t, "10.76.0.0/16", "10.76.1.0/24")
	ctx := t.Context()
	table := n.createRouteTable(t, n.vpcID)

	inputs := []ec2.CreateRouteInput{
		{InstanceId: aws.String("i-0123456789abcdef0")},
		{NetworkInterfaceId: aws.String("eni-0123456789abcdef0")},
		{TransitGatewayId: aws.String("tgw-0123456789abcdef0")},
		{VpcPeeringConnectionId: aws.String("pcx-0123456789abcdef0")},
		{EgressOnlyInternetGatewayId: aws.String("eigw-0123456789abcdef0")},
		{VpcEndpointId: aws.String("vpce-0123456789abcdef0")},
		{LocalGatewayId: aws.String("lgw-0123456789abcdef0")},
		{CarrierGatewayId: aws.String("cagw-0123456789abcdef0")},
		{CoreNetworkArn: aws.String("arn:aws:networkmanager::000000000000:core-network/core-network-0123456789abcdef0")},
		{OdbNetworkArn: aws.String("arn:aws:odb:us-east-1:000000000000:odb-network/odbnet_0123456789")},
		// An egress-only gateway may be named as the gateway.
		{GatewayId: aws.String("eigw-0fedcba9876543210")},
	}

	for i := range inputs {
		inputs[i].RouteTableId = aws.String(table)
		inputs[i].DestinationCidrBlock = aws.String(fmt.Sprintf("172.16.%d.0/24", i))

		if _, err := n.client.CreateRoute(ctx, &inputs[i]); err != nil {
			t.Fatal(err)
		}
	}

	golden.New(t).Assert(t.Name()+"_routes", n.describeRouteTable(t, table).Routes)

	aliases := map[string]string{table: "table"}
	cases := map[string]map[string]string{}

	for filterName, value := range map[string]string{
		"route.instance-id":                     "i-0123456789abcdef0",
		"route.transit-gateway-id":              "tgw-0123456789abcdef0",
		"route.vpc-peering-connection-id":       "pcx-0123456789abcdef0",
		"route.egress-only-internet-gateway-id": "eigw-0123456789abcdef0",
		"route.gateway-id":                      "vpce-0123456789abcdef0",
	} {
		cases[filterName] = map[string]string{"vpc-id": n.vpcID, filterName: value}
	}

	golden.New(t).Assert(t.Name()+"_matches", n.selected(t, aliases, cases))

	// A replaced route keeps nothing of its old target.
	replace := &ec2.ReplaceRouteInput{
		RouteTableId:         aws.String(table),
		DestinationCidrBlock: aws.String("172.16.0.0/24"),
		NetworkInterfaceId:   aws.String("eni-0fedcba9876543210"),
	}
	if _, err := n.client.ReplaceRoute(ctx, replace); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_replaced", n.describeRouteTable(t, table).Routes[1])

	replace.VpcEndpointId = aws.String("vpce-0fedcba9876543210")
	_, err := n.client.ReplaceRoute(ctx, replace)
	golden.New(t).Assert(t.Name()+"_two_targets", asEC2APIError(t, err).Code)
}

func TestEC2_CreateRoute_Refused(t *testing.T) {
	n := newRouteNetwork(t, "10.77.0.0/16", "10.77.1.0/24")
	table := n.createRouteTable(t, n.vpcID)
	gateway := aws.String(n.internetGateway(t))
	everywhere, vpcCIDR, other := aws.String("0.0.0.0/0"), aws.String("10.77.0.0/16"), aws.String("192.0.2.0/24")
	local := aws.String("local")

	if _, err := n.client.CreateRoute(t.Context(), &ec2.CreateRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: everywhere, GatewayId: gateway,
	}); err != nil {
		t.Fatal(err)
	}

	cases := map[string]ec2.CreateRouteInput{
		"no target":     {DestinationCidrBlock: other},
		"two targets":   {DestinationCidrBlock: other, GatewayId: gateway, InstanceId: aws.String("i-0123456789abcdef0")},
		"local gateway": {DestinationCidrBlock: other, GatewayId: local},
		// Terraform expects this error, not RouteAlreadyExists, to tell that
		// the local route cannot be created.
		"local gateway to the VPC": {DestinationCidrBlock: vpcCIDR, GatewayId: local},
		"destination taken":        {DestinationCidrBlock: everywhere, GatewayId: gateway},
		"destination is the VPC":   {DestinationCidrBlock: vpcCIDR, GatewayId: gateway},
	}

	got := make(map[string]ec2APIError, len(cases))

	for name, input := range cases {
		input.RouteTableId = aws.String(table)
		_, err := n.client.CreateRoute(t.Context(), &input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

// The local route can be given another target and be restored, while no other
// route can have the local target.
func TestEC2_ReplaceRoute_LocalGateway(t *testing.T) {
	n := newRouteNetwork(t, "10.78.0.0/16", "10.78.1.0/24")
	table := n.createRouteTable(t, n.vpcID)
	ctx := t.Context()

	if _, err := n.client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("0.0.0.0/0"),
		GatewayId: aws.String(n.internetGateway(t)),
	}); err != nil {
		t.Fatal(err)
	}

	_, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("0.0.0.0/0"), GatewayId: aws.String("local"),
	})
	golden.New(t).Assert(t.Name()+"_error", asEC2APIError(t, err))

	local := &ec2.ReplaceRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("10.78.0.0/16"),
		NetworkInterfaceId: aws.String("eni-0123456789abcdef0"),
	}
	if _, err := n.client.ReplaceRoute(ctx, local); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_replaced", n.describeRouteTable(t, table).Routes[0])

	local.NetworkInterfaceId, local.GatewayId = nil, aws.String("local")
	if _, err := n.client.ReplaceRoute(ctx, local); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_restored", n.describeRouteTable(t, table).Routes[0])
}

func TestEC2_DeleteRouteTable(t *testing.T) {
	n := newRouteNetwork(t, "10.63.0.0/16", "10.63.1.0/24")
	ctx := t.Context()
	vpcID := n.createVpc(t, "10.64.0.0/16")
	lone := n.createRouteTable(t, vpcID)
	table := n.createRouteTable(t, n.vpcID)

	association, err := n.associate(t, table, n.subnetID)
	if err != nil {
		t.Fatal(err)
	}

	input := &ec2.DeleteRouteTableInput{RouteTableId: aws.String(table)}

	_, err = n.client.DeleteRouteTable(ctx, input)
	golden.New(t).Assert(t.Name()+"_associated", asEC2APIError(t, err).Code)

	_, err = n.client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	golden.New(t).Assert(t.Name()+"_delete_vpc", asEC2APIError(t, err))

	disassociated, err := n.client.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{
		AssociationId: association.AssociationId,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_disassociate", disassociated)

	_, err = n.client.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{
		AssociationId: association.AssociationId,
	})
	golden.New(t).Assert(t.Name()+"_disassociate_again", asEC2APIError(t, err).Code)

	deleted, err := n.client.DeleteRouteTable(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_delete", deleted)

	_, err = n.client.DeleteRouteTable(ctx, input)
	golden.New(t).Assert(t.Name()+"_delete_again", asEC2APIError(t, err).Code)

	_, err = n.client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{RouteTableIds: []string{table}})
	golden.New(t).Assert(t.Name()+"_describe_deleted", asEC2APIError(t, err).Code)

	// The VPC can go once its route table is gone.
	deleteRouteTable(n.client, lone)

	if _, err := n.client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)}); err != nil {
		t.Errorf("delete the VPC without route tables: %v", err)
	}
}

func TestEC2_DeleteSubnet_RemovesRouteTableAssociation(t *testing.T) {
	n := newRouteNetwork(t, "10.65.0.0/16", "10.65.1.0/24")
	table := n.createRouteTable(t, n.vpcID)

	if _, err := n.associate(t, table, n.subnetID); err != nil {
		t.Fatal(err)
	}

	if _, err := n.client.DeleteSubnet(t.Context(), &ec2.DeleteSubnetInput{SubnetId: aws.String(n.subnetID)}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_associations", len(n.describeRouteTable(t, table).Associations))
}

func TestEC2_DeleteRoute(t *testing.T) {
	n := newRouteNetwork(t, "10.66.0.0/16", "10.66.1.0/24")
	ctx := t.Context()
	gateway := n.internetGateway(t)
	table := n.createRouteTable(t, n.vpcID)

	if _, err := n.client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("0.0.0.0/0"), GatewayId: aws.String(gateway),
	}); err != nil {
		t.Fatal(err)
	}

	input := &ec2.DeleteRouteInput{RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("0.0.0.0/0")}

	deleted, err := n.client.DeleteRoute(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_delete", deleted)
	golden.New(t).Assert(t.Name()+"_routes", n.routes(t, table))

	cases := map[string]*ec2.DeleteRouteInput{
		"deleted route":  input,
		"local route":    {RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("10.66.0.0/16")},
		"unknown table":  {RouteTableId: aws.String("rtb-00000000000000000"), DestinationCidrBlock: aws.String("0.0.0.0/0")},
		"no destination": {RouteTableId: aws.String(table)},
	}

	got := map[string]string{}

	for name, in := range cases {
		_, err := n.client.DeleteRoute(ctx, in)
		got[name] = asEC2APIError(t, err).Code
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_ReplaceRoute(t *testing.T) {
	n := newRouteNetwork(t, "10.67.0.0/16", "10.67.1.0/24")
	ctx := t.Context()
	gateway := n.internetGateway(t)
	nat := n.natGateway(t)
	table := n.createRouteTable(t, n.vpcID)
	everywhere, local := aws.String("0.0.0.0/0"), aws.String("10.67.0.0/16")

	if _, err := n.client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: everywhere, GatewayId: aws.String(gateway),
	}); err != nil {
		t.Fatal(err)
	}

	replaced, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: everywhere, NatGatewayId: aws.String(nat),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_replace", replaced)

	if _, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: local, NatGatewayId: aws.String(nat),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_routes", n.routes(t, table))

	if _, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: local, LocalTarget: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_local_reset", n.routes(t, table))

	cases := map[string]*ec2.ReplaceRouteInput{
		"unknown destination": {
			RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("192.168.0.0/16"), GatewayId: aws.String(gateway),
		},
		"local target on another route": {
			RouteTableId: aws.String(table), DestinationCidrBlock: everywhere, LocalTarget: aws.Bool(true),
		},
		"no target": {RouteTableId: aws.String(table), DestinationCidrBlock: everywhere},
		"unknown table": {
			RouteTableId: aws.String("rtb-00000000000000000"), DestinationCidrBlock: everywhere, GatewayId: aws.String(gateway),
		},
	}

	got := map[string]string{}

	for name, in := range cases {
		_, err := n.client.ReplaceRoute(ctx, in)
		got[name] = asEC2APIError(t, err).Code
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
	golden.New(t).Assert(t.Name()+"_routes_after_errors", n.routes(t, table))
}

func TestEC2_ReplaceRouteTableAssociation(t *testing.T) {
	n := newRouteNetwork(t, "10.68.0.0/16", "10.68.1.0/24")
	ctx := t.Context()
	first := n.createRouteTable(t, n.vpcID)
	second := n.createRouteTable(t, n.vpcID)
	foreign := n.createRouteTable(t, n.createVpc(t, "10.69.0.0/16"))

	association, err := n.associate(t, first, n.subnetID)
	if err != nil {
		t.Fatal(err)
	}

	replaced, err := n.client.ReplaceRouteTableAssociation(ctx, &ec2.ReplaceRouteTableAssociationInput{
		AssociationId: association.AssociationId, RouteTableId: aws.String(second),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("NewAssociationId", "ResultMetadata")).Assert(t.Name()+"_replace", replaced)
	golden.New(t).Assert(t.Name()+"_left", len(n.describeRouteTable(t, first).Associations))
	golden.New(t, golden.WithIgnoreFields("RouteTableAssociationId", "RouteTableId", "SubnetId")).
		Assert(t.Name()+"_moved", n.describeRouteTable(t, second).Associations)

	cases := map[string]*ec2.ReplaceRouteTableAssociationInput{
		"replaced association": {AssociationId: association.AssociationId, RouteTableId: aws.String(first)},
		"unknown table": {
			AssociationId: replaced.NewAssociationId, RouteTableId: aws.String("rtb-00000000000000000"),
		},
		"table of another VPC": {AssociationId: replaced.NewAssociationId, RouteTableId: aws.String(foreign)},
	}

	got := map[string]string{}

	for name, in := range cases {
		_, err := n.client.ReplaceRouteTableAssociation(ctx, in)
		got[name] = asEC2APIError(t, err).Code
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}
