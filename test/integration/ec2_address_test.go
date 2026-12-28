//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// addressIgnore lists the dynamic fields of the Elastic IP address responses.
var addressIgnore = []string{
	"AllocationId", "PublicIp", "AssociationId", "InstanceId", "PrivateIpAddress",
	"NetworkInterfaceId", "NetworkInterfaceOwnerId", "ResultMetadata",
}

func allocateTestAddress(t *testing.T, client *ec2.Client, input *ec2.AllocateAddressInput) *ec2.AllocateAddressOutput {
	t.Helper()

	out, err := client.AllocateAddress(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to allocate address: %v", err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		desc, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*out.AllocationId}})
		if err != nil {
			return
		}

		for _, a := range desc.Addresses {
			if a.AssociationId != nil {
				_, _ = client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{AssociationId: a.AssociationId})
			}
		}

		_, _ = client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: out.AllocationId})
	})

	return out
}

func runTestInstance(t *testing.T, client *ec2.Client) string {
	t.Helper()

	out, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to run instance: %v", err)
	}

	id := *out.Instances[0].InstanceId

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
	})

	return id
}

func TestEC2_Address_AllocateDescribeRelease(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{
		Domain: types.DomainTypeVpc,
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeElasticIp,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("tf-eip-alloc")}},
		}},
	})
	golden.New(t, golden.WithIgnoreFields(addressIgnore...)).Assert(t.Name()+"_allocate", alloc)

	byID, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(addressIgnore...)).Assert(t.Name()+"_describe_by_id", byID)

	attrs, err := client.DescribeAddressesAttribute(ctx, &ec2.DescribeAddressesAttributeInput{
		AllocationIds: []string{*alloc.AllocationId},
		Attribute:     types.AddressAttributeNameDomainName,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(addressIgnore...)).Assert(t.Name()+"_describe_attribute", attrs)

	// Every filter below must select exactly the allocated address.
	filters := map[string][]types.Filter{
		"public-ip":     {{Name: aws.String("public-ip"), Values: []string{*alloc.PublicIp}}},
		"allocation-id": {{Name: aws.String("allocation-id"), Values: []string{*alloc.AllocationId}}},
		"tag":           {{Name: aws.String("tag:Name"), Values: []string{"tf-eip-alloc"}}},
		"tag-key":       {{Name: aws.String("tag-key"), Values: []string{"Name"}}},
	}
	for name, f := range filters {
		out, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{Filters: f})
		if err != nil {
			t.Fatalf("filter %s: %v", name, err)
		}

		if len(out.Addresses) != 1 || *out.Addresses[0].AllocationId != *alloc.AllocationId {
			t.Errorf("filter %s selected %d addresses, want only %s", name, len(out.Addresses), *alloc.AllocationId)
		}
	}

	none, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{Filters: []types.Filter{
		{Name: aws.String("allocation-id"), Values: []string{*alloc.AllocationId}},
		{Name: aws.String("instance-id"), Values: []string{"i-00000000000000000"}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if len(none.Addresses) != 0 {
		t.Errorf("a filter no address satisfies returned %d addresses", len(none.Addresses))
	}

	byIP, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{PublicIps: []string{*alloc.PublicIp}})
	if err != nil {
		t.Fatal(err)
	}

	if len(byIP.Addresses) != 1 || *byIP.Addresses[0].AllocationId != *alloc.AllocationId {
		t.Errorf("PublicIps selected %d addresses, want only %s", len(byIP.Addresses), *alloc.AllocationId)
	}

	if _, err := client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId}); err != nil {
		t.Fatalf("failed to release address: %v", err)
	}

	_, err = client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_describe_released", asEC2APIError(t, err))

	_, err = client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_release_twice", asEC2APIError(t, err))
}

func TestEC2_Address_AssociateWithInstance(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{})
	// The first instance is outside the default VPC, where releasing an
	// associated address is refused.
	first := runTestInstanceInSubnet(t, client, createTestSubnet(t, client, "10.81.0.0/16", "10.81.1.0/24"))
	second := runTestInstance(t, client)

	assoc, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(first),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(addressIgnore...)).Assert(t.Name()+"_associate", assoc)

	desc, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{
		Filters: []types.Filter{{Name: aws.String("instance-id"), Values: []string{first}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(desc.Addresses) != 1 || *desc.Addresses[0].AssociationId != *assoc.AssociationId {
		t.Fatalf("instance-id filter selected %+v, want the association %s", desc.Addresses, *assoc.AssociationId)
	}
	golden.New(t, golden.WithIgnoreFields(addressIgnore...)).Assert(t.Name()+"_describe_associated", desc)

	// A second address takes the place of the first on the instance, and each
	// is described by its allocation ID alone.
	newer := allocateTestAddress(t, client, &ec2.AllocateAddressInput{})
	if _, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: newer.AllocationId,
		InstanceId:   aws.String(first),
	}); err != nil {
		t.Fatal(err)
	}

	replaced, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	if err != nil {
		t.Fatal(err)
	}

	if len(replaced.Addresses) != 1 || replaced.Addresses[0].AssociationId != nil {
		t.Errorf("first address = %+v, want it alone and not associated", replaced.Addresses)
	}

	assoc, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(first),
	})
	if err != nil {
		t.Fatal(err)
	}

	inst, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{first}})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(inst.Reservations[0].Instances[0].PublicIpAddress); got != *alloc.PublicIp {
		t.Errorf("instance PublicIpAddress = %q, want %q", got, *alloc.PublicIp)
	}

	// Repeating the association is idempotent.
	again, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(first),
	})
	if err != nil || *again.AssociationId != *assoc.AssociationId {
		t.Fatalf("repeated association = %v, %v; want %s", again, err, *assoc.AssociationId)
	}

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId:       alloc.AllocationId,
		InstanceId:         aws.String(second),
		AllowReassociation: aws.Bool(false),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_reassociate_forbidden", asEC2APIError(t, err))

	_, err = client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_release_in_use", asEC2APIError(t, err))

	moved, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(second),
	})
	if err != nil {
		t.Fatal(err)
	}

	if *moved.AssociationId == *assoc.AssociationId {
		t.Errorf("reassociation kept the association ID %s", *assoc.AssociationId)
	}

	inst, err = client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{first, second}})
	if err != nil {
		t.Fatal(err)
	}

	for _, res := range inst.Reservations {
		for _, i := range res.Instances {
			got := aws.ToString(i.PublicIpAddress)
			if want := map[string]string{first: "", second: *alloc.PublicIp}[*i.InstanceId]; got != want {
				t.Errorf("instance %s PublicIpAddress = %q, want %q", *i.InstanceId, got, want)
			}
		}
	}

	if _, err := client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{AssociationId: moved.AssociationId}); err != nil {
		t.Fatal(err)
	}

	after, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(addressIgnore...)).Assert(t.Name()+"_describe_disassociated", after)

	_, err = client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{AssociationId: moved.AssociationId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_disassociate_twice", asEC2APIError(t, err))
}

func runTestInstanceInSubnet(t *testing.T, client *ec2.Client, subnetID string) string {
	t.Helper()

	out, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		SubnetId:     aws.String(subnetID),
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to run instance: %v", err)
	}

	id := *out.Instances[0].InstanceId

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
	})

	return id
}

// Releasing an address associated with a default VPC instance, which one
// launched outside a subnet is, disassociates it.
func TestEC2_Address_ReleaseDefaultVPC(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{})
	instanceID := runTestInstance(t, client)

	if _, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(instanceID),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId}); err != nil {
		t.Fatalf("releasing the associated address: %v", err)
	}

	_, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	released := asEC2APIError(t, err)
	released.Message = strings.ReplaceAll(released.Message, *alloc.AllocationId, "ALLOCATION_ID")
	golden.New(t).Assert(t.Name()+"_describe_released", released)

	if got := aws.ToString(describeTestInstance(t, client, instanceID).PublicIpAddress); got != "" {
		t.Errorf("instance kept the released public IP %s", got)
	}
}

func TestEC2_Address_TerminateDisassociates(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{})
	instanceID := runTestInstance(t, client)

	if _, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(instanceID),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}}); err != nil {
		t.Fatal(err)
	}

	desc, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{*alloc.AllocationId}})
	if err != nil {
		t.Fatal(err)
	}

	if a := desc.Addresses[0]; a.AssociationId != nil || a.InstanceId != nil {
		t.Errorf("address is still associated with %s after the instance terminated", aws.ToString(a.InstanceId))
	}

	// The address stays allocated, so it can be released.
	if _, err := client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId}); err != nil {
		t.Fatal(err)
	}
}

func TestEC2_Address_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{})

	_, err := client.AllocateAddress(ctx, &ec2.AllocateAddressInput{Domain: types.DomainTypeStandard})
	golden.New(t).Assert(t.Name()+"_allocate_standard", asEC2APIError(t, err))

	_, err = client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{"eipalloc-0123456789abcdef0"}})
	golden.New(t).Assert(t.Name()+"_describe_unknown_allocation", asEC2APIError(t, err))

	_, err = client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{PublicIps: []string{"203.0.113.7"}})
	golden.New(t).Assert(t.Name()+"_describe_unknown_public_ip", asEC2APIError(t, err))

	_, err = client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{
		Filters: []types.Filter{{Name: aws.String("no-such-filter"), Values: []string{"x"}}},
	})
	golden.New(t).Assert(t.Name()+"_describe_unknown_filter", asEC2APIError(t, err))

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{AllocationId: alloc.AllocationId})
	golden.New(t).Assert(t.Name()+"_associate_no_target", asEC2APIError(t, err))

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String("i-00000000000000000"),
	})
	golden.New(t).Assert(t.Name()+"_associate_unknown_instance", asEC2APIError(t, err))

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId:       alloc.AllocationId,
		InstanceId:         aws.String("i-00000000000000000"),
		NetworkInterfaceId: aws.String("eni-00000000000000000"),
	})
	golden.New(t).Assert(t.Name()+"_associate_two_targets", asEC2APIError(t, err))

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: aws.String("eipalloc-0123456789abcdef0"),
		InstanceId:   aws.String("i-00000000000000000"),
	})
	golden.New(t).Assert(t.Name()+"_associate_unknown_allocation", asEC2APIError(t, err))

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId:       alloc.AllocationId,
		NetworkInterfaceId: aws.String("eni-00000000000000000"),
	})
	golden.New(t).Assert(t.Name()+"_associate_unknown_interface", asEC2APIError(t, err))

	terminated := runTestInstance(t, client)
	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{terminated}}); err != nil {
		t.Fatal(err)
	}

	_, err = client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(terminated),
	})
	golden.New(t).Assert(t.Name()+"_associate_terminated", asEC2APIErrorMasked(t, err, terminated))

	_, err = client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{AssociationId: aws.String("eipassoc-0123456789abcdef0")})
	golden.New(t).Assert(t.Name()+"_disassociate_unknown", asEC2APIError(t, err))

	_, err = client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{})
	golden.New(t).Assert(t.Name()+"_release_no_id", asEC2APIError(t, err))
}
