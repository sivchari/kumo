//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// TestEC2_Route_Blackhole checks that a route turns blackhole when its target
// is lost, and that a target kumo never held stays active.
func TestEC2_Route_Blackhole(t *testing.T) {
	n := newRouteNetwork(t, "10.188.0.0/16", "10.188.1.0/24")
	ctx := t.Context()
	table := n.createRouteTable(t, n.vpcID)
	gateway := n.internetGateway(t)
	nat := n.natGateway(t)
	instanceID := createRouteTargetInstance(t, n)

	eni, err := n.client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{SubnetId: aws.String(n.subnetID)})
	if err != nil {
		t.Fatal(err)
	}

	eniID := eni.NetworkInterface.NetworkInterfaceId

	for _, input := range []ec2.CreateRouteInput{
		{DestinationCidrBlock: aws.String("10.1.0.0/24"), GatewayId: aws.String(gateway)},
		{DestinationCidrBlock: aws.String("10.2.0.0/24"), NatGatewayId: aws.String(nat)},
		{DestinationCidrBlock: aws.String("10.3.0.0/24"), InstanceId: aws.String(instanceID)},
		{DestinationCidrBlock: aws.String("10.4.0.0/24"), NetworkInterfaceId: eniID},
		{DestinationCidrBlock: aws.String("10.5.0.0/24"), TransitGatewayId: aws.String("tgw-0123456789abcdef0")},
		// EC2 reports a NAT gateway named as the gateway as a NAT gateway.
		{DestinationCidrBlock: aws.String("10.6.0.0/24"), GatewayId: aws.String(nat)},
	} {
		input.RouteTableId = aws.String(table)
		if _, err := n.client.CreateRoute(ctx, &input); err != nil {
			t.Fatal(err)
		}
	}

	ordered := golden.New(t, golden.WithIgnoreOrder(false))
	ordered.Assert(t.Name()+"_active", n.routes(t, table))

	attachment := &ec2.DetachInternetGatewayInput{InternetGatewayId: aws.String(gateway), VpcId: aws.String(n.vpcID)}
	if _, err := n.client.DetachInternetGateway(ctx, attachment); err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_detached", n.routes(t, table))

	if _, err := n.client.AttachInternetGateway(ctx, &ec2.AttachInternetGatewayInput{
		InternetGatewayId: aws.String(gateway), VpcId: aws.String(n.vpcID),
	}); err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_attached_again", n.routes(t, table))

	loseRouteTargets(t, n, attachment, nat, instanceID, aws.ToString(eniID))
	ordered.Assert(t.Name()+"_lost", n.routes(t, table))

	found, err := n.client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		Filters: []types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{n.vpcID}},
			{Name: aws.String("route.state"), Values: []string{"blackhole"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ids := make([]string, 0, len(found.RouteTables))
	for _, rt := range found.RouteTables {
		ids = append(ids, aws.ToString(rt.RouteTableId))
	}

	if !slices.Equal(ids, []string{table}) {
		t.Errorf("route tables with a blackhole route = %v, want %s", ids, table)
	}

	if _, err := n.client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId:         aws.String(table),
		DestinationCidrBlock: aws.String("10.2.0.0/24"),
		TransitGatewayId:     aws.String("tgw-0123456789abcdef0"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := n.client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
		RouteTableId: aws.String(table), DestinationCidrBlock: aws.String("10.3.0.0/24"),
	}); err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_repaired", n.routes(t, table))
}

// createRouteTargetInstance launches an instance in the subnet of the network
// and terminates it when the test ends.
func createRouteTargetInstance(t *testing.T, n *routeNetwork) string {
	t.Helper()

	out, err := n.client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT3Micro,
		SubnetId:     aws.String(n.subnetID),
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.Instances[0].InstanceId)

	t.Cleanup(func() {
		_, _ = n.client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
	})

	return id
}

// loseRouteTargets deletes every target of the routes of the blackhole test.
func loseRouteTargets(
	t *testing.T, n *routeNetwork, attachment *ec2.DetachInternetGatewayInput, nat, instanceID, eniID string,
) {
	t.Helper()

	ctx := t.Context()

	if _, err := n.client.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(nat)}); err != nil {
		t.Fatal(err)
	}

	if _, err := n.client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: []string{instanceID},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := n.client.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{
		NetworkInterfaceId: aws.String(eniID),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := n.client.DetachInternetGateway(ctx, attachment); err != nil {
		t.Fatal(err)
	}

	if _, err := n.client.DeleteInternetGateway(ctx, &ec2.DeleteInternetGatewayInput{
		InternetGatewayId: attachment.InternetGatewayId,
	}); err != nil {
		t.Fatal(err)
	}
}
