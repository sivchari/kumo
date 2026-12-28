//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newEC2Client(t *testing.T) *ec2.Client {
	t.Helper()

	return ec2.NewFromConfig(awsConfig(t), func(o *ec2.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// TestEC2_MissingParameter checks that a request without a required parameter
// fails with MissingParameter naming it. The SDK only validates the members its
// model marks as required, so ImageId and InstanceIds reach the server.
func TestEC2_MissingParameter(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	_, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	})
	golden.New(t).Assert(t.Name()+"_run_instances_image_id", asEC2APIError(t, err))

	_, err = client.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{}})
	golden.New(t).Assert(t.Name()+"_start_instances_instance_ids", asEC2APIError(t, err))
}

// instanceIgnore are the values of an instance that differ from run to run.
var instanceIgnore = []string{
	"InstanceId", "ReservationId", "RequesterId", "OwnerId", "LaunchTime", "PrivateIpAddress", "PrivateDnsName",
	"VolumeId", "AttachTime", "ResultMetadata",
}

func TestEC2_RunAndDescribeInstances(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Run instances
	runResult, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(2),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(instanceIgnore...)).Assert(t.Name()+"_run", runResult)

	instanceIDs := make([]string, 0, len(runResult.Instances))
	for _, inst := range runResult.Instances {
		instanceIDs = append(instanceIDs, *inst.InstanceId)
	}

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{
			InstanceIds: instanceIDs,
		})
	})

	// Describe instances
	descResult, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: instanceIDs,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(instanceIgnore...)).Assert(t.Name()+"_describe", descResult)
}

func TestEC2_StartAndStopInstances(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Run instance
	runResult, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to run instance: %v", err)
	}

	instanceID := *runResult.Instances[0].InstanceId

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{
			InstanceIds: []string{instanceID},
		})
	})

	// Stop instance
	stopResult, err := client.StopInstances(ctx, &ec2.StopInstancesInput{
		InstanceIds: []string{instanceID},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("InstanceId", "ResultMetadata")).Assert(t.Name()+"_stop", stopResult)

	// Start instance
	startResult, err := client.StartInstances(ctx, &ec2.StartInstancesInput{
		InstanceIds: []string{instanceID},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("InstanceId", "ResultMetadata")).Assert(t.Name()+"_start", startResult)
}

func TestEC2_TerminateInstances(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Run instance
	runResult, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to run instance: %v", err)
	}

	instanceID := *runResult.Instances[0].InstanceId

	// Terminate instance
	termResult, err := client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{
		InstanceIds: []string{instanceID},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("InstanceId", "ResultMetadata")).Assert(t.Name(), termResult)
}

func TestEC2_CreateAndDeleteSecurityGroup(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	groupName := "test-security-group"

	// Create security group
	createResult, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(groupName),
		Description: aws.String("Test security group"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("GroupId", "ResultMetadata")).Assert(t.Name()+"_create", createResult)

	groupID := *createResult.GroupId

	// Delete security group
	_, err = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{
		GroupId: aws.String(groupID),
	})
	if err != nil {
		t.Fatalf("failed to delete security group: %v", err)
	}
}

func TestEC2_AuthorizeSecurityGroupIngress(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	groupName := "test-ingress-group"

	// Create security group
	createResult, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(groupName),
		Description: aws.String("Test ingress security group"),
	})
	if err != nil {
		t.Fatalf("failed to create security group: %v", err)
	}

	groupID := *createResult.GroupId

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{
			GroupId: aws.String(groupID),
		})
	})

	// Authorize ingress
	ingressResult, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(groupID),
		IpPermissions: []types.IpPermission{
			{
				IpProtocol: aws.String("tcp"),
				FromPort:   aws.Int32(22),
				ToPort:     aws.Int32(22),
				IpRanges: []types.IpRange{
					{
						CidrIp:      aws.String("0.0.0.0/0"),
						Description: aws.String("SSH access"),
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("SecurityGroupRuleId", "SecurityGroupRuleArn", "GroupId", "ResultMetadata")).Assert(t.Name(), ingressResult)
}

func TestEC2_KeyPair(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	input := &ec2.CreateKeyPairInput{KeyName: aws.String("test-key-pair")}
	byName := &ec2.DescribeKeyPairsInput{KeyNames: []string{"test-key-pair"}}

	created, err := client.CreateKeyPair(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteKeyPair(context.Background(), &ec2.DeleteKeyPairInput{KeyName: input.KeyName})
	})

	golden.New(t, golden.WithIgnoreFields("KeyPairId", "KeyFingerprint", "KeyMaterial", "ResultMetadata")).
		Assert(t.Name()+"_create", created)

	_, err = client.CreateKeyPair(ctx, input)
	golden.New(t).Assert(t.Name()+"_duplicate", asEC2APIError(t, err))

	described, err := client.DescribeKeyPairs(ctx, byName)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("KeyPairId", "KeyFingerprint", "CreateTime", "ResultMetadata")).
		Assert(t.Name()+"_describe", described)

	if _, err := client.DeleteKeyPair(ctx, &ec2.DeleteKeyPairInput{KeyName: input.KeyName}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeKeyPairs(ctx, byName)
	golden.New(t).Assert(t.Name()+"_deleted", asEC2APIError(t, err))
}

func TestEC2_CreateAndDeleteVpc(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Create VPC
	createResult, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.0.0.0/16"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("VpcId", "AssociationId", "OwnerId", "ResultMetadata")).
		Assert(t.Name()+"_create", createResult)

	vpcID := *createResult.Vpc.VpcId

	// Delete VPC
	_, err = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{
		VpcId: aws.String(vpcID),
	})
	if err != nil {
		t.Fatalf("failed to delete VPC: %v", err)
	}
}

func TestEC2_DescribeVpcs(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Create VPC
	createResult, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.0.0.0/16"),
	})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	vpcID := *createResult.Vpc.VpcId

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{
			VpcId: aws.String(vpcID),
		})
	})

	// Describe VPCs
	descResult, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{
		VpcIds: []string{vpcID},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("VpcId", "AssociationId", "OwnerId", "ResultMetadata")).Assert(t.Name(), descResult)
}

func TestEC2_CreateAndDeleteSubnet(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Create VPC first
	vpcResult, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.0.0.0/16"),
	})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	vpcID := *vpcResult.Vpc.VpcId

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{
			VpcId: aws.String(vpcID),
		})
	})

	// Create Subnet
	subnetResult, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId:     aws.String(vpcID),
		CidrBlock: aws.String("10.0.1.0/24"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("SubnetId", "SubnetArn", "VpcId", "OwnerId", "AvailabilityZoneId", "ResultMetadata")).Assert(t.Name()+"_create", subnetResult)

	subnetID := *subnetResult.Subnet.SubnetId

	// Delete Subnet
	_, err = client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{
		SubnetId: aws.String(subnetID),
	})
	if err != nil {
		t.Fatalf("failed to delete subnet: %v", err)
	}
}

func TestEC2_InternetGateway(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.0.0.0/16")

	created, err := client.CreateInternetGateway(ctx, &ec2.CreateInternetGatewayInput{})
	if err != nil {
		t.Fatal(err)
	}

	igwID := created.InternetGateway.InternetGatewayId
	detach := &ec2.DetachInternetGatewayInput{InternetGatewayId: igwID, VpcId: aws.String(vpcID)}
	remove := &ec2.DeleteInternetGatewayInput{InternetGatewayId: igwID}

	t.Cleanup(func() {
		_, _ = client.DetachInternetGateway(context.Background(), detach)
		_, _ = client.DeleteInternetGateway(context.Background(), remove)
	})

	golden.New(t, golden.WithIgnoreFields("InternetGatewayId", "OwnerId", "ResultMetadata")).
		Assert(t.Name()+"_create", created)

	_, err = client.AttachInternetGateway(ctx, &ec2.AttachInternetGatewayInput{
		InternetGatewayId: igwID, VpcId: aws.String("vpc-0123456789abcdef0"),
	})
	golden.New(t).Assert(t.Name()+"_attach_unknown_vpc", asEC2APIError(t, err))

	attach := &ec2.AttachInternetGatewayInput{InternetGatewayId: igwID, VpcId: aws.String(vpcID)}
	if _, err := client.AttachInternetGateway(ctx, attach); err != nil {
		t.Fatal(err)
	}

	errorGolden := golden.New(t, golden.WithIgnoreFields("Message"))

	_, err = client.AttachInternetGateway(ctx, attach)
	errorGolden.Assert(t.Name()+"_attach_twice", asEC2APIError(t, err))

	described, err := client.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		InternetGatewayIds: []string{aws.ToString(igwID)},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("InternetGatewayId", "OwnerId", "VpcId", "ResultMetadata")).
		Assert(t.Name()+"_describe", described)

	_, err = client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	errorGolden.Assert(t.Name()+"_delete_vpc", asEC2APIError(t, err))

	_, err = client.DeleteInternetGateway(ctx, remove)
	errorGolden.Assert(t.Name()+"_delete_attached", asEC2APIError(t, err))

	if _, err := client.DetachInternetGateway(ctx, detach); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteInternetGateway(ctx, remove); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		InternetGatewayIds: []string{aws.ToString(igwID)},
	})
	errorGolden.Assert(t.Name()+"_deleted", asEC2APIError(t, err))
}

func TestEC2_CreateRouteTableAndAssociate(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Create VPC first
	vpcResult, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.0.0.0/16"),
	})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	vpcID := *vpcResult.Vpc.VpcId

	// Create Subnet
	subnetResult, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId:     aws.String(vpcID),
		CidrBlock: aws.String("10.0.1.0/24"),
	})
	if err != nil {
		t.Fatalf("failed to create subnet: %v", err)
	}

	subnetID := *subnetResult.Subnet.SubnetId

	t.Cleanup(func() {
		_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{
			SubnetId: aws.String(subnetID),
		})
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{
			VpcId: aws.String(vpcID),
		})
	})

	// Create Route Table
	rtResult, err := client.CreateRouteTable(ctx, &ec2.CreateRouteTableInput{
		VpcId: aws.String(vpcID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("RouteTableId", "VpcId", "OwnerId", "ResultMetadata")).Assert(t.Name()+"_create_rt", rtResult)

	rtID := *rtResult.RouteTable.RouteTableId

	t.Cleanup(func() { deleteRouteTable(client, rtID) })

	// Associate Route Table with Subnet
	assocResult, err := client.AssociateRouteTable(ctx, &ec2.AssociateRouteTableInput{
		RouteTableId: aws.String(rtID),
		SubnetId:     aws.String(subnetID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("AssociationId", "ResultMetadata")).Assert(t.Name()+"_associate", assocResult)
}

func TestEC2_CreateRoute(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Create VPC first
	vpcResult, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.0.0.0/16"),
	})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	vpcID := *vpcResult.Vpc.VpcId

	// Create Internet Gateway
	igwResult, err := client.CreateInternetGateway(ctx, &ec2.CreateInternetGatewayInput{})
	if err != nil {
		t.Fatalf("failed to create internet gateway: %v", err)
	}

	igwID := *igwResult.InternetGateway.InternetGatewayId

	// Attach Internet Gateway to VPC
	_, err = client.AttachInternetGateway(ctx, &ec2.AttachInternetGatewayInput{
		InternetGatewayId: aws.String(igwID),
		VpcId:             aws.String(vpcID),
	})
	if err != nil {
		t.Fatalf("failed to attach internet gateway: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DetachInternetGateway(context.Background(), &ec2.DetachInternetGatewayInput{
			InternetGatewayId: aws.String(igwID),
			VpcId:             aws.String(vpcID),
		})
		_, _ = client.DeleteInternetGateway(context.Background(), &ec2.DeleteInternetGatewayInput{
			InternetGatewayId: aws.String(igwID),
		})
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{
			VpcId: aws.String(vpcID),
		})
	})

	// Create Route Table
	rtResult, err := client.CreateRouteTable(ctx, &ec2.CreateRouteTableInput{
		VpcId: aws.String(vpcID),
	})
	if err != nil {
		t.Fatalf("failed to create route table: %v", err)
	}

	rtID := *rtResult.RouteTable.RouteTableId

	t.Cleanup(func() { deleteRouteTable(client, rtID) })

	// Create Route
	_, err = client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId:         aws.String(rtID),
		DestinationCidrBlock: aws.String("0.0.0.0/0"),
		GatewayId:            aws.String(igwID),
	})
	if err != nil {
		t.Fatalf("failed to create route: %v", err)
	}

	// Describe Route Tables
	descResult, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		RouteTableIds: []string{rtID},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("RouteTableId", "VpcId", "OwnerId", "GatewayId", "ResultMetadata")).Assert(t.Name()+"_describe", descResult)
}

func TestEC2_CreateNatGateway(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// Create VPC first
	vpcResult, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.0.0.0/16"),
	})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	vpcID := *vpcResult.Vpc.VpcId

	// Create Subnet
	subnetResult, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId:     aws.String(vpcID),
		CidrBlock: aws.String("10.0.1.0/24"),
	})
	if err != nil {
		t.Fatalf("failed to create subnet: %v", err)
	}

	subnetID := *subnetResult.Subnet.SubnetId

	t.Cleanup(func() {
		_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{
			SubnetId: aws.String(subnetID),
		})
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{
			VpcId: aws.String(vpcID),
		})
	})

	// Create NAT Gateway (private connectivity type - no EIP required)
	natgwResult, err := client.CreateNatGateway(ctx, &ec2.CreateNatGatewayInput{
		SubnetId:         aws.String(subnetID),
		ConnectivityType: types.ConnectivityTypePrivate,
	})
	if err != nil {
		t.Fatal(err)
	}
	ignore := golden.WithIgnoreFields("NatGatewayId", "NetworkInterfaceId", "SubnetId", "VpcId", "CreateTime", "ResultMetadata")
	golden.New(t, ignore).Assert(t.Name()+"_create", natgwResult)

	natgwID := *natgwResult.NatGateway.NatGatewayId

	// The subnet cannot be deleted while the gateway is in it.
	t.Cleanup(func() {
		_, _ = client.DeleteNatGateway(context.Background(), &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(natgwID)})
	})

	// Describe NAT Gateways
	descResult, err := client.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{
		NatGatewayIds: []string{natgwID},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, ignore).Assert(t.Name()+"_describe", descResult)
}

func TestEC2_Tags(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	createdVpc, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.42.0.0/16"),
		TagSpecifications: []types.TagSpecification{
			{ResourceType: types.ResourceTypeVpc, Tags: tags("Name", "first", "Env", "test")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	vpcID := aws.ToString(createdVpc.Vpc.VpcId)

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	})

	golden.New(t).Assert(t.Name()+"_on_create", createdVpc.Vpc.Tags)

	createdSubnet, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId: aws.String(vpcID), CidrBlock: aws.String("10.42.1.0/24"),
		TagSpecifications: []types.TagSpecification{{ResourceType: types.ResourceTypeSubnet, Tags: tags("Name", "sub")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: createdSubnet.Subnet.SubnetId})
	})

	if got := createdSubnet.Subnet.Tags; len(got) != 1 || aws.ToString(got[0].Value) != "sub" {
		t.Errorf("tags of the created subnet = %+v, want those of the request", got)
	}

	createdVolume, err := client.CreateVolume(ctx, &ec2.CreateVolumeInput{
		AvailabilityZone: aws.String(testZone), Size: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	volumeID := aws.ToString(createdVolume.VolumeId)

	t.Cleanup(func() {
		_, _ = client.DeleteVolume(context.Background(), &ec2.DeleteVolumeInput{VolumeId: aws.String(volumeID)})
	})

	_, err = client.CreateTags(ctx, &ec2.CreateTagsInput{
		Resources: []string{"vpc-0123456789abcdef0"}, Tags: tags("Name", "nowhere"),
	})
	if err == nil {
		t.Error("CreateTags on a resource that does not exist succeeded")
	}

	if _, err := client.CreateTags(ctx, &ec2.CreateTagsInput{
		Resources: []string{vpcID, volumeID}, Tags: tags("Name", "second", "Team", "net"),
	}); err != nil {
		t.Fatal(err)
	}

	remove := func(input *ec2.DeleteTagsInput) {
		t.Helper()

		if _, err := client.DeleteTags(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	// A value deletes the tag only when it matches; no value deletes the key.
	remove(&ec2.DeleteTagsInput{Resources: []string{vpcID}, Tags: []types.Tag{
		{Key: aws.String("Env"), Value: aws.String("prod")},
		{Key: aws.String("Team")},
	}})

	describe := &ec2.DescribeTagsInput{Filters: []types.Filter{filter("resource-id", vpcID, volumeID)}}

	described, err := client.DescribeTags(ctx, describe)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResourceId", "ResultMetadata")).Assert(t.Name()+"_describe", described)

	remove(&ec2.DeleteTagsInput{Resources: []string{vpcID, volumeID}})

	described, err = client.DescribeTags(ctx, describe)
	if err != nil {
		t.Fatal(err)
	}

	if len(described.Tags) != 0 {
		t.Errorf("tags after DeleteTags without any = %d, want none", len(described.Tags))
	}
}

func TestEC2_VpcAttributes(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	created, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock: aws.String("10.60.7.9/16"), InstanceTenancy: types.TenancyDedicated,
	})
	if err != nil {
		t.Fatal(err)
	}

	vpcID := created.Vpc.VpcId
	if got := aws.ToString(created.Vpc.CidrBlock); got != "10.60.0.0/16" {
		t.Errorf("CIDR block = %q, want it without the host bits", got)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: vpcID})
	})

	check := func(wantSupport, wantHostnames bool) {
		t.Helper()

		support, err := client.DescribeVpcAttribute(ctx, &ec2.DescribeVpcAttributeInput{
			VpcId: vpcID, Attribute: types.VpcAttributeNameEnableDnsSupport,
		})
		if err != nil {
			t.Fatal(err)
		}

		hostnames, err := client.DescribeVpcAttribute(ctx, &ec2.DescribeVpcAttributeInput{
			VpcId: vpcID, Attribute: types.VpcAttributeNameEnableDnsHostnames,
		})
		if err != nil {
			t.Fatal(err)
		}

		gotSupport := aws.ToBool(support.EnableDnsSupport.Value)
		gotHostnames := aws.ToBool(hostnames.EnableDnsHostnames.Value)

		if gotSupport != wantSupport || gotHostnames != wantHostnames {
			t.Errorf("DNS support, hostnames = %v, %v, want %v, %v", gotSupport, gotHostnames, wantSupport, wantHostnames)
		}
	}
	modify := func(input *ec2.ModifyVpcAttributeInput) {
		t.Helper()

		input.VpcId = vpcID
		if _, err := client.ModifyVpcAttribute(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	check(true, false)
	modify(&ec2.ModifyVpcAttributeInput{EnableDnsHostnames: &types.AttributeBooleanValue{Value: aws.Bool(true)}})
	check(true, true)
	modify(&ec2.ModifyVpcAttributeInput{EnableDnsSupport: &types.AttributeBooleanValue{Value: aws.Bool(false)}})
	check(false, true)

	described, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{VpcIds: []string{aws.ToString(vpcID)}})
	if err != nil {
		t.Fatal(err)
	}

	if got := described.Vpcs[0].InstanceTenancy; got != types.TenancyDedicated {
		t.Errorf("tenancy = %q, want dedicated", got)
	}
}

func TestEC2_SubnetLaunchAddresses(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	// A /28 holds 11 addresses besides the five AWS reserves.
	subnetID := createTestSubnet(t, client, "10.61.0.0/16", "10.61.1.0/28")

	if _, err := client.ModifySubnetAttribute(ctx, &ec2.ModifySubnetAttributeInput{
		SubnetId:            aws.String(subnetID),
		MapPublicIpOnLaunch: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	}); err != nil {
		t.Fatal(err)
	}

	free := func(want int32) {
		t.Helper()

		out, err := client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: []string{subnetID}})
		if err != nil {
			t.Fatal(err)
		}

		subnet := out.Subnets[0]
		if got := aws.ToInt32(subnet.AvailableIpAddressCount); got != want || !aws.ToBool(subnet.MapPublicIpOnLaunch) {
			t.Errorf("free addresses = %d, MapPublicIpOnLaunch = %v, want %d and true",
				got, aws.ToBool(subnet.MapPublicIpOnLaunch), want)
		}
	}
	launch := func(count int32) (*ec2.RunInstancesOutput, error) {
		return client.RunInstances(ctx, &ec2.RunInstancesInput{
			ImageId: aws.String("ami-12345678"), InstanceType: types.InstanceTypeT3Micro,
			SubnetId: aws.String(subnetID), MinCount: aws.Int32(count), MaxCount: aws.Int32(count),
		})
	}

	launched, err := launch(2)
	if err != nil {
		t.Fatal(err)
	}

	first := aws.ToString(launched.Instances[0].InstanceId)
	second := aws.ToString(launched.Instances[1].InstanceId)

	t.Cleanup(func() {
		terminateProtectedInstance(client, first)
		terminateProtectedInstance(client, second)
	})

	free(9)

	// Described alone, the second instance keeps its place in the launch.
	described, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{second}, Filters: []types.Filter{filter("launch-index", "1")},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(described.Reservations) != 1 || aws.ToString(described.Reservations[0].Instances[0].PublicIpAddress) == "" {
		t.Errorf("launch index 1 = %+v, want the second instance with a public IP", described.Reservations)
	}

	// A subnet lies inside its VPC, apart from the other subnets.
	for name, block := range map[string]string{"_outside": "10.62.0.0/24", "_overlap": "10.61.1.0/27"} {
		_, err = client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
			VpcId: described.Reservations[0].Instances[0].VpcId, CidrBlock: aws.String(block),
		})
		golden.New(t).Assert(t.Name()+name, asEC2APIError(t, err))
	}

	// A launch that does not fit leaves nothing behind.
	_, err = launch(10)
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_full", asEC2APIError(t, err))
	free(9)

	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: []string{first, second},
	}); err != nil {
		t.Fatal(err)
	}

	free(11)
}

// ec2APIError is the stable part of an EC2 API error, for golden comparison.
type ec2APIError struct {
	Code    string
	Message string
}

func asEC2APIError(t *testing.T, err error) ec2APIError {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return ec2APIError{Code: apiErr.ErrorCode(), Message: apiErr.ErrorMessage()}
}

func TestEC2_DescribeAvailabilityZones(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	all, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_all", all)

	allZones, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		AllAvailabilityZones: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(allZones.AvailabilityZones) != len(all.AvailabilityZones) {
		t.Errorf("AllAvailabilityZones returned %d zones, want %d", len(allZones.AvailabilityZones), len(all.AvailabilityZones))
	}

	byName, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		ZoneNames: []string{"us-east-1b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_by_name", byName)

	byID, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		ZoneIds: []string{"use1-az3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_by_id", byID)

	byState, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		Filters: []types.Filter{
			{Name: aws.String("state"), Values: []string{"available"}},
			{Name: aws.String("zone-name"), Values: []string{"us-east-1a", "us-east-1c"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_filter_state", byState)

	noMatch, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		Filters: []types.Filter{{Name: aws.String("state"), Values: []string{"impaired"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(noMatch.AvailabilityZones) != 0 {
		t.Errorf("state=impaired returned %d zones, want 0", len(noMatch.AvailabilityZones))
	}

	wildcard, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		Filters: []types.Filter{{Name: aws.String("zone-name"), Values: []string{"eu-*", "us-east-1?"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(wildcard.AvailabilityZones) != len(all.AvailabilityZones) {
		t.Errorf("zone-name wildcard returned %d zones, want %d", len(wildcard.AvailabilityZones), len(all.AvailabilityZones))
	}
}

func TestEC2_DescribeAvailabilityZones_UnknownName(t *testing.T) {
	client := newEC2Client(t)

	_, err := client.DescribeAvailabilityZones(t.Context(), &ec2.DescribeAvailabilityZonesInput{
		ZoneNames: []string{"us-east-1z"},
	})
	golden.New(t).Assert(t.Name(), asEC2APIError(t, err))
}

func TestEC2_DescribeAvailabilityZones_UnknownID(t *testing.T) {
	client := newEC2Client(t)

	_, err := client.DescribeAvailabilityZones(t.Context(), &ec2.DescribeAvailabilityZonesInput{
		ZoneIds: []string{"use1-az9"},
	})
	golden.New(t).Assert(t.Name(), asEC2APIError(t, err))
}

func TestEC2_DescribeAvailabilityZones_UnknownFilter(t *testing.T) {
	client := newEC2Client(t)

	_, err := client.DescribeAvailabilityZones(t.Context(), &ec2.DescribeAvailabilityZonesInput{
		Filters: []types.Filter{{Name: aws.String("bogus"), Values: []string{"x"}}},
	})
	golden.New(t).Assert(t.Name(), asEC2APIError(t, err))
}

func TestEC2_DescribeAvailabilityZones_MatchesSubnet(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	zones, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{})
	if err != nil {
		t.Fatal(err)
	}

	vpcResult, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{CidrBlock: aws.String("10.9.0.0/16")})
	if err != nil {
		t.Fatal(err)
	}

	vpcID := *vpcResult.Vpc.VpcId

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	})

	subnet, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId:     aws.String(vpcID),
		CidrBlock: aws.String("10.9.1.0/24"),
	})
	if err != nil {
		t.Fatal(err)
	}

	subnetID := *subnet.Subnet.SubnetId

	t.Cleanup(func() {
		_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)})
	})

	for _, z := range zones.AvailabilityZones {
		if aws.ToString(z.ZoneName) == aws.ToString(subnet.Subnet.AvailabilityZone) {
			return
		}
	}

	t.Errorf("default subnet zone %q is not among DescribeAvailabilityZones results", aws.ToString(subnet.Subnet.AvailabilityZone))
}

func TestEC2_DescribeRegions(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	enabled, err := client.DescribeRegions(ctx, &ec2.DescribeRegionsInput{})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_enabled", enabled)

	all, err := client.DescribeRegions(ctx, &ec2.DescribeRegionsInput{AllRegions: aws.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_all", all)

	byName, err := client.DescribeRegions(ctx, &ec2.DescribeRegionsInput{
		RegionNames: []string{"us-east-1", "eu-west-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_by_name", byName)

	filtered, err := client.DescribeRegions(ctx, &ec2.DescribeRegionsInput{
		AllRegions: aws.Bool(true),
		Filters: []types.Filter{
			{Name: aws.String("opt-in-status"), Values: []string{"not-opted-in"}},
			{Name: aws.String("region-name"), Values: []string{"af-*", "me-*"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_filter", filtered)

	byEndpoint, err := client.DescribeRegions(ctx, &ec2.DescribeRegionsInput{
		Filters: []types.Filter{{Name: aws.String("endpoint"), Values: []string{"ec2.us-west-2.amazonaws.com"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_filter_endpoint", byEndpoint)
}

func TestEC2_DescribeRegions_UnknownRegion(t *testing.T) {
	client := newEC2Client(t)

	_, err := client.DescribeRegions(t.Context(), &ec2.DescribeRegionsInput{
		RegionNames: []string{"xx-nowhere-1"},
	})
	golden.New(t).Assert(t.Name(), asEC2APIError(t, err))
}

func TestEC2_DescribeImages(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	all, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_all", all)

	// data "aws_ami" with owners = ["amazon"] and a name wildcard.
	amazon, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Owners: []string{"amazon"},
		Filters: []types.Filter{
			{Name: aws.String("name"), Values: []string{"al2023-ami-2023.*-x86_64"}},
			{Name: aws.String("virtualization-type"), Values: []string{"hvm"}},
			{Name: aws.String("root-device-type"), Values: []string{"ebs"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_amazon_al2023", amazon)

	ubuntu, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Owners: []string{"099720109477"},
		Filters: []types.Filter{
			{Name: aws.String("architecture"), Values: []string{"arm64"}},
			{Name: aws.String("name"), Values: []string{"ubuntu/images/hvm-ssd*/ubuntu-*-24.04-arm64-server-????????"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_ubuntu_arm64", ubuntu)

	byID, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		ImageIds: []string{"ami-0a1b2c3d4e5f60003"},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_by_id", byID)

	counts := []struct {
		name  string
		input ec2.DescribeImagesInput
		want  int
	}{
		{"owner alias", ec2.DescribeImagesInput{Owners: []string{"amazon"}}, 3},
		{"owner-alias filter", ec2.DescribeImagesInput{Filters: []types.Filter{{Name: aws.String("owner-alias"), Values: []string{"amazon"}}}}, 3},
		{"owner-id filter", ec2.DescribeImagesInput{Filters: []types.Filter{{Name: aws.String("owner-id"), Values: []string{"099720109477"}}}}, 4},
		{"self owns none", ec2.DescribeImagesInput{Owners: []string{"self"}}, 0},
		{"marketplace has none", ec2.DescribeImagesInput{Owners: []string{"aws-marketplace"}}, 0},
		{"executable by all", ec2.DescribeImagesInput{ExecutableUsers: []string{"all"}}, len(all.Images)},
		{"state available", ec2.DescribeImagesInput{Filters: []types.Filter{{Name: aws.String("state"), Values: []string{"available"}}}}, len(all.Images)},
		{"state pending", ec2.DescribeImagesInput{Filters: []types.Filter{{Name: aws.String("state"), Values: []string{"pending"}}}}, 0},
		{"image-id OR", ec2.DescribeImagesInput{Filters: []types.Filter{{Name: aws.String("image-id"), Values: []string{"ami-0a1b2c3d4e5f60001", "ami-0a1b2c3d4e5f60002"}}}}, 2},
		{"tag filter matches nothing", ec2.DescribeImagesInput{Filters: []types.Filter{{Name: aws.String("tag:Env"), Values: []string{"prod"}}}}, 0},
		{"filters are ANDed", ec2.DescribeImagesInput{Filters: []types.Filter{
			{Name: aws.String("architecture"), Values: []string{"x86_64"}},
			{Name: aws.String("owner-alias"), Values: []string{"amazon"}},
		}}, 2},
	}
	for _, tc := range counts {
		got, err := client.DescribeImages(ctx, &tc.input)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if len(got.Images) != tc.want {
			t.Errorf("%s: got %d images, want %d", tc.name, len(got.Images), tc.want)
		}
	}
}

func TestEC2_DescribeImages_Pagination(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	var (
		ids   []string
		token *string
		pages int
	)

	for {
		out, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{MaxResults: aws.Int32(3), NextToken: token})
		if err != nil {
			t.Fatal(err)
		}

		pages++

		for _, img := range out.Images {
			ids = append(ids, aws.ToString(img.ImageId))
		}

		if out.NextToken == nil {
			break
		}

		token = out.NextToken
	}

	if pages != 3 || len(ids) != 7 {
		t.Errorf("got %d pages and %d images, want 3 pages and 7 images", pages, len(ids))
	}

	if !sort.StringsAreSorted(ids) {
		t.Errorf("images are not paged in image ID order: %v", ids)
	}
}

func TestEC2_DescribeImages_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	_, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{ImageIds: []string{"not-an-ami"}})
	golden.New(t).Assert(t.Name()+"_malformed_id", asEC2APIError(t, err))

	_, err = client.DescribeImages(ctx, &ec2.DescribeImagesInput{ImageIds: []string{"ami-0123456789abcdef0"}})
	golden.New(t).Assert(t.Name()+"_unknown_id", asEC2APIError(t, err))

	_, err = client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		ImageIds: []string{"ami-0a1b2c3d4e5f60001", "ami-0123456789abcdef0", "ami-0123456789abcdef1"},
	})
	golden.New(t).Assert(t.Name()+"_unknown_ids", asEC2APIError(t, err))

	_, err = client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Filters: []types.Filter{{Name: aws.String("bogus"), Values: []string{"x"}}},
	})
	golden.New(t).Assert(t.Name()+"_unknown_filter", asEC2APIError(t, err))

	_, err = client.DescribeImages(ctx, &ec2.DescribeImagesInput{Owners: []string{"someone"}})
	golden.New(t).Assert(t.Name()+"_malformed_owner", asEC2APIError(t, err))

	_, err = client.DescribeImages(ctx, &ec2.DescribeImagesInput{ExecutableUsers: []string{"someone"}})
	golden.New(t).Assert(t.Name()+"_malformed_executable_user", asEC2APIError(t, err))

	_, err = client.DescribeImages(ctx, &ec2.DescribeImagesInput{NextToken: aws.String("!!not-a-token!!")})
	golden.New(t).Assert(t.Name()+"_bad_token", asEC2APIError(t, err))
}

// newTestSecurityGroup creates a security group that is deleted when the test
// ends and returns its ID.
func newTestSecurityGroup(t *testing.T, client *ec2.Client, name string) string {
	t.Helper()

	out, err := client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(name),
		Description: aws.String(name),
	})
	if err != nil {
		t.Fatalf("failed to create security group %s: %v", name, err)
	}

	id := aws.ToString(out.GroupId)

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(id)})
	})

	return id
}

// sortSecurityGroupRules orders rules by their content. Rule IDs are random,
// so the order DescribeSecurityGroupRules reports them in is not stable
// enough for a golden file.
func sortSecurityGroupRules(rules []types.SecurityGroupRule) {
	key := func(r types.SecurityGroupRule) string {
		return fmt.Sprintf("%t|%s|%d|%s|%s|%s",
			aws.ToBool(r.IsEgress), aws.ToString(r.IpProtocol), aws.ToInt32(r.FromPort),
			aws.ToString(r.CidrIpv4), aws.ToString(r.CidrIpv6), aws.ToString(r.Description))
	}

	sort.Slice(rules, func(i, j int) bool { return key(rules[i]) < key(rules[j]) })
}

func ruleIDs(rules []types.SecurityGroupRule) []string {
	ids := make([]string, 0, len(rules))
	for _, r := range rules {
		ids = append(ids, aws.ToString(r.SecurityGroupRuleId))
	}

	sort.Strings(ids)

	return ids
}

// revokeDefaultEgress revokes the allow-all egress rule AWS adds to every new
// security group, the way Terraform's aws_security_group does, so a test can
// count the rules it authorizes itself.
func revokeDefaultEgress(t *testing.T, client *ec2.Client, group string) {
	t.Helper()

	out, err := client.RevokeSecurityGroupEgress(t.Context(), &ec2.RevokeSecurityGroupEgressInput{
		GroupId: aws.String(group),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("-1"),
			IpRanges:   []types.IpRange{{CidrIp: aws.String("0.0.0.0/0")}},
		}},
	})
	if err != nil {
		t.Fatalf("failed to revoke the default egress rule of %s: %v", group, err)
	}

	if len(out.RevokedSecurityGroupRules) != 1 {
		t.Fatalf("revoking the default egress rule of %s revoked %d rules, want 1", group, len(out.RevokedSecurityGroupRules))
	}
}

// TestEC2_SecurityGroupRules_DefaultEgress checks that a new security group
// carries the allow-all egress rule in both views, and that revoking it by its
// properties removes it.
func TestEC2_SecurityGroupRules_DefaultEgress(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	group := newTestSecurityGroup(t, client, "kumo-test-sgr-default-egress")
	ignore := golden.WithIgnoreFields("SecurityGroupRuleId", "SecurityGroupRuleArn", "GroupId", "ResultMetadata")

	rules, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("group-id"), Values: []string{group}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(rules.SecurityGroupRules) != 1 || !strings.HasPrefix(aws.ToString(rules.SecurityGroupRules[0].SecurityGroupRuleId), "sgr-") {
		t.Fatalf("a new group has rules %v, want only the default egress rule", ruleIDs(rules.SecurityGroupRules))
	}
	golden.New(t, ignore).Assert(t.Name()+"_describe_rules", rules)

	groups, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{group}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("GroupId", "ResultMetadata")).Assert(t.Name()+"_describe_group", groups)

	revoked, err := client.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
		GroupId: aws.String(group),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("-1"),
			IpRanges:   []types.IpRange{{CidrIp: aws.String("0.0.0.0/0")}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(revoked.RevokedSecurityGroupRules) != 1 ||
		aws.ToString(revoked.RevokedSecurityGroupRules[0].SecurityGroupRuleId) != aws.ToString(rules.SecurityGroupRules[0].SecurityGroupRuleId) {
		t.Errorf("revoked %+v, want the default rule %s", revoked.RevokedSecurityGroupRules, ruleIDs(rules.SecurityGroupRules))
	}
	golden.New(t, ignore).Assert(t.Name()+"_revoke", revoked)
}

func TestEC2_SecurityGroupRules(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	// db comes first so that the cleanup deletes web, whose rules name db,
	// before it.
	db := newTestSecurityGroup(t, client, "kumo-test-sgr-db")
	web := newTestSecurityGroup(t, client, "kumo-test-sgr-web")

	// The "-1 0.0.0.0/0" egress rule authorized below is the default rule.
	revokeDefaultEgress(t, client, web)

	ignore := golden.WithIgnoreFields("SecurityGroupRuleId", "SecurityGroupRuleArn", "GroupId", "ResultMetadata")

	ingress, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(web),
		IpPermissions: []types.IpPermission{
			{
				IpProtocol: aws.String("tcp"),
				FromPort:   aws.Int32(443),
				ToPort:     aws.Int32(443),
				IpRanges:   []types.IpRange{{CidrIp: aws.String("10.1.2.3/8"), Description: aws.String("HTTPS from private")}},
				Ipv6Ranges: []types.Ipv6Range{{CidrIpv6: aws.String("2001:db8::/32"), Description: aws.String("HTTPS over IPv6")}},
			},
			{
				IpProtocol:       aws.String("tcp"),
				FromPort:         aws.Int32(5432),
				ToPort:           aws.Int32(5432),
				UserIdGroupPairs: []types.UserIdGroupPair{{GroupId: aws.String(db), Description: aws.String("PostgreSQL from db")}},
			},
		},
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeSecurityGroupRule,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("kumo-test-sgr")}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(ingress.SecurityGroupRules) != 3 {
		t.Fatalf("authorize returned %d rules, want one per source (3)", len(ingress.SecurityGroupRules))
	}

	for _, r := range ingress.SecurityGroupRules {
		if !strings.HasPrefix(aws.ToString(r.SecurityGroupRuleId), "sgr-") {
			t.Errorf("rule ID %q does not start with sgr-", aws.ToString(r.SecurityGroupRuleId))
		}

		if !strings.HasSuffix(aws.ToString(r.SecurityGroupRuleArn), ":security-group-rule/"+aws.ToString(r.SecurityGroupRuleId)) {
			t.Errorf("rule ARN %q does not name the rule", aws.ToString(r.SecurityGroupRuleArn))
		}

		if aws.ToString(r.GroupId) != web {
			t.Errorf("rule group %q, want %q", aws.ToString(r.GroupId), web)
		}
	}

	if got := aws.ToString(ingress.SecurityGroupRules[2].ReferencedGroupInfo.GroupId); got != db {
		t.Errorf("referenced group %q, want %q", got, db)
	}

	golden.New(t, ignore).Assert(t.Name()+"_authorize_ingress", ingress)

	egress, err := client.AuthorizeSecurityGroupEgress(ctx, &ec2.AuthorizeSecurityGroupEgressInput{
		GroupId: aws.String(web),
		IpPermissions: []types.IpPermission{
			{
				IpProtocol: aws.String("udp"),
				FromPort:   aws.Int32(53),
				ToPort:     aws.Int32(53),
				IpRanges:   []types.IpRange{{CidrIp: aws.String("10.0.0.0/16")}},
			},
			{
				// Terraform states ports 0 for all protocols.
				IpProtocol: aws.String("-1"),
				FromPort:   aws.Int32(0),
				ToPort:     aws.Int32(0),
				IpRanges:   []types.IpRange{{CidrIp: aws.String("0.0.0.0/0"), Description: aws.String("everything")}},
			},
			{
				IpProtocol:    aws.String("tcp"),
				FromPort:      aws.Int32(443),
				ToPort:        aws.Int32(443),
				PrefixListIds: []types.PrefixListId{{PrefixListId: aws.String("pl-63a5400a")}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, ignore).Assert(t.Name()+"_authorize_egress", egress)

	byGroup, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("group-id"), Values: []string{web}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(byGroup.SecurityGroupRules) != 6 {
		t.Fatalf("group-id filter returned %d rules, want 6", len(byGroup.SecurityGroupRules))
	}

	// Rule IDs are stable: the same rules come back under the same IDs.
	again, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("group-id"), Values: []string{web}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := strings.Join(ruleIDs(again.SecurityGroupRules), ","), strings.Join(ruleIDs(byGroup.SecurityGroupRules), ","); got != want {
		t.Errorf("rule IDs changed between calls: %s != %s", got, want)
	}

	var authorized []types.SecurityGroupRule

	authorized = append(authorized, ingress.SecurityGroupRules...)
	authorized = append(authorized, egress.SecurityGroupRules...)

	if got, want := strings.Join(ruleIDs(authorized), ","), strings.Join(ruleIDs(byGroup.SecurityGroupRules), ","); got != want {
		t.Errorf("described rule IDs %s != authorized rule IDs %s", got, want)
	}

	sortSecurityGroupRules(byGroup.SecurityGroupRules)
	golden.New(t, ignore).Assert(t.Name()+"_describe_by_group", byGroup)

	// The rule view and the group view agree.
	groups, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{web}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("GroupId", "ResultMetadata")).Assert(t.Name()+"_describe_group", groups)

	ingressIDs := ruleIDs(ingress.SecurityGroupRules)

	byID, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{SecurityGroupRuleIds: ingressIDs[:2]})
	if err != nil {
		t.Fatal(err)
	}

	if got := ruleIDs(byID.SecurityGroupRules); strings.Join(got, ",") != strings.Join(ingressIDs[:2], ",") {
		t.Errorf("SecurityGroupRuleIds returned %v, want %v", got, ingressIDs[:2])
	}

	byTag, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{
			{Name: aws.String("tag:Name"), Values: []string{"kumo-test-sgr"}},
			{Name: aws.String("group-id"), Values: []string{web}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(ruleIDs(byTag.SecurityGroupRules), ","); got != strings.Join(ingressIDs, ",") {
		t.Errorf("tag:Name filter returned %s, want the three ingress rules %s", got, strings.Join(ingressIDs, ","))
	}

	// Tags added later are visible through the rule and through DescribeTags.
	egressID := aws.ToString(egress.SecurityGroupRules[0].SecurityGroupRuleId)

	if _, err := client.CreateTags(ctx, &ec2.CreateTagsInput{
		Resources: []string{egressID},
		Tags:      []types.Tag{{Key: aws.String("Tier"), Value: aws.String("dns")}},
	}); err != nil {
		t.Fatal(err)
	}

	tagged, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("tag:Tier"), Values: []string{"dns"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(tagged.SecurityGroupRules) != 1 || aws.ToString(tagged.SecurityGroupRules[0].SecurityGroupRuleId) != egressID {
		t.Errorf("tag:Tier filter returned %v, want only %s", ruleIDs(tagged.SecurityGroupRules), egressID)
	}

	tags, err := client.DescribeTags(ctx, &ec2.DescribeTagsInput{
		Filters: []types.Filter{{Name: aws.String("resource-id"), Values: []string{egressID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(tags.Tags) != 1 || tags.Tags[0].ResourceType != types.ResourceTypeSecurityGroupRule {
		t.Errorf("DescribeTags returned %+v, want one security-group-rule tag", tags.Tags)
	}

	// Revoke by rule ID, which is how aws_vpc_security_group_ingress_rule
	// deletes a rule.
	v6ID := aws.ToString(ingress.SecurityGroupRules[1].SecurityGroupRuleId)

	revoked, err := client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId:              aws.String(web),
		SecurityGroupRuleIds: []string{v6ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, ignore).Assert(t.Name()+"_revoke_by_id", revoked)

	// Revoke by properties.
	revokedByProps, err := client.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
		GroupId: aws.String(web),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("udp"),
			FromPort:   aws.Int32(53),
			ToPort:     aws.Int32(53),
			IpRanges:   []types.IpRange{{CidrIp: aws.String("10.0.0.0/16")}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, ignore).Assert(t.Name()+"_revoke_by_properties", revokedByProps)

	left, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("group-id"), Values: []string{web}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(left.SecurityGroupRules) != 4 {
		t.Errorf("%d rules left after two revokes, want 4", len(left.SecurityGroupRules))
	}

	// A rule is gone for good once revoked.
	_, err = client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{SecurityGroupRuleIds: []string{v6ID}})
	if apiErr := asEC2APIError(t, err); apiErr.Code != "InvalidSecurityGroupRuleId.NotFound" {
		t.Errorf("describing a revoked rule returned %v", apiErr)
	}
}

func TestEC2_SecurityGroupRules_Pagination(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	group := newTestSecurityGroup(t, client, "kumo-test-sgr-pages")

	for port := range int32(7) {
		_, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
			GroupId: aws.String(group),
			IpPermissions: []types.IpPermission{{
				IpProtocol: aws.String("tcp"),
				FromPort:   aws.Int32(8000 + port),
				ToPort:     aws.Int32(8000 + port),
				IpRanges:   []types.IpRange{{CidrIp: aws.String("10.9.0.0/16")}},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	paginator := ec2.NewDescribeSecurityGroupRulesPaginator(client, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("group-id"), Values: []string{group}}},
	}, func(o *ec2.DescribeSecurityGroupRulesPaginatorOptions) { o.Limit = 5 })

	var sizes []int

	seen := make(map[string]bool)

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}

		sizes = append(sizes, len(page.SecurityGroupRules))

		for _, id := range ruleIDs(page.SecurityGroupRules) {
			if seen[id] {
				t.Errorf("rule %s returned on two pages", id)
			}

			seen[id] = true
		}
	}

	// The 7 authorized rules and the default egress rule.
	if fmt.Sprint(sizes) != "[5 3]" || len(seen) != 8 {
		t.Errorf("page sizes %v and %d rules, want [5 3] and 8", sizes, len(seen))
	}
}

func TestEC2_SecurityGroupRules_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	group := newTestSecurityGroup(t, client, "kumo-test-sgr-errors")
	other := newTestSecurityGroup(t, client, "kumo-test-sgr-errors-other")

	permission := []types.IpPermission{{
		IpProtocol: aws.String("tcp"),
		FromPort:   aws.Int32(22),
		ToPort:     aws.Int32(22),
		IpRanges:   []types.IpRange{{CidrIp: aws.String("192.168.0.0/16")}},
	}}

	out, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(group), IpPermissions: permission,
	})
	if err != nil {
		t.Fatal(err)
	}

	// The same rule, written with host bits that canonicalize to the stored CIDR.
	_, err = client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(group),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("tcp"),
			FromPort:   aws.Int32(22),
			ToPort:     aws.Int32(22),
			IpRanges:   []types.IpRange{{CidrIp: aws.String("192.168.7.9/16")}},
		}},
	})
	golden.New(t).Assert(t.Name()+"_duplicate", asEC2APIError(t, err))

	_, err = client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String("sg-0123456789abcdef0"), IpPermissions: permission,
	})
	golden.New(t).Assert(t.Name()+"_unknown_group", asEC2APIError(t, err))

	_, err = client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(group),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("tcp"),
			FromPort:   aws.Int32(22),
			ToPort:     aws.Int32(22),
			IpRanges:   []types.IpRange{{CidrIp: aws.String("10.0.0.0/33")}},
		}},
	})
	golden.New(t).Assert(t.Name()+"_malformed_cidr", asEC2APIError(t, err))

	_, err = client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(group),
		IpPermissions: []types.IpPermission{{
			IpProtocol:       aws.String("tcp"),
			FromPort:         aws.Int32(22),
			ToPort:           aws.Int32(22),
			UserIdGroupPairs: []types.UserIdGroupPair{{GroupId: aws.String("sg-0123456789abcdef0")}},
		}},
	})
	golden.New(t).Assert(t.Name()+"_unknown_referenced_group", asEC2APIError(t, err))

	_, err = client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		SecurityGroupRuleIds: []string{"sgr-0123456789abcdef0"},
	})
	golden.New(t).Assert(t.Name()+"_describe_unknown_rule", asEC2APIError(t, err))

	_, err = client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("bogus"), Values: []string{"x"}}},
	})
	golden.New(t).Assert(t.Name()+"_unknown_filter", asEC2APIError(t, err))

	_, err = client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{MaxResults: aws.Int32(2)})
	golden.New(t).Assert(t.Name()+"_max_results_below_minimum", asEC2APIError(t, err))

	_, err = client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId:              aws.String(group),
		SecurityGroupRuleIds: []string{"sgr-0123456789abcdef0"},
	})
	golden.New(t).Assert(t.Name()+"_revoke_unknown_rule", asEC2APIError(t, err))

	// A rule of another group cannot be revoked through this one.
	_, err = client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId:              aws.String(other),
		SecurityGroupRuleIds: []string{aws.ToString(out.SecurityGroupRules[0].SecurityGroupRuleId)},
	})
	if apiErr := asEC2APIError(t, err); apiErr.Code != "InvalidSecurityGroupRuleId.NotFound" {
		t.Errorf("revoking another group's rule returned %v", apiErr)
	}

	// A rule of the other direction cannot be revoked through this one either.
	_, err = client.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
		GroupId:              aws.String(group),
		SecurityGroupRuleIds: []string{aws.ToString(out.SecurityGroupRules[0].SecurityGroupRuleId)},
	})
	if apiErr := asEC2APIError(t, err); apiErr.Code != "InvalidSecurityGroupRuleId.NotFound" {
		t.Errorf("revoking an ingress rule as egress returned %v", apiErr)
	}

	_, err = client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId:              aws.String(group),
		SecurityGroupRuleIds: []string{aws.ToString(out.SecurityGroupRules[0].SecurityGroupRuleId)},
		IpPermissions:        permission,
	})
	golden.New(t).Assert(t.Name()+"_revoke_ids_and_permissions", asEC2APIError(t, err))
}

// TestEC2_SecurityGroupRules_RevokeUnmatched checks what a revoke by properties
// does with a rule the group does not hold: it fails and revokes nothing in a
// non-default VPC, and succeeds in the default VPC, where it lists the rule as
// unknown.
func TestEC2_SecurityGroupRules_RevokeUnmatched(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	vpc, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{CidrBlock: aws.String("10.7.0.0/16")})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: vpc.Vpc.VpcId})
	})

	group, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String("kumo-test-sgr-unmatched-vpc"),
		Description: aws.String("kumo-test-sgr-unmatched-vpc"),
		VpcId:       vpc.Vpc.VpcId,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: group.GroupId})
	})

	inVPC := aws.ToString(group.GroupId)
	inDefault := newTestSecurityGroup(t, client, "kumo-test-sgr-unmatched-default")

	held := types.IpPermission{
		IpProtocol: aws.String("tcp"), FromPort: aws.Int32(22), ToPort: aws.Int32(22),
		IpRanges: []types.IpRange{{CidrIp: aws.String("10.0.0.0/8")}},
	}
	missing := types.IpPermission{
		IpProtocol: aws.String("tcp"), FromPort: aws.Int32(80), ToPort: aws.Int32(80),
		IpRanges: []types.IpRange{{CidrIp: aws.String("192.168.0.0/16")}},
	}

	for _, id := range []string{inVPC, inDefault} {
		if _, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
			GroupId: aws.String(id), IpPermissions: []types.IpPermission{held},
		}); err != nil {
			t.Fatal(err)
		}
	}

	_, err = client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId: aws.String(inVPC), IpPermissions: []types.IpPermission{held, missing},
	})
	golden.New(t).Assert(t.Name()+"_ingress_non_default_vpc", asEC2APIError(t, err))

	_, err = client.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
		GroupId: aws.String(inVPC), IpPermissions: []types.IpPermission{missing},
	})
	golden.New(t).Assert(t.Name()+"_egress_non_default_vpc", asEC2APIError(t, err))

	// The failed revoke removed the rule that did match.
	rules, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("group-id"), Values: []string{inVPC}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(rules.SecurityGroupRules) != 2 {
		t.Errorf("%d rules left after the failed revoke, want the ingress rule and the default egress rule", len(rules.SecurityGroupRules))
	}

	ignore := golden.WithIgnoreFields("SecurityGroupRuleId", "GroupId", "ResultMetadata")

	ingress, err := client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId: aws.String(inDefault), IpPermissions: []types.IpPermission{held, missing},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, ignore).Assert(t.Name()+"_ingress_default_vpc", ingress)

	egress, err := client.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
		GroupId: aws.String(inDefault), IpPermissions: []types.IpPermission{missing},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, ignore).Assert(t.Name()+"_egress_default_vpc", egress)
}

func TestEC2_SecurityGroupRules_PortErrors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	group := newTestSecurityGroup(t, client, "kumo-test-sgr-ports")
	cidr := []types.IpRange{{CidrIp: aws.String("10.8.0.0/16")}}

	tests := []struct {
		name     string
		protocol string
		from, to *int32
	}{
		{name: "tcp_without_ports", protocol: "tcp"},
		{name: "tcp_without_to_port", protocol: "tcp", from: aws.Int32(22)},
		{name: "icmp_without_ports", protocol: "icmp"},
		{name: "icmpv6_with_one_end", protocol: "icmpv6", from: aws.Int32(128)},
		{name: "from_above_to", protocol: "tcp", from: aws.Int32(443), to: aws.Int32(80)},
		{name: "port_above_65535", protocol: "tcp", from: aws.Int32(1), to: aws.Int32(65536)},
		{name: "port_below_minus_one", protocol: "udp", from: aws.Int32(-2), to: aws.Int32(10)},
		{name: "only_from_is_all_ports", protocol: "tcp", from: aws.Int32(-1), to: aws.Int32(80)},
		{name: "icmp_type_above_255", protocol: "icmp", from: aws.Int32(256), to: aws.Int32(0)},
		{name: "icmp_all_types_needs_all_codes", protocol: "icmp", from: aws.Int32(-1), to: aws.Int32(0)},
		{name: "unknown_protocol", protocol: "bogus", from: aws.Int32(1), to: aws.Int32(2)},
	}

	for _, tc := range tests {
		_, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
			GroupId: aws.String(group),
			IpPermissions: []types.IpPermission{{
				IpProtocol: aws.String(tc.protocol), FromPort: tc.from, ToPort: tc.to, IpRanges: cidr,
			}},
		})
		golden.New(t).Assert(t.Name()+"_"+tc.name, asEC2APIError(t, err))
	}

	// The flat members take the same validation.
	_, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(group), IpProtocol: aws.String("tcp"), CidrIp: aws.String("10.8.0.0/16"),
	})
	golden.New(t).Assert(t.Name()+"_flat_without_ports", asEC2APIError(t, err))

	// Revoking names the same properties, so it is validated the same way.
	_, err = client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId: aws.String(group),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("tcp"), FromPort: aws.Int32(443), ToPort: aws.Int32(80), IpRanges: cidr,
		}},
	})
	golden.New(t).Assert(t.Name()+"_revoke_from_above_to", asEC2APIError(t, err))

	// None of the rejected requests stored a rule.
	rules, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{{Name: aws.String("group-id"), Values: []string{group}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Only the default egress rule is there.
	if len(rules.SecurityGroupRules) != 1 || !aws.ToBool(rules.SecurityGroupRules[0].IsEgress) {
		t.Errorf("rules %v stored by rejected requests", ruleIDs(rules.SecurityGroupRules))
	}
}

func TestEC2_SecurityGroupRules_PortRanges(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	group := newTestSecurityGroup(t, client, "kumo-test-sgr-port-ranges")
	cidr := []types.IpRange{{CidrIp: aws.String("10.8.0.0/16")}}

	out, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(group),
		IpPermissions: []types.IpPermission{
			{IpProtocol: aws.String("icmp"), FromPort: aws.Int32(-1), ToPort: aws.Int32(-1), IpRanges: cidr},
			{IpProtocol: aws.String("icmp"), FromPort: aws.Int32(8), ToPort: aws.Int32(0), IpRanges: cidr},
			{IpProtocol: aws.String("icmpv6"), Ipv6Ranges: []types.Ipv6Range{{CidrIpv6: aws.String("2001:db8::/32")}}},
			{IpProtocol: aws.String("tcp"), FromPort: aws.Int32(-1), ToPort: aws.Int32(-1), IpRanges: cidr},
			{IpProtocol: aws.String("udp"), FromPort: aws.Int32(0), ToPort: aws.Int32(65535), IpRanges: cidr},
			{IpProtocol: aws.String("47"), IpRanges: cidr},
			// The number of TCP names TCP.
			{IpProtocol: aws.String("6"), FromPort: aws.Int32(25), ToPort: aws.Int32(25), IpRanges: cidr},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("SecurityGroupRuleId", "SecurityGroupRuleArn", "GroupId", "ResultMetadata")).Assert(t.Name()+"_authorize", out)

	// The flat members (what aws ec2 authorize-security-group-ingress --protocol
	// --port --cidr sends) describe one rule.
	flat, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(group), IpProtocol: aws.String("tcp"), FromPort: aws.Int32(22), ToPort: aws.Int32(22), CidrIp: aws.String("10.9.0.0/16"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("SecurityGroupRuleId", "SecurityGroupRuleArn", "GroupId", "ResultMetadata")).Assert(t.Name()+"_authorize_flat", flat)

	// The group view omits the ports of rules that have none to report.
	groups, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{group}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("GroupId", "ResultMetadata")).Assert(t.Name()+"_describe_group", groups)
}
