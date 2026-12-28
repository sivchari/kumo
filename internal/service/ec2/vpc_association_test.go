package ec2

import (
	"slices"
	"strings"
	"testing"
)

// associate adds the block to the VPC and returns the association ID.
func associate(t *testing.T, store *MemoryStorage, vpcID, cidr string) string {
	t.Helper()

	association, err := store.AssociateVpcCidrBlock(t.Context(), vpcID, cidr)
	if err != nil {
		t.Fatal(err)
	}

	return association.AssociationID
}

// localDestinations returns the blocks the local routes of the table lead to.
func localDestinations(t *testing.T, store *MemoryStorage, routeTableID string) []string {
	t.Helper()

	tables, err := store.DescribeRouteTables(t.Context(), []string{routeTableID})
	if err != nil {
		t.Fatal(err)
	}

	var destinations []string

	for i := range tables[0].Routes {
		if route := &tables[0].Routes[i]; route.GatewayID == localGatewayID {
			destinations = append(destinations, route.DestinationCidrBlock)
		}
	}

	return destinations
}

// Route tables made before and after the association both route to the block.
func TestAssociateVpcCidrBlock_LocalRoutes(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.140.0.0/16")

	before, err := store.CreateRouteTable(t.Context(), &CreateRouteTableRequest{VpcID: vpcID})
	if err != nil {
		t.Fatal(err)
	}

	associate(t, store, vpcID, "10.141.0.0/16")

	after, err := store.CreateRouteTable(t.Context(), &CreateRouteTableRequest{VpcID: vpcID})
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{before.RouteTableID, after.RouteTableID} {
		if got := localDestinations(t, store, id); !slices.Equal(got, []string{"10.140.0.0/16", "10.141.0.0/16"}) {
			t.Errorf("local routes of %s = %v", id, got)
		}
	}
}

func TestAssociateVpcCidrBlock_Errors(t *testing.T) {
	t.Parallel()

	const conflict = "conflicts with"

	// The VPC is 10.144.0.0/16, and holds a route to 10.150.1.0/24.
	tests := []struct{ name, vpcID, cidr, code, message string }{
		{name: "unknown VPC", vpcID: "vpc-0", cidr: "10.145.0.0/16", code: errCodeInvalidVpcIDNotFound, message: "is not found for user."},
		{name: "no block", code: errCodeMissingParameter},
		{name: "too large", cidr: "10.144.0.0/15", code: errCodeInvalidVpcRange, message: "is invalid."},
		{name: "inside the primary", cidr: "10.144.1.0/24", code: errCodeInvalidVpcRange, message: conflict},
		{name: "covers a route", cidr: "10.150.0.0/16", code: errCodeInvalidVpcRange, message: conflict},
		{name: "same as a route", cidr: "10.150.1.0/24", code: errCodeInvalidVpcRange, message: conflict},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, tableID := newRouteTestService(t, "10.144.0.0/16")
			assertEC2OK(t, queryEC2(t, svc.CreateRoute, map[string]string{
				paramRouteTableID: tableID, destinationCIDRParameter: "10.150.1.0/24", paramGatewayID: routeTestGateway,
			}))

			vpcID := store.RouteTables[tableID].VpcID

			params := map[string]string{paramVpcID: vpcID, paramCidrBlock: tt.cidr}
			if tt.vpcID != "" {
				params[paramVpcID] = tt.vpcID
			}

			w := queryEC2(t, svc.AssociateVpcCidrBlock, params)
			assertEC2Error(t, w, tt.code)

			if !strings.Contains(w.Body.String(), tt.message) {
				t.Errorf("response = %s, want a message with %q", w.Body, tt.message)
			}

			if got := len(store.Vpcs[vpcID].CidrBlockAssociations); got != 1 {
				t.Errorf("associations = %d, want only the primary", got)
			}
		})
	}
}

func TestAssociateVpcCidrBlock_IPv6(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.146.0.0/16")

	w := queryEC2(t, New(store).AssociateVpcCidrBlock,
		map[string]string{paramVpcID: vpcID, "AmazonProvidedIpv6CidrBlock": "true"})
	assertEC2Error(t, w, "UnsupportedOperation")

	// A client may spell out that it asks for none.
	w = queryEC2(t, New(store).AssociateVpcCidrBlock,
		map[string]string{paramVpcID: vpcID, paramCidrBlock: "10.162.0.0/16", "AmazonProvidedIpv6CidrBlock": "false"})
	assertEC2OK(t, w)
}

func TestAssociateVpcCidrBlock_Quota(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.147.0.0/16")

	// The primary block counts toward the five.
	for _, cidr := range []string{"10.148.0.0/16", "10.149.0.0/16", "10.150.0.0/16", "10.151.0.0/16"} {
		associate(t, store, vpcID, cidr)
	}

	_, err := store.AssociateVpcCidrBlock(t.Context(), vpcID, "10.152.0.0/16")
	if errCode(err) != "CidrLimitExceeded" {
		t.Errorf("error = %v, want CidrLimitExceeded", err)
	}
}

// Each case is one rule on the blocks a VPC may take beside its own.
func TestAssociateVpcCidrBlock_Restrictions(t *testing.T) {
	t.Parallel()

	const private172 = "172.16.0.0/16"

	tests := []struct {
		name, primary, block string
		allowed              bool
	}{
		{name: "private range beside a public one", primary: "100.64.0.0/16", block: cidrTenSlash16},
		{name: "benchmarking range", primary: cidrTenSlash16, block: "198.19.0.0/16"},
		{name: "link local", primary: cidrTenSlash16, block: "169.254.0.0/16"},
		{name: "public range beside a private one", primary: cidrTenSlash16, block: "100.64.0.0/16", allowed: true},
		{name: "default VPC range", primary: private172, block: "172.31.0.0/16"},
		{name: "beside the default VPC range", primary: private172, block: "172.20.0.0/16", allowed: true},
		{name: "10.0.0.0/16 beside 10.0.0.0/15", primary: "10.1.64.0/18", block: cidrTenSlash16},
		{name: "10.0.0.0/16 elsewhere", primary: "10.3.0.0/16", block: cidrTenSlash16, allowed: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store, vpcID := newSubnetTestVpc(t, tt.primary)

			_, err := store.AssociateVpcCidrBlock(t.Context(), vpcID, tt.block)
			if tt.allowed != (err == nil) {
				t.Errorf("error = %v, want allowed %t", err, tt.allowed)
			}
		})
	}
}

// A released block loses its local routes and takes no subnet, and can be
// associated again.
func TestDisassociateVpcCidrBlock(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.153.0.0/16")
	// A subnet of another block does not keep the block from being released.
	createTestSubnet(t, store, vpcID, "10.153.1.0/24")

	id := associate(t, store, vpcID, "10.154.0.0/16")

	// The VPC has no other route table.
	tables, err := store.DescribeRouteTables(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	tableID := tables[0].RouteTableID

	if _, _, err := store.DisassociateVpcCidrBlock(t.Context(), id); err != nil {
		t.Fatal(err)
	}

	if got := localDestinations(t, store, tableID); !slices.Equal(got, []string{"10.153.0.0/16"}) {
		t.Errorf("local routes = %v, want the primary block only", got)
	}

	_, err = store.CreateSubnet(t.Context(), &CreateSubnetRequest{VpcID: vpcID, CidrBlock: "10.154.1.0/24"})
	if errCode(err) != errCodeInvalidSubnetRange {
		t.Errorf("subnet in the block let go: error = %v, want %s", err, errCodeInvalidSubnetRange)
	}

	associate(t, store, vpcID, "10.154.0.0/16")

	if got := localDestinations(t, store, tableID); !slices.Equal(got, []string{"10.153.0.0/16", "10.154.0.0/16"}) {
		t.Errorf("local routes = %v, want both blocks again", got)
	}
}

func TestDisassociateVpcCidrBlock_NotFound(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.155.0.0/16")
	gone := associate(t, store, vpcID, "10.157.0.0/16")

	if _, _, err := store.DisassociateVpcCidrBlock(t.Context(), gone); err != nil {
		t.Fatal(err)
	}

	for name, id := range map[string]string{"never held": "vpc-cidr-assoc-0", "already released": gone} {
		_, _, err := store.DisassociateVpcCidrBlock(t.Context(), id)
		if errCode(err) != "InvalidVpcCidrBlockAssociationID.NotFound" {
			t.Errorf("%s: error = %v, want InvalidVpcCidrBlockAssociationID.NotFound", name, err)
		}
	}
}

func TestDescribeVpcs_CidrBlockAssociationFilters(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.158.0.0/16")
	gone := associate(t, store, vpcID, "10.159.0.0/16")

	if _, _, err := store.DisassociateVpcCidrBlock(t.Context(), gone); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, value string
		found       bool
	}{
		{name: "cidr-block-association.cidr-block", value: "10.159.0.0/16", found: true},
		{name: "cidr-block-association.state", value: "disassociated", found: true},
		// "cidr" names the primary block only.
		{name: "cidr", value: "10.159.0.0/16"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := queryEC2(t, New(store).DescribeVpcs,
				map[string]string{"Filter.1.Name": tt.name, "Filter.1.Value.1": tt.value})
			assertEC2OK(t, w)

			if got := strings.Contains(w.Body.String(), vpcID); got != tt.found {
				t.Errorf("found = %t, want %t: %s", got, tt.found, w.Body)
			}
		})
	}
}

// Snapshots from earlier versions hold no associations.
func TestVpcCidrBlockAssociation_FromOldSnapshot(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.161.0.0/16")
	store.Vpcs[vpcID].CidrBlockAssociations = nil

	data, err := store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	ids := make([]string, 0, 2)

	for range cap(ids) {
		loaded := NewMemoryStorage()
		if err := loaded.UnmarshalJSON(data); err != nil {
			t.Fatal(err)
		}

		got := loaded.Vpcs[vpcID].CidrBlockAssociations
		if len(got) != 1 || got[0].CidrBlock != "10.161.0.0/16" || got[0].State != cidrBlockAssociated {
			t.Fatalf("associations = %+v", got)
		}

		ids = append(ids, got[0].AssociationID)
	}

	// Terraform keeps the ID, so it must not differ between loads.
	if ids[0] != ids[1] {
		t.Errorf("association IDs = %v, want the same one", ids)
	}
}
