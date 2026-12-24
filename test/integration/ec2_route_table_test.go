//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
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

	return aws.ToString(out.RouteTable.RouteTableId)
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
