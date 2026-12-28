//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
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

// orderedGolden compares arrays in order, which golden does not by default.
func orderedGolden(t *testing.T, ignored ...string) *golden.Golden {
	t.Helper()

	return golden.New(t, golden.WithIgnoreFields(ignored...), golden.WithIgnoreOrder(false))
}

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

	orderedGolden(t,
		"ClientToken", "VpcEndpointId", "VpcId", "RouteTableIds", "CreationTimestamp", "ResultMetadata",
	).Assert(t.Name()+"_create", created)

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

	orderedGolden(t, "ResultMetadata").Assert(t.Name()+"_prefix_list", lists)

	prefixListID := aws.ToString(lists.PrefixLists[0].PrefixListId)

	routed, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		Filters: []types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{vpcID}},
			{Name: aws.String("route.destination-prefix-list-id"), Values: []string{prefixListID}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(routed.RouteTables) != 1 || aws.ToString(routed.RouteTables[0].RouteTableId) != routeTableID {
		t.Fatalf("route tables with the prefix list = %+v, want %s", routed.RouteTables, routeTableID)
	}

	routes := routed.RouteTables[0].Routes
	orderedGolden(t, "GatewayId").Assert(t.Name()+"_routes", routes)

	i := slices.IndexFunc(routes, func(r types.Route) bool { return r.DestinationPrefixListId != nil })
	if i < 0 || aws.ToString(routes[i].GatewayId) != id {
		t.Errorf("routes = %+v, want the prefix list route to target %s", routes, id)
	}

	_, err = client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
		RouteTableId:            aws.String(routeTableID),
		DestinationPrefixListId: aws.String(prefixListID),
	})
	golden.New(t).Assert(t.Name()+"_delete_route", asEC2APIErrorMasked(t, err, id))

	_, err = client.ReplaceRoute(ctx, &ec2.ReplaceRouteInput{
		RouteTableId:            aws.String(routeTableID),
		DestinationPrefixListId: aws.String(prefixListID),
		GatewayId:               aws.String("igw-0000000000000000f"),
	})
	golden.New(t).Assert(t.Name()+"_replace_route", asEC2APIErrorMasked(t, err, id))

	_, err = client.DeleteRoute(ctx, &ec2.DeleteRouteInput{
		RouteTableId:            aws.String(routeTableID),
		DestinationPrefixListId: aws.String("pl-0000000000000000f"),
	})
	golden.New(t).Assert(t.Name()+"_delete_unknown_route", asEC2APIErrorMasked(t, err, routeTableID))

	for region, want := range map[string]int{"us-east-1": 1, "eu-west-1": 0} {
		filtered, err := client.DescribeVpcEndpoints(ctx, &ec2.DescribeVpcEndpointsInput{
			Filters: []types.Filter{
				{Name: aws.String("vpc-id"), Values: []string{vpcID}},
				{Name: aws.String("service-region"), Values: []string{region}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		if got := len(filtered.VpcEndpoints); got != want {
			t.Errorf("endpoints with service-region %s = %d, want %d", region, got, want)
		}
	}

	_, err = client.ModifyVpcEndpoint(ctx, &ec2.ModifyVpcEndpointInput{
		VpcEndpointId:       aws.String(id),
		RemoveRouteTableIds: []string{routeTableID},
		PolicyDocument:      aws.String(`{"Statement":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	orderedGolden(t, "VpcEndpointId", "VpcId", "CreationTimestamp").
		Assert(t.Name()+"_modified", describeVpcEndpoint(t, client, id))

	// The route leaves the table with the endpoint.
	removed, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{RouteTableIds: []string{routeTableID}})
	if err != nil {
		t.Fatal(err)
	}

	if slices.ContainsFunc(removed.RouteTables[0].Routes, func(r types.Route) bool { return r.DestinationPrefixListId != nil }) {
		t.Errorf("routes after removing the table = %+v, want no prefix list route", removed.RouteTables[0].Routes)
	}

	// A reset restores the full access policy, and a deleted route table leaves
	// the endpoint.
	if _, err := client.ModifyVpcEndpoint(ctx, &ec2.ModifyVpcEndpointInput{
		VpcEndpointId: aws.String(id), AddRouteTableIds: []string{routeTableID}, ResetPolicy: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{RouteTableId: aws.String(routeTableID)}); err != nil {
		t.Fatal(err)
	}

	reset := describeVpcEndpoint(t, client, id)
	if len(reset.RouteTableIds) != 0 || aws.ToString(reset.PolicyDocument) != aws.ToString(created.VpcEndpoint.PolicyDocument) {
		t.Errorf("route tables, policy = %v, %s, want none and the initial policy",
			reset.RouteTableIds, aws.ToString(reset.PolicyDocument))
	}

	deleted, err := client.DeleteVpcEndpoints(ctx, &ec2.DeleteVpcEndpointsInput{
		VpcEndpointIds: []string{id, unknownVpcEndpointID},
	})
	if err != nil {
		t.Fatal(err)
	}

	orderedGolden(t, "ResultMetadata").Assert(t.Name()+"_delete", deleted)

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

	orderedGolden(t,
		"VpcEndpointId", "VpcId", "SubnetIds", "GroupId", "NetworkInterfaceIds", "DnsName", "HostedZoneId",
		"CreationTimestamp",
	).Assert(t.Name()+"_describe", endpoint)

	if len(endpoint.NetworkInterfaceIds) != 1 || len(endpoint.DnsEntries) != 2 {
		t.Fatalf("network interfaces = %v, DNS entries = %+v", endpoint.NetworkInterfaceIds, endpoint.DnsEntries)
	}

	own := aws.ToString(endpoint.DnsEntries[0].DnsName)
	if !strings.HasPrefix(own, id+"-") || !strings.HasSuffix(own, ".ssm.us-east-1.vpce.amazonaws.com") {
		t.Errorf("own DNS name = %s", own)
	}

	if got := aws.ToString(endpoint.DnsEntries[1].DnsName); got != "ssm.us-east-1.amazonaws.com" {
		t.Errorf("private DNS name = %s, want ssm.us-east-1.amazonaws.com", got)
	}

	// One endpoint of a VPC holds the private DNS name of a service.
	_, err = client.CreateVpcEndpoint(ctx, input)
	golden.New(t).Assert(t.Name()+"_private_dns_conflict", asEC2APIErrorMasked(t, err, vpcID))

	input.PrivateDnsEnabled = aws.Bool(false)
	second := aws.ToString(createTestVpcEndpoint(t, client, input).VpcEndpoint.VpcEndpointId)

	_, err = client.ModifyVpcEndpoint(ctx, &ec2.ModifyVpcEndpointInput{
		VpcEndpointId:     aws.String(second),
		PrivateDnsEnabled: aws.Bool(true),
	})
	golden.New(t).Assert(t.Name()+"_modify_private_dns_conflict", asEC2APIErrorMasked(t, err, vpcID))

	_, err = client.DeleteVpcEndpoints(ctx, &ec2.DeleteVpcEndpointsInput{VpcEndpointIds: []string{second}})
	if err != nil {
		t.Fatal(err)
	}

	// The private name spells the labels of the service in reverse.
	input.PrivateDnsEnabled = aws.Bool(true)
	input.ServiceName = aws.String("com.amazonaws.us-east-1.ecr.api")
	ecr := createTestVpcEndpoint(t, client, input).VpcEndpoint

	if len(ecr.DnsEntries) != 2 || aws.ToString(ecr.DnsEntries[1].DnsName) != "api.ecr.us-east-1.amazonaws.com" {
		t.Errorf("DNS entries of ecr.api = %+v, want api.ecr.us-east-1.amazonaws.com", ecr.DnsEntries)
	}

	eniID := endpoint.NetworkInterfaceIds[0]

	enis, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		NetworkInterfaceIds: []string{eniID},
	})
	if err != nil {
		t.Fatal(err)
	}

	orderedGolden(t,
		"NetworkInterfaceId", "VpcId", "SubnetId", "GroupId", "MacAddress", "Description", "ResultMetadata",
	).Assert(t.Name()+"_network_interface", enis)

	managed, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		Filters: []types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{vpcID}},
			{Name: aws.String("requester-managed"), Values: []string{"true"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := len(managed.NetworkInterfaces); got != 2 {
		t.Errorf("requester-managed interfaces = %d, want one per endpoint", got)
	}

	address, err := client.AllocateAddress(ctx, &ec2.AllocateAddressInput{Domain: types.DomainTypeVpc})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.ReleaseAddress(context.Background(), &ec2.ReleaseAddressInput{AllocationId: address.AllocationId})
	})

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId:       address.AllocationId,
		NetworkInterfaceId: aws.String(eniID),
	})
	golden.New(t).Assert(t.Name()+"_associate_address", asEC2APIErrorMasked(t, err, eniID))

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

	orderedGolden(t, "GroupId").Assert(t.Name()+"_groups", describeVpcEndpoint(t, client, id).Groups)

	moved, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		NetworkInterfaceIds: []string{eniID},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := moved.NetworkInterfaces[0].Groups; len(got) != 1 || aws.ToString(got[0].GroupId) != groupID {
		t.Errorf("groups of the endpoint interface = %+v, want %s", got, groupID)
	}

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

// A client of another region reaches the services of its region, and an
// interface endpoint reaches another region when asked to.
func TestEC2_VpcEndpoint_Regions(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := createEndpointTestVpc(t, client, "10.187.0.0/16")
	ireland := ec2.NewFromConfig(awsConfig(t), func(o *ec2.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.Region = "eu-west-1"
	})

	gateway := createTestVpcEndpoint(t, ireland, &ec2.CreateVpcEndpointInput{
		VpcId:       aws.String(vpcID),
		ServiceName: aws.String("com.amazonaws.eu-west-1.s3"),
	})

	if got := aws.ToString(gateway.VpcEndpoint.ServiceRegion); got != "eu-west-1" {
		t.Errorf("service region of the gateway = %s, want eu-west-1", got)
	}

	lists, err := ireland.DescribePrefixLists(ctx, &ec2.DescribePrefixListsInput{})
	if err != nil {
		t.Fatal(err)
	}

	orderedGolden(t, "ResultMetadata").Assert(t.Name()+"_prefix_lists", sortedPrefixListNames(lists.PrefixLists))

	crossRegion := createTestVpcEndpoint(t, client, &ec2.CreateVpcEndpointInput{
		VpcId:           aws.String(vpcID),
		ServiceName:     aws.String("com.amazonaws.eu-west-1.ssm"),
		ServiceRegion:   aws.String("eu-west-1"),
		VpcEndpointType: types.VpcEndpointTypeInterface,
	})

	if got := aws.ToString(crossRegion.VpcEndpoint.ServiceRegion); got != "eu-west-1" {
		t.Errorf("service region of the interface endpoint = %s, want eu-west-1", got)
	}
}

// The China regions name some interface services "cn.com.amazonaws".
func TestEC2_VpcEndpoint_China(t *testing.T) {
	ctx := t.Context()
	vpcID := createEndpointTestVpc(t, newEC2Client(t), "10.189.0.0/16")
	beijing := ec2.NewFromConfig(awsConfig(t), func(o *ec2.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.Region = "cn-north-1"
	})

	endpoint := createTestVpcEndpoint(t, beijing, &ec2.CreateVpcEndpointInput{
		VpcId:           aws.String(vpcID),
		ServiceName:     aws.String("cn.com.amazonaws.cn-north-1.ecr.dkr"),
		VpcEndpointType: types.VpcEndpointTypeInterface,
	})

	got := describeVpcEndpoint(t, beijing, aws.ToString(endpoint.VpcEndpoint.VpcEndpointId))
	if name := aws.ToString(got.ServiceName); name != "cn.com.amazonaws.cn-north-1.ecr.dkr" {
		t.Errorf("service name = %s", name)
	}

	// Only the China regions have such names.
	_, err := newEC2Client(t).CreateVpcEndpoint(ctx, &ec2.CreateVpcEndpointInput{
		VpcId:           aws.String(vpcID),
		ServiceName:     aws.String("cn.com.amazonaws.us-east-1.ecr.dkr"),
		VpcEndpointType: types.VpcEndpointTypeInterface,
	})
	golden.New(t).Assert(t.Name()+"_outside_china", asEC2APIError(t, err))
}

// sortedPrefixListNames returns the names of the eu-west-1 lists in order. The
// endpoints of other tests add lists of their own regions.
func sortedPrefixListNames(lists []types.PrefixList) []string {
	names := make([]string, 0, len(lists))

	for _, list := range lists {
		if name := aws.ToString(list.PrefixListName); strings.Contains(name, ".eu-west-1.") {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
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
		"gateway_of_another_region": create(ec2.CreateVpcEndpointInput{
			ServiceName: aws.String("com.amazonaws.eu-west-1.s3"),
		}),
		"interface_of_another_region": create(ec2.CreateVpcEndpointInput{
			ServiceName:     aws.String("com.amazonaws.eu-west-1.ssm"),
			VpcEndpointType: types.VpcEndpointTypeInterface,
		}),
		"gateway_with_service_region": create(ec2.CreateVpcEndpointInput{
			ServiceName:   aws.String("com.amazonaws.eu-west-1.s3"),
			ServiceRegion: aws.String("eu-west-1"),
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

	routeTable := func(vpc string) string {
		out, err := client.CreateRouteTable(t.Context(), &ec2.CreateRouteTableInput{VpcId: aws.String(vpc)})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteRouteTable(context.Background(),
				&ec2.DeleteRouteTableInput{RouteTableId: out.RouteTable.RouteTableId})
		})

		return aws.ToString(out.RouteTable.RouteTableId)
	}
	gateway := ec2.CreateVpcEndpointInput{VpcId: aws.String(vpcID), ServiceName: aws.String(gatewayEndpointService)}
	createTestVpcEndpoint(t, client, &gateway)

	// One golden file for the table: a file per subtest would be named after
	// the closure. The endpoint is all the VPC holds, so it alone refuses the
	// deletion.
	got := make(map[string]ec2APIError, len(tests))
	for name, call := range tests {
		got[name] = asEC2APIErrorMasked(t, call(t.Context()), vpcID)
	}

	golden.New(t).Assert(t.Name(), got)

	// An endpoint takes only the route tables of its VPC, and a route table
	// one gateway endpoint of each service.
	own := routeTable(vpcID)
	foreign := routeTable(createEndpointTestVpc(t, client, "10.174.0.0/16"))
	gateway.RouteTableIds = []string{own}
	createTestVpcEndpoint(t, client, &gateway)

	for name, id := range map[string]string{"_foreign_route_table": foreign, "_second_gateway_route": own} {
		_, err := client.CreateVpcEndpoint(t.Context(), &ec2.CreateVpcEndpointInput{
			VpcId: aws.String(vpcID), ServiceName: aws.String(gatewayEndpointService), RouteTableIds: []string{id},
		})
		golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+name, asEC2APIError(t, err))
	}
}
