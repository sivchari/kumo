package ec2

import (
	"errors"
	"testing"
)

// testImageID is an AMI ID RunInstances accepts; kumo does not check it.
const testImageID = "ami-12345678"

func newSubnetForTest(t *testing.T, store *MemoryStorage, cidr string) *Subnet {
	t.Helper()

	vpc, err := store.CreateVpc(t.Context(), &CreateVpcRequest{CidrBlock: "10.0.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}

	subnet, err := store.CreateSubnet(t.Context(), &CreateSubnetRequest{VpcID: vpc.VpcID, CidrBlock: cidr})
	if err != nil {
		t.Fatal(err)
	}

	return subnet
}

func errCode(err error) string {
	var ec2Err *Error
	if errors.As(err, &ec2Err) {
		return ec2Err.Code
	}

	return ""
}

func TestCreateNetworkInterface_PrivateIP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		cidr      string
		requested string
		want      string
		wantCode  string
	}{
		{name: "first free address skips the reserved range", cidr: cidrSubnet, want: "10.0.1.4"},
		{name: "requested address", cidr: cidrSubnet, requested: "10.0.1.50", want: "10.0.1.50"},
		{name: "outside the subnet", cidr: cidrSubnet, requested: "10.0.2.5", wantCode: errInvalidParameter},
		{name: "reserved address", cidr: cidrSubnet, requested: "10.0.1.2", wantCode: errInvalidParameter},
		{name: "broadcast address", cidr: cidrSubnet, requested: "10.0.1.255", wantCode: errInvalidParameter},
		{name: "not an address", cidr: cidrSubnet, requested: "not-an-ip", wantCode: errInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage()
			subnet := newSubnetForTest(t, store, tt.cidr)

			eni, err := store.CreateNetworkInterface(t.Context(), &CreateNetworkInterfaceRequest{
				SubnetID: subnet.SubnetID, PrivateIPAddress: tt.requested,
			})
			if got := errCode(err); got != tt.wantCode {
				t.Fatalf("error code = %q (%v), want %q", got, err, tt.wantCode)
			}

			if err == nil && eni.PrivateIPAddress != tt.want {
				t.Errorf("PrivateIPAddress = %q, want %q", eni.PrivateIPAddress, tt.want)
			}
		})
	}
}

func TestCreateNetworkInterface_AddressesAreNotReused(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	subnet := newSubnetForTest(t, store, "10.0.1.0/28")
	req := &CreateNetworkInterfaceRequest{SubnetID: subnet.SubnetID}

	first, err := store.CreateNetworkInterface(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}

	second, err := store.CreateNetworkInterface(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}

	if first.PrivateIPAddress == second.PrivateIPAddress {
		t.Fatalf("both interfaces got %s", first.PrivateIPAddress)
	}

	_, err = store.CreateNetworkInterface(t.Context(), &CreateNetworkInterfaceRequest{
		SubnetID: subnet.SubnetID, PrivateIPAddress: first.PrivateIPAddress,
	})
	if got := errCode(err); got != errCodeInvalidIPAddressInUse {
		t.Errorf("error code = %q, want %q", got, errCodeInvalidIPAddressInUse)
	}

	// A /28 has 16 addresses; 4 are reserved at the start and 1 at the end,
	// so 11 are usable and the 12th interface must fail.
	for i := 2; i < 11; i++ {
		if _, err := store.CreateNetworkInterface(t.Context(), req); err != nil {
			t.Fatalf("interface %d: %v", i+1, err)
		}
	}

	if _, err := store.CreateNetworkInterface(t.Context(), req); errCode(err) != "InsufficientFreeAddressesInSubnet" {
		t.Errorf("error = %v, want InsufficientFreeAddressesInSubnet", err)
	}

	// Deleting an interface frees its address.
	if err := store.DeleteNetworkInterface(t.Context(), first.NetworkInterfaceID); err != nil {
		t.Fatal(err)
	}

	again, err := store.CreateNetworkInterface(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}

	if again.PrivateIPAddress != first.PrivateIPAddress {
		t.Errorf("PrivateIPAddress = %s, want the freed %s", again.PrivateIPAddress, first.PrivateIPAddress)
	}
}

func TestAssociateAddress_Reassociation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()

	instances, _, err := store.RunInstances(ctx, &RunInstancesRequest{ImageID: testImageID, MinCount: 2, MaxCount: 2})
	if err != nil {
		t.Fatal(err)
	}

	first, second := instances[0].InstanceID, instances[1].InstanceID

	addr, err := store.AllocateAddress(ctx, &AllocateAddressRequest{})
	if err != nil {
		t.Fatal(err)
	}

	assoc, err := store.AssociateAddress(ctx, &AssociateAddressRequest{AllocationID: addr.AllocationID, InstanceID: first})
	if err != nil {
		t.Fatal(err)
	}

	again, err := store.AssociateAddress(ctx, &AssociateAddressRequest{AllocationID: addr.AllocationID, InstanceID: first})
	if err != nil || again != assoc {
		t.Fatalf("repeating an association = %q, %v; want %q", again, err, assoc)
	}

	no := false

	_, err = store.AssociateAddress(ctx, &AssociateAddressRequest{
		AllocationID: addr.AllocationID, InstanceID: second, AllowReassociation: &no,
	})
	if got := errCode(err); got != errCodeResourceAlreadyAssociated {
		t.Fatalf("error code = %q, want %q", got, errCodeResourceAlreadyAssociated)
	}

	moved, err := store.AssociateAddress(ctx, &AssociateAddressRequest{AllocationID: addr.AllocationID, InstanceID: second})
	if err != nil || moved == assoc {
		t.Fatalf("reassociation = %q, %v; want a new association", moved, err)
	}

	ips := instancePublicIPs(t, store, first, second)
	if ips[first] != "" || ips[second] != addr.PublicIP {
		t.Errorf("public IPs = %v, want the address on %s only", ips, second)
	}
}

func TestReleaseAddress_Lifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()
	// An instance of a VPC other than the default one.
	subnet := newSubnetForTest(t, store, "10.0.1.0/24")

	instances, _, err := store.RunInstances(ctx, &RunInstancesRequest{
		ImageID: testImageID, MinCount: 1, MaxCount: 1, SubnetID: subnet.SubnetID,
	})
	if err != nil {
		t.Fatal(err)
	}

	addr, err := store.AllocateAddress(ctx, &AllocateAddressRequest{})
	if err != nil {
		t.Fatal(err)
	}

	assoc, err := store.AssociateAddress(ctx, &AssociateAddressRequest{
		AllocationID: addr.AllocationID, InstanceID: instances[0].InstanceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.ReleaseAddress(ctx, addr.AllocationID, "", ""); errCode(err) != errCodeInvalidIPAddressInUse {
		t.Errorf("releasing an associated address = %v, want %s", err, errCodeInvalidIPAddressInUse)
	}

	if err := store.DisassociateAddress(ctx, assoc, ""); err != nil {
		t.Fatal(err)
	}

	if ips := instancePublicIPs(t, store, instances[0].InstanceID); ips[instances[0].InstanceID] != "" {
		t.Errorf("instance kept the public IP %s after the address was disassociated", ips[instances[0].InstanceID])
	}

	if err := store.ReleaseAddress(ctx, addr.AllocationID, "", ""); err != nil {
		t.Fatal(err)
	}

	if _, err := store.DescribeAddresses(ctx, []string{addr.AllocationID}, nil); errCode(err) != errCodeInvalidAllocationIDNotFound {
		t.Errorf("describing a released address = %v, want %s", err, errCodeInvalidAllocationIDNotFound)
	}
}

// instancePublicIPs returns the public IP each instance reports.
func instancePublicIPs(t *testing.T, store *MemoryStorage, ids ...string) map[string]string {
	t.Helper()

	reservations, err := store.DescribeInstances(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}

	ips := map[string]string{}

	for _, res := range reservations {
		for _, inst := range res.Instances {
			ips[inst.InstanceID] = inst.PublicIPAddress
		}
	}

	return ips
}

func TestTerminateInstances_DisassociatesAddress(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()

	instances, _, err := store.RunInstances(ctx, &RunInstancesRequest{ImageID: testImageID, MinCount: 1, MaxCount: 1})
	if err != nil {
		t.Fatal(err)
	}

	addr, err := store.AllocateAddress(ctx, &AllocateAddressRequest{})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.AssociateAddress(ctx, &AssociateAddressRequest{
		AllocationID: addr.AllocationID, InstanceID: instances[0].InstanceID,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := store.TerminateInstances(ctx, []string{instances[0].InstanceID}); err != nil {
		t.Fatal(err)
	}

	got, err := store.DescribeAddresses(ctx, []string{addr.AllocationID}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if got[0].AssociationID != "" || got[0].InstanceID != "" {
		t.Errorf("address still associated after the instance terminated: %+v", got[0])
	}
}
