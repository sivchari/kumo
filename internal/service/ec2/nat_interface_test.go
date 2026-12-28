package ec2

import (
	"fmt"
	"strings"
	"testing"
)

// natFirstAddress is the lowest address of the fixture's subnet that AWS does
// not keep for itself.
const natFirstAddress = "10.130.1.4"

// natFixture is a /24 subnet with an Elastic IP address to give a NAT gateway.
type natFixture struct {
	store    *MemoryStorage
	vpcID    string
	subnetID string
	address  *Address
}

func newNatFixture(t *testing.T) natFixture {
	t.Helper()

	store, vpcID := newSubnetTestVpc(t, "10.130.0.0/16")
	subnet := createTestSubnet(t, store, vpcID, "10.130.1.0/24")

	address, err := store.AllocateAddress(t.Context(), &AllocateAddressRequest{})
	if err != nil {
		t.Fatal(err)
	}

	return natFixture{store: store, vpcID: vpcID, subnetID: subnet.SubnetID, address: address}
}

func (f natFixture) createPublic(t *testing.T) *NatGateway {
	t.Helper()

	nat, err := f.store.CreateNatGateway(t.Context(),
		&CreateNatGatewayRequest{SubnetID: f.subnetID, AllocationID: f.address.AllocationID})
	if err != nil {
		t.Fatal(err)
	}

	return nat
}

func (f natFixture) interfaces(t *testing.T) []*NetworkInterface {
	t.Helper()

	interfaces, err := f.store.DescribeNetworkInterfaces(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	return interfaces
}

func (f natFixture) freeAddresses() int {
	return f.store.Subnets[f.subnetID].AvailableIPAddressCount
}

// assertAddressUnused reports an Elastic IP address that something holds.
func (f natFixture) assertAddressUnused(t *testing.T) {
	t.Helper()

	addr := f.store.Addresses[f.address.AllocationID]
	if addr == nil || addr.AssociationID != "" || addr.NetworkInterfaceID != "" || addr.PrivateIPAddress != "" {
		t.Errorf("address = %+v, want it allocated and not associated", addr)
	}
}

func TestCreateNatGateway_NetworkInterface(t *testing.T) {
	t.Parallel()

	f := newNatFixture(t)
	nat := f.createPublic(t)

	interfaces := f.interfaces(t)
	if len(interfaces) != 1 {
		t.Fatalf("interfaces = %d, want 1", len(interfaces))
	}

	eni := interfaces[0]
	got := fmt.Sprint(eni.InterfaceType, eni.Description, eni.Status, eni.requesterManaged(),
		eni.SourceDestCheck, len(eni.Groups), eni.SubnetID, eni.VpcID, eni.PrivateIPAddress)
	want := fmt.Sprint("nat_gateway", "Interface for NAT Gateway "+nat.NatGatewayID, "in-use", true,
		false, 0, f.subnetID, f.vpcID, natFirstAddress)

	if got != want {
		t.Errorf("interface = %s, want %s", got, want)
	}

	if eni.Association == nil || eni.Association.AllocationID != f.address.AllocationID {
		t.Fatalf("association = %+v, want the Elastic IP address of the gateway", eni.Association)
	}

	if f.freeAddresses() != 250 {
		t.Errorf("free addresses = %d, want 250", f.freeAddresses())
	}

	body := queryEC2(t, New(f.store).DescribeNatGateways, map[string]string{}).Body.String()
	item := "<natGatewayAddressSet><item><allocationId>" + f.address.AllocationID + "</allocationId>" +
		"<associationId>" + eni.Association.AssociationID + "</associationId><isPrimary>true</isPrimary>" +
		"<networkInterfaceId>" + eni.NetworkInterfaceID + "</networkInterfaceId>" +
		"<privateIp>10.130.1.4</privateIp><publicIp>" + f.address.PublicIP + "</publicIp>" +
		"<status>succeeded</status></item></natGatewayAddressSet>"

	if !strings.Contains(body, item) {
		t.Errorf("response = %s, want %s", body, item)
	}
}

func TestDeleteNatGateway_NetworkInterface(t *testing.T) {
	t.Parallel()

	f := newNatFixture(t)
	nat := f.createPublic(t)

	if err := f.store.DeleteNatGateway(t.Context(), nat.NatGatewayID); err != nil {
		t.Fatal(err)
	}

	if got := len(f.interfaces(t)); got != 0 {
		t.Errorf("interfaces = %d, want none", got)
	}

	if f.freeAddresses() != 251 {
		t.Errorf("free addresses = %d, want 251", f.freeAddresses())
	}

	f.assertAddressUnused(t)

	described, err := f.store.DescribeNatGateways(t.Context(), []string{nat.NatGatewayID})
	if err != nil {
		t.Fatal(err)
	}

	// AWS goes on reporting the addresses a deleted gateway had.
	got := described[0]
	if got.NetworkInterfaceID != nat.NetworkInterfaceID || got.PrivateIPAddress != natFirstAddress || got.AssociationID != "" {
		t.Errorf("deleted gateway = %+v", got)
	}
}

func TestCreateNatGateway_Private(t *testing.T) {
	t.Parallel()

	f := newNatFixture(t)

	nat, err := f.store.CreateNatGateway(t.Context(),
		&CreateNatGatewayRequest{SubnetID: f.subnetID, ConnectivityType: connectivityTypePrivate})
	if err != nil {
		t.Fatal(err)
	}

	if nat.NetworkInterfaceID == "" || nat.PrivateIPAddress != natFirstAddress || nat.PublicIP != "" {
		t.Errorf("gateway = %+v, want an interface and no public address", nat)
	}

	if f.freeAddresses() != 250 {
		t.Errorf("free addresses = %d, want 250", f.freeAddresses())
	}
}

func TestCreateNatGateway_PrivateIPAddress(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, address, code string }{
		{name: "in the subnet", address: "10.130.1.200"},
		{name: "outside the subnet", address: "10.130.2.1", code: errInvalidParameter},
		{name: "reserved by AWS", address: "10.130.1.1", code: errInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newNatFixture(t)
			w := queryEC2(t, New(f.store).CreateNatGateway, map[string]string{
				"SubnetId": f.subnetID, "AllocationId": f.address.AllocationID, "PrivateIpAddress": tt.address,
			})

			if tt.code != "" {
				assertEC2Error(t, w, tt.code)
				f.assertAddressUnused(t)

				if len(f.store.NatGateways) != 0 || len(f.interfaces(t)) != 0 {
					t.Error("a refused request left a gateway or an interface")
				}

				return
			}

			assertEC2OK(t, w)

			if got := f.interfaces(t)[0].PrivateIPAddress; got != tt.address {
				t.Errorf("private address = %s, want %s", got, tt.address)
			}
		})
	}
}

func TestCreateNatGateway_FullSubnet(t *testing.T) {
	t.Parallel()

	f := newNatFixture(t)
	subnet := createTestSubnet(t, f.store, f.vpcID, "10.130.2.0/28")

	for range 11 {
		if _, err := f.store.CreateNetworkInterface(t.Context(),
			&CreateNetworkInterfaceRequest{SubnetID: subnet.SubnetID}); err != nil {
			t.Fatal(err)
		}
	}

	_, err := f.store.CreateNatGateway(t.Context(),
		&CreateNatGatewayRequest{SubnetID: subnet.SubnetID, AllocationID: f.address.AllocationID})
	if errCode(err) != "InsufficientFreeAddressesInSubnet" {
		t.Errorf("error = %v, want InsufficientFreeAddressesInSubnet", err)
	}

	f.assertAddressUnused(t)
}

// The interface of a NAT gateway is the service's to manage.
func TestNatGatewayInterface_RequesterManaged(t *testing.T) {
	t.Parallel()

	f := newNatFixture(t)
	nat := f.createPublic(t)

	if err := f.store.DeleteNetworkInterface(t.Context(), nat.NetworkInterfaceID); errCode(err) !=
		errCodeInvalidNetworkInterfaceInUse {
		t.Errorf("delete error = %v, want %s", err, errCodeInvalidNetworkInterfaceInUse)
	}

	other, err := f.store.AllocateAddress(t.Context(), &AllocateAddressRequest{})
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.store.AssociateAddress(t.Context(), &AssociateAddressRequest{
		AllocationID: other.AllocationID, NetworkInterfaceID: nat.NetworkInterfaceID,
	})
	if errCode(err) != errCodeOperationNotPermitted {
		t.Errorf("associate error = %v, want %s", err, errCodeOperationNotPermitted)
	}
}

// Earlier versions gave a NAT gateway no network interface.
func TestNatGatewayInterface_FromOldSnapshot(t *testing.T) {
	t.Parallel()

	f := newNatFixture(t)
	nat := f.createPublic(t)

	stored := f.store.NatGateways[nat.NatGatewayID]
	stored.NetworkInterfaceID, stored.PrivateIPAddress = "", ""

	delete(f.store.NetworkInterfaces, nat.NetworkInterfaceID)

	addr := f.store.Addresses[f.address.AllocationID]
	addr.NetworkInterfaceID, addr.NetworkInterfaceOwnerID, addr.PrivateIPAddress = "", "", ""
	f.store.Subnets[f.subnetID].AvailableIPAddressCount = 251

	data, err := f.store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	ids := make([]string, 0, 2)

	for range cap(ids) {
		loaded := NewMemoryStorage()
		if err := loaded.UnmarshalJSON(data); err != nil {
			t.Fatal(err)
		}

		gateway := loaded.NatGateways[nat.NatGatewayID]
		ids = append(ids, gateway.NetworkInterfaceID)

		if loaded.NetworkInterfaces[gateway.NetworkInterfaceID] == nil || gateway.PrivateIPAddress != natFirstAddress {
			t.Fatalf("gateway = %+v, want an interface", gateway)
		}

		bound := loaded.Addresses[f.address.AllocationID]
		if bound.NetworkInterfaceID != gateway.NetworkInterfaceID || bound.AssociationID != nat.AssociationID {
			t.Errorf("address = %+v, want it on the interface", bound)
		}

		if got := loaded.Subnets[f.subnetID].AvailableIPAddressCount; got != 250 {
			t.Errorf("free addresses = %d, want 250", got)
		}
	}

	// The interface is not saved before the next change, so its ID must not
	// differ between loads.
	if ids[0] != ids[1] {
		t.Errorf("interface IDs = %v, want the same one", ids)
	}
}
