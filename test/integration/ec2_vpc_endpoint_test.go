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

const (
	gatewayEndpointService   = "com.amazonaws.us-east-1.s3"
	interfaceEndpointService = "com.amazonaws.us-east-1.ssm"
	unknownVpcEndpointID     = "vpce-0000000000000000f"
)

// createEndpointTestVpc creates a VPC that is deleted when the test ends.
func createEndpointTestVpc(t *testing.T, client *ec2.Client, cidr string) string {
	t.Helper()

	out, err := client.CreateVpc(t.Context(), &ec2.CreateVpcInput{CidrBlock: aws.String(cidr)})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.Vpc.VpcId)

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: aws.String(id)})
	})

	return id
}

// createTestVpcEndpoint creates an endpoint that is deleted when the test ends.
func createTestVpcEndpoint(t *testing.T, client *ec2.Client, input *ec2.CreateVpcEndpointInput) *ec2.CreateVpcEndpointOutput {
	t.Helper()

	out, err := client.CreateVpcEndpoint(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.VpcEndpoint.VpcEndpointId)

	t.Cleanup(func() {
		_, _ = client.DeleteVpcEndpoints(context.Background(), &ec2.DeleteVpcEndpointsInput{VpcEndpointIds: []string{id}})
	})

	return out
}

func describeVpcEndpoint(t *testing.T, client *ec2.Client, id string) types.VpcEndpoint {
	t.Helper()

	out, err := client.DescribeVpcEndpoints(t.Context(), &ec2.DescribeVpcEndpointsInput{VpcEndpointIds: []string{id}})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.VpcEndpoints) != 1 {
		t.Fatalf("got %d endpoints, want 1", len(out.VpcEndpoints))
	}

	return out.VpcEndpoints[0]
}

func TestEC2_VpcEndpoint_Gateway(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := createEndpointTestVpc(t, client, "10.182.0.0/16")

	routeTable, err := client.CreateRouteTable(ctx, &ec2.CreateRouteTableInput{VpcId: aws.String(vpcID)})
	if err != nil {
		t.Fatal(err)
	}

	routeTableID := aws.ToString(routeTable.RouteTable.RouteTableId)

	t.Cleanup(func() {
		_, _ = client.DeleteRouteTable(context.Background(), &ec2.DeleteRouteTableInput{RouteTableId: aws.String(routeTableID)})
	})

	input := &ec2.CreateVpcEndpointInput{
		VpcId:         aws.String(vpcID),
		ServiceName:   aws.String(gatewayEndpointService),
		RouteTableIds: []string{routeTableID},
		ClientToken:   aws.String(uniqueName("endpoint")),
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeVpcEndpoint,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("gateway")}},
		}},
	}
	created := createTestVpcEndpoint(t, client, input)
	id := aws.ToString(created.VpcEndpoint.VpcEndpointId)

	golden.New(t, golden.WithIgnoreFields(
		"ClientToken", "VpcEndpointId", "VpcId", "RouteTableIds", "CreationTimestamp", "ResultMetadata",
	)).Assert(t.Name()+"_create", created)

	retried, err := client.CreateVpcEndpoint(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(retried.VpcEndpoint.VpcEndpointId); got != id {
		t.Errorf("retry with the same client token made %s, want %s", got, id)
	}

	input.PolicyDocument = aws.String(`{"Statement":[]}`)
	_, err = client.CreateVpcEndpoint(ctx, input)
	golden.New(t).Assert(t.Name()+"_token_mismatch", asEC2APIError(t, err))

	lists, err := client.DescribePrefixLists(ctx, &ec2.DescribePrefixListsInput{
		Filters: []types.Filter{{Name: aws.String("prefix-list-name"), Values: []string{gatewayEndpointService}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_prefix_list", lists)

	routed, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		Filters: []types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{vpcID}},
			{Name: aws.String("route.destination-prefix-list-id"), Values: []string{aws.ToString(lists.PrefixLists[0].PrefixListId)}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(routed.RouteTables) != 1 || aws.ToString(routed.RouteTables[0].RouteTableId) != routeTableID {
		t.Fatalf("route tables with the prefix list = %+v, want %s", routed.RouteTables, routeTableID)
	}

	golden.New(t, golden.WithIgnoreFields("GatewayId")).Assert(t.Name()+"_routes", routed.RouteTables[0].Routes)

	_, err = client.ModifyVpcEndpoint(ctx, &ec2.ModifyVpcEndpointInput{
		VpcEndpointId:       aws.String(id),
		RemoveRouteTableIds: []string{routeTableID},
		PolicyDocument:      aws.String(`{"Statement":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("VpcEndpointId", "VpcId", "CreationTimestamp")).
		Assert(t.Name()+"_modified", describeVpcEndpoint(t, client, id))

	deleted, err := client.DeleteVpcEndpoints(ctx, &ec2.DeleteVpcEndpointsInput{
		VpcEndpointIds: []string{id, unknownVpcEndpointID},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_delete", deleted)

	_, err = client.DescribeVpcEndpoints(ctx, &ec2.DescribeVpcEndpointsInput{VpcEndpointIds: []string{id}})
	golden.New(t).Assert(t.Name()+"_describe_deleted", asEC2APIErrorMasked(t, err, id))
}

func TestEC2_VpcEndpoint_Interface(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := createEndpointTestVpc(t, client, "10.183.0.0/16")

	subnet, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId:     aws.String(vpcID),
		CidrBlock: aws.String("10.183.1.0/24"),
	})
	if err != nil {
		t.Fatal(err)
	}

	subnetID := aws.ToString(subnet.Subnet.SubnetId)

	t.Cleanup(func() {
		_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)})
	})

	input := &ec2.CreateVpcEndpointInput{
		VpcId:             aws.String(vpcID),
		ServiceName:       aws.String(interfaceEndpointService),
		VpcEndpointType:   types.VpcEndpointTypeInterface,
		SubnetIds:         []string{subnetID},
		PrivateDnsEnabled: aws.Bool(true),
	}

	// The VPC has no DNS hostnames yet, which private DNS needs.
	_, err = client.CreateVpcEndpoint(ctx, input)
	golden.New(t).Assert(t.Name()+"_private_dns_without_hostnames", asEC2APIError(t, err))

	_, err = client.ModifyVpcAttribute(ctx, &ec2.ModifyVpcAttributeInput{
		VpcId:              aws.String(vpcID),
		EnableDnsHostnames: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(createTestVpcEndpoint(t, client, input).VpcEndpoint.VpcEndpointId)
	endpoint := describeVpcEndpoint(t, client, id)

	golden.New(t, golden.WithIgnoreFields(
		"VpcEndpointId", "VpcId", "SubnetIds", "GroupId", "NetworkInterfaceIds", "DnsName", "HostedZoneId",
		"CreationTimestamp",
	)).Assert(t.Name()+"_describe", endpoint)

	if len(endpoint.NetworkInterfaceIds) != 1 {
		t.Fatalf("network interfaces = %v, want one", endpoint.NetworkInterfaceIds)
	}

	eniID := endpoint.NetworkInterfaceIds[0]

	enis, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		NetworkInterfaceIds: []string{eniID},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"NetworkInterfaceId", "VpcId", "SubnetId", "GroupId", "MacAddress", "Description", "ResultMetadata",
	)).Assert(t.Name()+"_network_interface", enis)

	_, err = client.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: aws.String(eniID)})

	inUse := asEC2APIErrorMasked(t, err, eniID)
	if inUse.Code != "InvalidNetworkInterface.InUse" {
		t.Errorf("deleting the interface of an endpoint: %s", inUse.Code)
	}

	_, err = client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)})
	golden.New(t).Assert(t.Name()+"_delete_subnet", asEC2APIErrorMasked(t, err, subnetID))

	group, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String("endpoint"),
		Description: aws.String("endpoint"),
		VpcId:       aws.String(vpcID),
	})
	if err != nil {
		t.Fatal(err)
	}

	groupID := aws.ToString(group.GroupId)

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)})
	})

	_, err = client.ModifyVpcEndpoint(ctx, &ec2.ModifyVpcEndpointInput{
		VpcEndpointId:          aws.String(id),
		AddSecurityGroupIds:    []string{groupID},
		RemoveSecurityGroupIds: []string{aws.ToString(endpoint.Groups[0].GroupId)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// A refused modification changes nothing, including its valid part.
	_, err = client.ModifyVpcEndpoint(ctx, &ec2.ModifyVpcEndpointInput{
		VpcEndpointId:    aws.String(id),
		RemoveSubnetIds:  []string{subnetID},
		AddRouteTableIds: []string{"rtb-0000000000000000f"},
	})
	golden.New(t).Assert(t.Name()+"_add_route_table", asEC2APIError(t, err))

	golden.New(t, golden.WithIgnoreFields("GroupId")).
		Assert(t.Name()+"_groups", describeVpcEndpoint(t, client, id).Groups)

	if got := describeVpcEndpoint(t, client, id).SubnetIds; len(got) != 1 {
		t.Errorf("subnets after a refused modification = %v", got)
	}

	_, err = client.DeleteVpcEndpoints(ctx, &ec2.DeleteVpcEndpointsInput{VpcEndpointIds: []string{id}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		NetworkInterfaceIds: []string{eniID},
	})
	golden.New(t).Assert(t.Name()+"_network_interface_deleted", asEC2APIErrorMasked(t, err, eniID))
}

func TestEC2_VpcEndpoint_Errors(t *testing.T) {
	client := newEC2Client(t)
	vpcID := createEndpointTestVpc(t, client, "10.184.0.0/16")

	create := func(input ec2.CreateVpcEndpointInput) func(context.Context) error {
		return func(ctx context.Context) error {
			if input.VpcId == nil {
				input.VpcId = aws.String(vpcID)
			}

			_, err := client.CreateVpcEndpoint(ctx, &input)

			return err
		}
	}

	tests := map[string]func(context.Context) error{
		"unknown_vpc": create(ec2.CreateVpcEndpointInput{
			VpcId:       aws.String("vpc-0000000000000000f"),
			ServiceName: aws.String(gatewayEndpointService),
		}),
		"unknown_service": create(ec2.CreateVpcEndpointInput{
			ServiceName: aws.String("com.amazonaws.us-east-1.nothing"),
		}),
		"unsupported_type": create(ec2.CreateVpcEndpointInput{
			ServiceName:     aws.String(interfaceEndpointService),
			VpcEndpointType: types.VpcEndpointTypeGatewayLoadBalancer,
		}),
		"invalid_policy": create(ec2.CreateVpcEndpointInput{
			ServiceName:    aws.String(gatewayEndpointService),
			PolicyDocument: aws.String("{"),
		}),
		"unknown_route_table": create(ec2.CreateVpcEndpointInput{
			ServiceName:   aws.String(gatewayEndpointService),
			RouteTableIds: []string{"rtb-0000000000000000f"},
		}),
		"modify_unknown_endpoint": func(ctx context.Context) error {
			_, err := client.ModifyVpcEndpoint(ctx, &ec2.ModifyVpcEndpointInput{
				VpcEndpointId: aws.String(unknownVpcEndpointID),
			})

			return err
		},
		"unknown_prefix_list": func(ctx context.Context) error {
			_, err := client.DescribePrefixLists(ctx, &ec2.DescribePrefixListsInput{
				PrefixListIds: []string{"pl-0000000000000000f"},
			})

			return err
		},
		"delete_vpc_with_endpoint": func(ctx context.Context) error {
			_, err := client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})

			return err
		},
	}

	createTestVpcEndpoint(t, client, &ec2.CreateVpcEndpointInput{
		VpcId:       aws.String(vpcID),
		ServiceName: aws.String(gatewayEndpointService),
	})

	// One golden file for the table: a file per subtest would be named after
	// the closure.
	got := make(map[string]ec2APIError, len(tests))
	for name, call := range tests {
		got[name] = asEC2APIErrorMasked(t, call(t.Context()), vpcID)
	}

	golden.New(t).Assert(t.Name(), got)
}
