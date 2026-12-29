//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// A public NAT gateway takes an Elastic IP address that exists.
func TestEC2_CreateNatGateway_UnknownAllocation(t *testing.T) {
	client := newEC2Client(t)
	subnetID := createTestSubnet(t, client, "10.35.0.0/16", "10.35.1.0/24")

	_, err := client.CreateNatGateway(t.Context(), &ec2.CreateNatGatewayInput{
		SubnetId: aws.String(subnetID), AllocationId: aws.String("eipalloc-0123456789abcdef0"),
	})
	golden.New(t).Assert(t.Name()+"_error", asEC2APIError(t, err))
}

func TestEC2_DeleteNatGateway(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	subnetID := createTestSubnet(t, client, "10.34.0.0/16", "10.34.1.0/24")
	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{})

	nat, err := client.CreateNatGateway(ctx, &ec2.CreateNatGatewayInput{
		SubnetId:         aws.String(subnetID),
		AllocationId:     alloc.AllocationId,
		PrivateIpAddress: aws.String("10.34.1.20"),
	})
	if err != nil {
		t.Fatal(err)
	}

	natID := *nat.NatGateway.NatGatewayId

	// The gateway holds the address through its network interface.
	held := nat.NatGateway.NatGatewayAddresses[0]

	bound, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(held.PublicIp) != *alloc.PublicIp || aws.ToString(held.PrivateIp) != "10.34.1.20" ||
		aws.ToString(held.NetworkInterfaceId) == "" ||
		aws.ToString(bound.Addresses[0].NetworkInterfaceId) != aws.ToString(held.NetworkInterfaceId) {
		t.Errorf("gateway address = %+v, address = %+v, want %s and 10.34.1.20 on one interface",
			held, bound.Addresses[0], *alloc.PublicIp)
	}

	// A public NAT gateway holds its Elastic IP address.
	_, err = client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_release_in_use", asEC2APIError(t, err))

	_, err = client.CreateNatGateway(ctx, &ec2.CreateNatGatewayInput{
		SubnetId:     aws.String(subnetID),
		AllocationId: alloc.AllocationId,
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_create_with_used_address", asEC2APIError(t, err))

	deleted, err := client.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(natID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("NatGatewayId", "ResultMetadata")).Assert(t.Name()+"_delete", deleted)

	desc, err := client.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{NatGatewayIds: []string{natID}})
	if err != nil {
		t.Fatal(err)
	}

	got := desc.NatGateways[0]
	if got.State != types.NatGatewayStateDeleted || got.DeleteTime == nil {
		t.Errorf("gateway after the delete = %s, DeleteTime %v; want deleted with a delete time", got.State, got.DeleteTime)
	}

	// Deleting again changes nothing.
	if _, err := client.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(natID)}); err != nil {
		t.Errorf("deleting a deleted gateway: %v", err)
	}

	// The Elastic IP address stays allocated and is free again.
	addr, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	if err != nil {
		t.Fatal(err)
	}

	if addr.Addresses[0].AssociationId != nil {
		t.Errorf("address is still associated after the gateway was deleted")
	}

	if _, err := client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId}); err != nil {
		t.Errorf("releasing the address after the delete: %v", err)
	}

	_, err = client.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String("nat-00000000000000000")})
	golden.New(t).Assert(t.Name()+"_delete_unknown", asEC2APIError(t, err))
}
