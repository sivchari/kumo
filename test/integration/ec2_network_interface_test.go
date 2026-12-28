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

// networkInterfaceIgnore lists the dynamic fields of the network interface responses.
var networkInterfaceIgnore = []string{
	"NetworkInterfaceId", "SubnetId", "VpcId", "OwnerId", "MacAddress", "GroupId",
	"AllocationId", "AssociationId", "PublicIp", "ResultMetadata",
}

// createTestSubnet creates a VPC with one subnet and removes both on cleanup.
func createTestSubnet(t *testing.T, client *ec2.Client, vpcCIDR, subnetCIDR string) string {
	t.Helper()

	vpc, err := client.CreateVpc(t.Context(), &ec2.CreateVpcInput{CidrBlock: aws.String(vpcCIDR)})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: vpc.Vpc.VpcId})
	})

	subnet, err := client.CreateSubnet(t.Context(), &ec2.CreateSubnetInput{
		VpcId:     vpc.Vpc.VpcId,
		CidrBlock: aws.String(subnetCIDR),
	})
	if err != nil {
		t.Fatalf("failed to create subnet: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: subnet.Subnet.SubnetId})
	})

	return *subnet.Subnet.SubnetId
}

func TestEC2_NetworkInterface_CreateDescribeDelete(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	subnetID := createTestSubnet(t, client, "10.31.0.0/16", "10.31.1.0/24")

	created, err := client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{
		SubnetId:    aws.String(subnetID),
		Description: aws.String("tf-eni-primary"),
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeNetworkInterface,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("tf-eni-primary")}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	eniID := *created.NetworkInterface.NetworkInterfaceId

	t.Cleanup(func() {
		_, _ = client.DeleteNetworkInterface(context.Background(), &ec2.DeleteNetworkInterfaceInput{
			NetworkInterfaceId: aws.String(eniID),
		})
	})
	golden.New(t, golden.WithIgnoreFields(networkInterfaceIgnore...)).Assert(t.Name()+"_create", created)

	second, err := client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{
		SubnetId:         aws.String(subnetID),
		PrivateIpAddress: aws.String("10.31.1.77"),
	})
	if err != nil {
		t.Fatal(err)
	}

	secondID := *second.NetworkInterface.NetworkInterfaceId

	t.Cleanup(func() {
		_, _ = client.DeleteNetworkInterface(context.Background(), &ec2.DeleteNetworkInterfaceInput{
			NetworkInterfaceId: aws.String(secondID),
		})
	})

	desc, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		Filters: []types.Filter{
			{Name: aws.String("subnet-id"), Values: []string{subnetID}},
			{Name: aws.String("tag:Name"), Values: []string{"tf-eni-primary"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(networkInterfaceIgnore...)).Assert(t.Name()+"_describe_filtered", desc)

	bySubnet, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		Filters: []types.Filter{{Name: aws.String("subnet-id"), Values: []string{subnetID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(bySubnet.NetworkInterfaces) != 2 {
		t.Errorf("subnet-id filter selected %d interfaces, want 2", len(bySubnet.NetworkInterfaces))
	}

	byIP, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		NetworkInterfaceIds: []string{secondID},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(byIP.NetworkInterfaces[0].PrivateIpAddress); got != "10.31.1.77" {
		t.Errorf("PrivateIpAddress = %q, want the requested 10.31.1.77", got)
	}

	// A subnet with interfaces cannot be deleted.
	_, err = client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_delete_subnet_with_interface", asEC2APIError(t, err))

	if _, err := client.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{
		NetworkInterfaceId: aws.String(eniID),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{NetworkInterfaceIds: []string{eniID}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_describe_deleted", asEC2APIError(t, err))
}

func TestEC2_NetworkInterface_AssociateAddress(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	subnetID := createTestSubnet(t, client, "10.32.0.0/16", "10.32.1.0/24")
	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{})

	eni, err := client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{SubnetId: aws.String(subnetID)})
	if err != nil {
		t.Fatal(err)
	}

	eniID := *eni.NetworkInterface.NetworkInterfaceId

	t.Cleanup(func() {
		ctx := context.Background()

		desc, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
		if err == nil && len(desc.Addresses) == 1 && desc.Addresses[0].AssociationId != nil {
			_, _ = client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{AssociationId: desc.Addresses[0].AssociationId})
		}

		_, _ = client.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: aws.String(eniID)})
	})

	assoc, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId:       alloc.AllocationId,
		NetworkInterfaceId: aws.String(eniID),
	})
	if err != nil {
		t.Fatal(err)
	}

	addr, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{
		Filters: []types.Filter{{Name: aws.String("network-interface-id"), Values: []string{eniID}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(addressIgnore...)).Assert(t.Name()+"_describe_address", addr)

	desc, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		NetworkInterfaceIds: []string{eniID},
	})
	if err != nil {
		t.Fatal(err)
	}

	assocInfo := desc.NetworkInterfaces[0].Association
	if assocInfo == nil || *assocInfo.AssociationId != *assoc.AssociationId || *assocInfo.PublicIp != *alloc.PublicIp {
		t.Fatalf("interface association = %+v, want %s on %s", assocInfo, *assoc.AssociationId, *alloc.PublicIp)
	}
	golden.New(t, golden.WithIgnoreFields(networkInterfaceIgnore...)).Assert(t.Name()+"_describe_interface", desc)

	// Deleting the interface disassociates the address but keeps it allocated.
	if _, err := client.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{
		NetworkInterfaceId: aws.String(eniID),
	}); err != nil {
		t.Fatal(err)
	}

	after, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	if err != nil {
		t.Fatal(err)
	}

	if a := after.Addresses[0]; a.AssociationId != nil || a.NetworkInterfaceId != nil {
		t.Errorf("address still associated with %s after its interface was deleted", aws.ToString(a.NetworkInterfaceId))
	}
}

func TestEC2_NetworkInterface_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	subnetID := createTestSubnet(t, client, "10.33.0.0/16", "10.33.1.0/24")

	_, err := client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{SubnetId: aws.String("subnet-00000000000000000")})
	golden.New(t).Assert(t.Name()+"_create_unknown_subnet", asEC2APIError(t, err))

	_, err = client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{
		SubnetId:         aws.String(subnetID),
		PrivateIpAddress: aws.String("10.99.0.5"),
	})
	golden.New(t).Assert(t.Name()+"_create_ip_outside_subnet", asEC2APIError(t, err))

	_, err = client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{
		SubnetId:         aws.String(subnetID),
		PrivateIpAddress: aws.String("10.33.1.1"),
	})
	golden.New(t).Assert(t.Name()+"_create_reserved_ip", asEC2APIError(t, err))

	_, err = client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{
		SubnetId: aws.String(subnetID),
		Groups:   []string{"sg-00000000000000000"},
	})
	golden.New(t).Assert(t.Name()+"_create_unknown_group", asEC2APIError(t, err))

	foreign := aws.ToString(defaultSecurityGroup(t, client, newTestVpc(t, client, "10.175.0.0/16")).GroupId)
	_, err = client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{
		SubnetId: aws.String(subnetID),
		Groups:   []string{foreign},
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_create_group_of_another_vpc", asEC2APIError(t, err))

	_, err = client.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: aws.String("eni-00000000000000000")})
	golden.New(t).Assert(t.Name()+"_delete_unknown", asEC2APIError(t, err))

	_, err = client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		Filters: []types.Filter{{Name: aws.String("no-such-filter"), Values: []string{"x"}}},
	})
	golden.New(t).Assert(t.Name()+"_describe_unknown_filter", asEC2APIError(t, err))
}
