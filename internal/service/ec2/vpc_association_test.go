package ec2

import (
	"slices"
	"strings"
	"testing"
)

const paramAssociationID = "AssociationId"

// associate adds the block to the VPC and returns the association ID.
func associate(t *testing.T, store *MemoryStorage, vpcID, cidr string) string {
	t.Helper()

	association, err := store.AssociateVpcCidrBlock(t.Context(), vpcID, cidr)
	if err != nil {
		t.Fatal(err)
	}

	return association.AssociationID
}

func describeVpc(t *testing.T, store *MemoryStorage, vpcID string) *Vpc {
	t.Helper()

	vpcs, err := store.DescribeVpcs(t.Context(), []string{vpcID})
	if err != nil {
		t.Fatal(err)
	}

	return vpcs[0]
}

// associationStates returns the state of each block of the VPC.
func associationStates(t *testing.T, store *MemoryStorage, vpcID string) []string {
	t.Helper()

	states := make([]string, 0, maxVpcBlocks)

	for _, a := range describeVpc(t, store, vpcID).CidrBlockAssociations {
		states = append(states, a.CidrBlock+" "+a.State)
	}

	return states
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

func TestAssociateVpcCidrBlock(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.140.0.0/16")

	custom, err := store.CreateRouteTable(t.Context(), &CreateRouteTableRequest{VpcID: vpcID})
	if err != nil {
		t.Fatal(err)
	}

	w := queryEC2(t, New(store).AssociateVpcCidrBlock,
		map[string]string{paramVpcID: vpcID, paramCidrBlock: "10.141.0.18/16"})
	assertEC2OK(t, w)

	associations := describeVpc(t, store, vpcID).CidrBlockAssociations
	if len(associations) != 2 || !strings.HasPrefix(associations[1].AssociationID, "vpc-cidr-assoc-") {
		t.Fatalf("associations = %+v", associations)
	}

	item := "<vpcId>" + vpcID + "</vpcId><cidrBlockAssociation><associationId>" + associations[1].AssociationID +
		"</associationId><cidrBlock>10.141.0.0/16</cidrBlock><cidrBlockState><state>associating</state>" +
		"</cidrBlockState></cidrBlockAssociation>"
	if !strings.Contains(w.Body.String(), item) {
		t.Errorf("response = %s, want %s", w.Body, item)
	}

	want := []string{"10.140.0.0/16 associated", "10.141.0.0/16 associated"}
	if got := associationStates(t, store, vpcID); !slices.Equal(got, want) {
		t.Errorf("associations = %v, want %v", got, want)
	}

	later, err := store.CreateRouteTable(t.Context(), &CreateRouteTableRequest{VpcID: vpcID})
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{custom.RouteTableID, later.RouteTableID} {
		if got := localDestinations(t, store, id); !slices.Equal(got, []string{"10.140.0.0/16", "10.141.0.0/16"}) {
			t.Errorf("local routes of %s = %v", id, got)
		}
	}

	createTestSubnet(t, store, vpcID, "10.141.1.0/24")

	_, err = store.CreateSubnet(t.Context(), &CreateSubnetRequest{VpcID: vpcID, CidrBlock: "10.142.0.0/24"})
	if errCode(err) != errCodeInvalidSubnetRange {
		t.Errorf("subnet outside every block: error = %v, want %s", err, errCodeInvalidSubnetRange)
	}
}

func TestDescribeVpcs_CidrBlockAssociationSet(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.143.0.0/16")
	id := describeVpc(t, store, vpcID).CidrBlockAssociations[0].AssociationID

	item := "<cidrBlockAssociationSet><item><associationId>" + id + "</associationId>" +
		"<cidrBlock>10.143.0.0/16</cidrBlock><cidrBlockState><state>associated</state></cidrBlockState>" +
		"</item></cidrBlockAssociationSet>"
	if body := queryEC2(t, New(store).DescribeVpcs, map[string]string{}).Body.String(); !strings.Contains(body, item) {
		t.Errorf("response = %s, want %s", body, item)
	}
}

func TestAssociateVpcCidrBlock_Errors(t *testing.T) {
	t.Parallel()

	const (
		restricted = "is restricted"
		conflict   = "conflicts with"
	)

	// The VPC is 10.144.0.0/16, and holds a route to 10.150.1.0/24.
	tests := []struct{ name, vpcID, cidr, code, message string }{
		{name: "unknown VPC", vpcID: "vpc-0", cidr: "10.145.0.0/16", code: errCodeInvalidVpcIDNotFound, message: "is not found for user."},
		{name: "no block", code: errCodeMissingParameter},
		{name: "not a block", cidr: "10.145.0.0", code: errInvalidParameter},
		{name: "too large", cidr: "10.144.0.0/15", code: errCodeInvalidVpcRange, message: "is invalid."},
		{name: "another private range", cidr: "192.168.0.0/16", code: errCodeInvalidVpcRange, message: restricted},
		{name: "link local", cidr: "169.254.0.0/16", code: errCodeInvalidVpcRange, message: restricted},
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

func TestAssociateVpcCidrBlock_Restrictions(t *testing.T) {
	t.Parallel()

	const (
		private172   = "172.16.0.0/16"
		shared       = "100.64.0.0/16"
		benchmarking = "198.19.0.0/16"
	)

	tests := []struct {
		primary, block string
		allowed        bool
	}{
		{primary: cidrTenSlash16, block: "10.3.0.0/16", allowed: true},
		{primary: cidrTenSlash16, block: private172},
		{primary: cidrTenSlash16, block: shared, allowed: true},
		{primary: cidrTenSlash16, block: benchmarking},
		// Not beside a block of 10.0.0.0/15.
		{primary: "10.1.64.0/18", block: cidrTenSlash16},
		{primary: "10.3.0.0/16", block: cidrTenSlash16, allowed: true},
		{primary: private172, block: "172.20.0.0/16", allowed: true},
		{primary: private172, block: "172.31.0.0/16"},
		{primary: private172, block: cidrTenSlash16},
		{primary: "192.168.0.0/20", block: "192.168.16.0/20", allowed: true},
		{primary: "192.168.0.0/20", block: private172},
		{primary: shared, block: cidrTenSlash16},
		{primary: shared, block: "203.0.113.0/24", allowed: true},
		{primary: benchmarking, block: shared, allowed: true},
		{primary: benchmarking, block: "192.168.0.0/16"},
	}

	for _, tt := range tests {
		t.Run(tt.primary+" "+tt.block, func(t *testing.T) {
			t.Parallel()

			store, vpcID := newSubnetTestVpc(t, tt.primary)

			_, err := store.AssociateVpcCidrBlock(t.Context(), vpcID, tt.block)
			if tt.allowed != (err == nil) {
				t.Errorf("error = %v, want allowed %t", err, tt.allowed)
			}
		})
	}
}

func TestDisassociateVpcCidrBlock(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.153.0.0/16")
	id := associate(t, store, vpcID, "10.154.0.0/16")
	// The VPC has no other route table.
	tables, err := store.DescribeRouteTables(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	tableID := tables[0].RouteTableID

	w := queryEC2(t, New(store).DisassociateVpcCidrBlock, map[string]string{paramAssociationID: id})
	assertEC2OK(t, w)

	item := "<vpcId>" + vpcID + "</vpcId><cidrBlockAssociation><associationId>" + id +
		"</associationId><cidrBlock>10.154.0.0/16</cidrBlock><cidrBlockState><state>disassociating</state>" +
		"</cidrBlockState></cidrBlockAssociation>"
	if !strings.Contains(w.Body.String(), item) {
		t.Errorf("response = %s, want %s", w.Body, item)
	}

	// AWS goes on listing the block it let go of.
	want := []string{"10.153.0.0/16 associated", "10.154.0.0/16 disassociated"}
	if got := associationStates(t, store, vpcID); !slices.Equal(got, want) {
		t.Errorf("associations = %v, want %v", got, want)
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

func TestDisassociateVpcCidrBlock_Errors(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.155.0.0/16")
	primary := describeVpc(t, store, vpcID).CidrBlockAssociations[0].AssociationID
	used := associate(t, store, vpcID, "10.156.0.0/16")
	gone := associate(t, store, vpcID, "10.157.0.0/16")
	createTestSubnet(t, store, vpcID, "10.156.1.0/24")

	if _, _, err := store.DisassociateVpcCidrBlock(t.Context(), gone); err != nil {
		t.Fatal(err)
	}

	tests := []struct{ name, id, code, message string }{
		{
			name: "primary", id: primary, code: errCodeOperationNotPermitted,
			message: "The vpc CIDR block with association ID " + primary +
				" may not be disassociated. It is the primary IPv4 CIDR block of the VPC",
		},
		{
			name: "holds a subnet", id: used, code: "InvalidCidrBlock.InUse",
			message: "The vpc " + vpcID + " currently has a subnet within CIDR block 10.156.0.0/16",
		},
		{name: "unknown association", id: "vpc-cidr-assoc-0", code: "InvalidVpcCidrBlockAssociationID.NotFound", message: "does not exist"},
		{name: "already gone", id: gone, code: "InvalidVpcCidrBlockAssociationID.NotFound", message: "does not exist"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := queryEC2(t, New(store).DisassociateVpcCidrBlock, map[string]string{paramAssociationID: tt.id})
			assertEC2Error(t, w, tt.code)

			if !strings.Contains(w.Body.String(), tt.message) {
				t.Errorf("response = %s, want a message with %q", w.Body, tt.message)
			}
		})
	}
}

func TestDescribeVpcs_CidrBlockAssociationFilters(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "10.158.0.0/16")
	id := associate(t, store, vpcID, "10.159.0.0/16")
	gone := associate(t, store, vpcID, "10.160.0.0/16")

	if _, _, err := store.DisassociateVpcCidrBlock(t.Context(), gone); err != nil {
		t.Fatal(err)
	}

	const byID = "cidr-block-association.association-id"

	tests := []struct {
		name, value string
		found       bool
	}{
		{name: byID, value: id, found: true},
		{name: byID, value: gone, found: true},
		{name: byID, value: "vpc-cidr-assoc-0"},
		{name: "cidr-block-association.cidr-block", value: "10.159.0.0/16", found: true},
		{name: "cidr-block-association.state", value: "disassociated", found: true},
		{name: "cidr-block-association.state", value: "failed"},
		// "cidr" names the primary block only.
		{name: "cidr", value: "10.159.0.0/16"},
	}

	for _, tt := range tests {
		t.Run(tt.name+" "+tt.value, func(t *testing.T) {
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

		if got := associationStates(t, loaded, vpcID); !slices.Equal(got, []string{"10.161.0.0/16 associated"}) {
			t.Fatalf("associations = %v", got)
		}

		ids = append(ids, loaded.Vpcs[vpcID].CidrBlockAssociations[0].AssociationID)
	}

	// Terraform keeps the ID, so it must not differ between loads.
	if ids[0] != ids[1] {
		t.Errorf("association IDs = %v, want the same one", ids)
	}
}
