package ec2

import (
	"strings"
	"testing"
)

// newSubnetTestVpc returns a storage holding one VPC of the block.
func newSubnetTestVpc(t *testing.T, cidr string) (*MemoryStorage, string) {
	t.Helper()

	store := NewMemoryStorage()

	vpc, err := store.CreateVpc(t.Context(), &CreateVpcRequest{CidrBlock: cidr})
	if err != nil {
		t.Fatal(err)
	}

	return store, vpc.VpcID
}

func createTestSubnet(t *testing.T, store *MemoryStorage, vpcID, cidr string) *Subnet {
	t.Helper()

	subnet, err := store.CreateSubnet(t.Context(), &CreateSubnetRequest{VpcID: vpcID, CidrBlock: cidr})
	if err != nil {
		t.Fatal(err)
	}

	return subnet
}

func TestCreateSubnet_Placement(t *testing.T) {
	t.Parallel()

	const (
		outside  = "is invalid."
		conflict = "conflicts with another subnet"
	)

	// The VPC is 10.120.0.0/20 and holds the subnet 10.120.1.0/24.
	tests := []struct {
		name, cidr, code, message string
	}{
		{name: "beside the other subnet", cidr: "10.120.2.0/24"},
		{name: "last block of the VPC", cidr: "10.120.15.240/28"},
		{name: "after the VPC", cidr: "10.120.16.0/24", code: errCodeInvalidSubnetRange, message: outside},
		{name: "before the VPC", cidr: "10.119.255.0/24", code: errCodeInvalidSubnetRange, message: outside},
		{name: "larger than the VPC", cidr: "10.120.0.0/19", code: errCodeInvalidSubnetRange, message: outside},
		{name: "same block", cidr: "10.120.1.0/24", code: errCodeInvalidSubnetConflict, message: conflict},
		{name: "inside a subnet", cidr: "10.120.1.128/25", code: errCodeInvalidSubnetConflict, message: conflict},
		{name: "around a subnet", cidr: "10.120.0.0/23", code: errCodeInvalidSubnetConflict, message: conflict},
		{name: "host bits into a subnet", cidr: "10.120.1.200/28", code: errCodeInvalidSubnetConflict, message: conflict},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store, vpcID := newSubnetTestVpc(t, "10.120.0.0/20")
			createTestSubnet(t, store, vpcID, "10.120.1.0/24")

			w := queryEC2(t, New(store).CreateSubnet, map[string]string{paramVpcID: vpcID, paramCidrBlock: tt.cidr})

			if tt.code == "" {
				assertEC2OK(t, w)

				return
			}

			assertEC2Error(t, w, tt.code)

			if !strings.Contains(w.Body.String(), tt.message) {
				t.Errorf("response = %s, want a message with %q", w.Body, tt.message)
			}

			if len(store.Subnets) != 1 {
				t.Errorf("subnets = %d, want the refused one left out", len(store.Subnets))
			}
		})
	}
}

func TestCreateSubnet_SameBlockInAnotherVpc(t *testing.T) {
	t.Parallel()

	store, first := newSubnetTestVpc(t, "10.121.0.0/16")
	createTestSubnet(t, store, first, "10.121.1.0/24")

	second, err := store.CreateVpc(t.Context(), &CreateVpcRequest{CidrBlock: "10.121.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}

	createTestSubnet(t, store, second.VpcID, "10.121.1.0/24")
}

// Snapshots from before blocks were masked hold them with their host bits.
func TestCreateSubnet_UnmaskedInStorage(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.122.0.0/16")
	old := createTestSubnet(t, store, vpcID, "10.122.1.0/24")

	store.Vpcs[vpcID].CidrBlock = "10.122.0.18/16"
	store.Subnets[old.SubnetID].CidrBlock = "10.122.1.18/24"

	createTestSubnet(t, store, vpcID, "10.122.2.0/24")

	w := queryEC2(t, New(store).CreateSubnet,
		map[string]string{paramVpcID: vpcID, paramCidrBlock: "10.122.1.0/28"})
	assertEC2Error(t, w, errCodeInvalidSubnetConflict)
}

func TestSubnet_AvailableIPAddressCount(t *testing.T) {
	t.Parallel()

	// AWS keeps five addresses of every block.
	for cidr, want := range map[string]int{"10.123.0.0/16": 65531, "10.123.0.0/24": 251, "10.123.0.0/28": 11} {
		t.Run(cidr, func(t *testing.T) {
			t.Parallel()

			store, vpcID := newSubnetTestVpc(t, "10.123.0.0/16")

			if got := createTestSubnet(t, store, vpcID, cidr).AvailableIPAddressCount; got != want {
				t.Errorf("AvailableIPAddressCount = %d, want %d", got, want)
			}
		})
	}
}

// A terminated instance gave its address back, and a running one holds one.
func TestSubnet_AvailableIPAddressCountWithInstances(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.125.0.0/16")
	subnet := createTestSubnet(t, store, vpcID, "10.125.1.0/24")

	instances, _, err := store.RunInstances(t.Context(), &RunInstancesRequest{
		ImageID: testImageID, MinCount: 2, MaxCount: 2, SubnetID: subnet.SubnetID,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.TerminateInstances(t.Context(), []string{instances[0].InstanceID}); err != nil {
		t.Fatal(err)
	}

	// A count that only recounting can put right.
	store.Subnets[subnet.SubnetID].AvailableIPAddressCount = 100

	data, err := store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	loaded := NewMemoryStorage()
	if err := loaded.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	if got := loaded.Subnets[subnet.SubnetID].AvailableIPAddressCount; got != 250 {
		t.Errorf("AvailableIPAddressCount = %d, want 250", got)
	}
}

// Earlier versions saved 251, less the addresses in use, for every subnet.
func TestSubnet_AvailableIPAddressCountFromOldSnapshot(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.124.0.0/16")

	// want is the count after loading, with one network interface in each.
	subnets := []struct {
		cidr, stored string
		want         int
	}{
		{cidr: "10.124.1.0/28", want: 10},
		{cidr: "10.124.2.0/23", want: 506},
		// Blocks of these forms were accepted before.
		{cidr: "10.124.4.0/24", stored: "10.124.4.0/30", want: 0},
		{cidr: "10.124.5.0/24", stored: "not a block", want: 250},
	}

	ids := make([]string, len(subnets))

	for i, s := range subnets {
		ids[i] = createTestSubnet(t, store, vpcID, s.cidr).SubnetID

		if _, err := store.CreateNetworkInterface(t.Context(),
			&CreateNetworkInterfaceRequest{SubnetID: ids[i]}); err != nil {
			t.Fatal(err)
		}

		store.Subnets[ids[i]].AvailableIPAddressCount = 250

		if s.stored != "" {
			store.Subnets[ids[i]].CidrBlock = s.stored
		}
	}

	data, err := store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	loaded := NewMemoryStorage()
	if err := loaded.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	for i, s := range subnets {
		if got := loaded.Subnets[ids[i]].AvailableIPAddressCount; got != s.want {
			t.Errorf("%s %s: AvailableIPAddressCount = %d, want %d", s.cidr, s.stored, got, s.want)
		}
	}
}
