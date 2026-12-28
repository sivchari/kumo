package ec2

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The route tables the states below name.
const (
	firstTable  = "rtb-1"
	secondTable = "rtb-2"
)

// loadState returns a storage holding the persisted state.
func loadState(t *testing.T, state string) *MemoryStorage {
	t.Helper()

	store := NewMemoryStorage()
	if err := json.Unmarshal([]byte(state), store); err != nil {
		t.Fatalf("load state: %v", err)
	}

	return store
}

// reload returns the storage that reads what the given one stores.
func reload(t *testing.T, store *MemoryStorage) *MemoryStorage {
	t.Helper()

	data, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}

	return loadState(t, string(data))
}

// TestRestart checks, one rule a row, what loading a stored state restores,
// repairs and keeps.
func TestRestart(t *testing.T) {
	t.Parallel()

	rules := []struct {
		name  string
		state string
		check func(t *testing.T, store *MemoryStorage)
	}{
		{"reservations hold the instances themselves", reservationState, checkReservations},
		{"instances give up the public addresses they lost", addressState, checkStaleAddresses},
		{"a public address is assigned again after an elastic one", addressState, checkAutoAssign},
		{"VPCs get one main route table", mainTableState, checkMainRouteTable},
		{"routes take the current form", oldRouteState, checkRoutes},
		{"a subnet keeps one route table", associationState, checkAssociations},
		{"routes to deleted targets stay blackholes", routeTargetState, checkRouteStates},
		{"VPCs get a default network ACL", subnetState, checkDefaultNetworkACL},
		{"a stored network ACL keeps its subnets", customACLState, checkCustomNetworkACL},
		{"VPCs get a default security group", vpcState, checkDefaultGroup},
		{"a group named default becomes the default", namedDefaultState, checkNamedDefault},
		{"NAT gateways get their interface", natState, checkNatInterface},
		{"free addresses are counted again", countState, checkFreeAddresses},
		{"old destinations still name their routes", unmaskedState, checkUnmaskedDestinations},
		{"an exact group name wins", caseState, checkGroupNames},
		{"everything newer than the state exists", `{"launchTemplates": {"lt-1": {}}}`, checkNoNil},
		{"authorized rules keep their IDs and tags", `{}`, checkRulesKept},
	}

	for _, rule := range rules {
		t.Run(rule.name, func(t *testing.T) {
			t.Parallel()

			rule.check(t, loadState(t, rule.state))
		})
	}
}

const reservationState = `{
	"instances": {"i-00000001": {"InstanceID": "i-00000001", "State": {"Code": 16, "Name": "running"}}},
	"reservations": {"r-1": {"ReservationID": "r-1", "Instances": [{"InstanceID": "i-00000001", "State": {"Code": 16}}]}}
}`

func checkReservations(t *testing.T, store *MemoryStorage) {
	t.Helper()

	if _, err := store.StopInstances(t.Context(), []string{"i-00000001"}); err != nil {
		t.Fatal(err)
	}

	got, err := store.DescribeInstances(t.Context(), nil)
	if err != nil || len(got) != 1 || got[0].Instances[0].State.Code != InstanceStateStopped {
		t.Errorf("reservations = %+v, %v; want the stopped instance", got, err)
	}
}

// addressState holds instances stored before kumo recorded whether EC2 assigned
// their public address.
const addressState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.0.0.0/16"}},
	"subnets": {"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1", "CidrBlock": "10.0.1.0/24"}},
	"instances": {
		"i-run": {"InstanceID": "i-run", "SubnetID": "subnet-1", "VpcID": "vpc-1", "PublicIPAddress": "52.0.0.1", "State": {"Code": 16}},
		"i-stop": {"InstanceID": "i-stop", "PublicIPAddress": "52.0.0.2", "State": {"Code": 80}},
		"i-elastic": {"InstanceID": "i-elastic", "PublicIPAddress": "52.0.0.3", "State": {"Code": 80}},
		"i-gone": {"InstanceID": "i-gone", "PublicIPAddress": "52.0.0.4", "State": {"Code": 48}}
	},
	"addresses": {"eipalloc-1": {"AllocationID": "eipalloc-1", "PublicIP": "52.0.0.3", "InstanceID": "i-elastic"}}
}`

func checkStaleAddresses(t *testing.T, store *MemoryStorage) {
	t.Helper()

	got := map[string]string{}
	for id, inst := range store.Instances {
		got[id] = inst.PublicIPAddress
	}

	want := map[string]string{"i-run": "52.0.0.1", "i-stop": "", "i-elastic": "52.0.0.3", "i-gone": ""}
	if !maps.Equal(got, want) {
		t.Errorf("public addresses = %v, want %v", got, want)
	}
}

func checkAutoAssign(t *testing.T, store *MemoryStorage) {
	t.Helper()

	ctx := context.Background()

	addr, err := store.AllocateAddress(ctx, &AllocateAddressRequest{})
	if err != nil {
		t.Fatal(err)
	}

	association, err := store.AssociateAddress(ctx, &AssociateAddressRequest{AllocationID: addr.AllocationID, InstanceID: "i-run"})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.DisassociateAddress(ctx, association, ""); err != nil {
		t.Fatal(err)
	}

	if got := store.Instances["i-run"].PublicIPAddress; got == "" || got == "52.0.0.1" {
		t.Errorf("public address = %q, want a new one", got)
	}
}

// mainTableState holds vpc-1 without a main route table and vpc-2 with one.
const mainTableState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}, "vpc-2": {"VpcID": "vpc-2", "CidrBlock": "10.2.0.0/16"}},
	"routeTables": {"rtb-2": {"RouteTableID": "rtb-2", "VpcID": "vpc-2", "Associations": [
		{"RouteTableAssociationID": "rtbassoc-2", "RouteTableID": "rtb-2", "Main": true}
	]}}
}`

func checkMainRouteTable(t *testing.T, store *MemoryStorage) {
	t.Helper()

	mainTables := func(s *MemoryStorage, vpcID string) (out []*RouteTable) {
		for _, rt := range s.RouteTables {
			if rt.VpcID == vpcID && rt.isMain() {
				out = append(out, rt)
			}
		}

		return out
	}

	kept, added := mainTables(store, "vpc-2"), mainTables(store, "vpc-1")
	if len(kept) != 1 || kept[0].RouteTableID != secondTable || len(added) != 1 ||
		!slices.Equal(added[0].Routes, []Route{localRoute("10.1.0.0/16")}) {
		t.Fatalf("main route tables = %+v, %+v; want rtb-2 and a new one with the local route", kept, added)
	}

	// The IDs do not depend on the state having been saved after a load.
	again := mainTables(loadState(t, mainTableState), "vpc-1")[0]
	if again.RouteTableID != added[0].RouteTableID ||
		again.Associations[0].RouteTableAssociationID != added[0].Associations[0].RouteTableAssociationID {
		t.Errorf("IDs changed between loads: %+v, then %+v", added[0], again)
	}
}

// oldRouteState holds routes without an origin, and a route to the VPC's block
// beside the local route.
const oldRouteState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}, "vpc-2": {"VpcID": "vpc-2", "CidrBlock": "10.2.0.0/16"}},
	"routeTables": {
		"rtb-1": {"RouteTableID": "rtb-1", "VpcID": "vpc-1", "Routes": [
			{"DestinationCidrBlock": "local", "GatewayID": "local", "State": "active"},
			{"DestinationCidrBlock": "0.0.0.0/0", "GatewayID": "igw-1", "State": "active"}
		]},
		"rtb-2": {"RouteTableID": "rtb-2", "VpcID": "vpc-2", "Routes": [
			{"DestinationCidrBlock": "local", "GatewayID": "local", "State": "active"},
			{"DestinationCidrBlock": "10.2.0.0/16", "NatGatewayID": "nat-2", "State": "active"},
			{"DestinationCidrBlock": "192.0.2.0/24", "GatewayID": "local", "State": "active"}
		]}
	}
}`

func checkRoutes(t *testing.T, store *MemoryStorage) {
	t.Helper()

	created := func(destination string, target RouteTarget) Route {
		return Route{DestinationCidrBlock: destination, RouteTarget: target, State: routeStateActive, Origin: routeOriginCreateRoute}
	}
	replaced := created("10.2.0.0/16", RouteTarget{NatGatewayID: "nat-2"})
	replaced.Origin = routeOriginCreateRouteTable

	for id, want := range map[string][]Route{
		firstTable:  {localRoute("10.1.0.0/16"), created("0.0.0.0/0", RouteTarget{GatewayID: "igw-1"})},
		secondTable: {replaced, created("192.0.2.0/24", RouteTarget{GatewayID: localGatewayID})},
	} {
		if got := store.RouteTables[id].Routes; !slices.Equal(got, want) {
			t.Errorf("routes of %s = %+v, want %+v", id, got, want)
		}
	}
}

// associationState holds a subnet associated three times, once with a table of
// another VPC, and an association of a deleted subnet.
const associationState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}, "vpc-2": {"VpcID": "vpc-2", "CidrBlock": "10.2.0.0/16"}},
	"subnets": {"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1"}, "subnet-2": {"SubnetID": "subnet-2", "VpcID": "vpc-1"}},
	"routeTables": {
		"rtb-1": {"RouteTableID": "rtb-1", "VpcID": "vpc-1", "Associations": [
			{"RouteTableAssociationID": "rtbassoc-c", "SubnetID": "subnet-1"},
			{"RouteTableAssociationID": "rtbassoc-gone", "SubnetID": "subnet-gone"}
		]},
		"rtb-2": {"RouteTableID": "rtb-2", "VpcID": "vpc-1", "Associations": [
			{"RouteTableAssociationID": "rtbassoc-b", "SubnetID": "subnet-1"},
			{"RouteTableAssociationID": "rtbassoc-d", "SubnetID": "subnet-2"}
		]},
		"rtb-3": {"RouteTableID": "rtb-3", "VpcID": "vpc-2", "Associations": [
			{"RouteTableAssociationID": "rtbassoc-a", "SubnetID": "subnet-1"}
		]}
	}
}`

func checkAssociations(t *testing.T, store *MemoryStorage) {
	t.Helper()

	for id, want := range map[string][]string{firstTable: nil, secondTable: {"rtbassoc-b", "rtbassoc-d"}, "rtb-3": nil} {
		var got []string
		for _, a := range store.RouteTables[id].Associations {
			got = append(got, a.RouteTableAssociationID)
		}

		if !slices.Equal(got, want) {
			t.Errorf("associations of %s = %v, want %v", id, got, want)
		}
	}
}

// routeTargetState holds one route for each kind of target, named by its
// destination.
const routeTargetState = `{
	"routeTables": {"rtb-1": {"RouteTableID": "rtb-1", "VpcID": "vpc-1", "Routes": [
		{"DestinationCidrBlock": "nat", "NatGatewayId": "nat-gone", "State": "active"},
		{"DestinationCidrBlock": "nat-as-gateway", "GatewayId": "nat-gone", "State": "active"},
		{"DestinationCidrBlock": "endpoint", "GatewayId": "vpce-1", "State": "active"},
		{"DestinationCidrBlock": "instance", "InstanceId": "i-gone", "State": "active"},
		{"DestinationCidrBlock": "attached", "GatewayId": "igw-1", "State": "active"},
		{"DestinationCidrBlock": "detached", "GatewayId": "igw-2", "State": "active"},
		{"DestinationCidrBlock": "eni", "NetworkInterfaceId": "eni-1", "State": "active"},
		{"DestinationCidrBlock": "gateway", "GatewayId": "igw-3", "State": "active"},
		{"DestinationCidrBlock": "unknown", "NetworkInterfaceId": "eni-never", "State": "active"}
	]}},
	"natGateways": {"nat-gone": {"NatGatewayID": "nat-gone", "State": "deleted"}},
	"instances": {"i-gone": {"InstanceID": "i-gone", "State": {"Code": 48, "Name": "terminated"}}},
	"internetGateways": {
		"igw-1": {"InternetGatewayID": "igw-1", "Attachments": [{"VpcID": "vpc-1"}]},
		"igw-2": {"InternetGatewayID": "igw-2", "Attachments": [{"VpcID": "vpc-2"}]},
		"igw-3": {"InternetGatewayID": "igw-3"}
	},
	"networkInterfaces": {"eni-1": {"NetworkInterfaceID": "eni-1"}},
	"vpcEndpoints": {"vpce-1": {"VpcEndpointID": "vpce-1", "VpcID": "vpc-1"}}
}`

// checkRouteStates deletes targets and checks that their routes stay
// blackholes after another restart, while IDs kumo never held stay reachable.
func checkRouteStates(t *testing.T, store *MemoryStorage) {
	t.Helper()

	ctx := t.Context()

	if missing := store.DeleteVpcEndpoints(ctx, []string{"vpce-1"}); len(missing) != 0 {
		t.Fatalf("missing endpoints = %v", missing)
	}

	if err := store.DeleteNetworkInterface(ctx, "eni-1"); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteInternetGateway(ctx, "igw-3"); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"nat": routeStateBlackhole, "nat-as-gateway": routeStateBlackhole, "endpoint": routeStateBlackhole,
		"instance": routeStateBlackhole, "attached": routeStateActive, "detached": routeStateBlackhole,
		"eni": routeStateBlackhole, "gateway": routeStateBlackhole, "unknown": routeStateActive,
	}

	for _, s := range []*MemoryStorage{store, reload(t, store)} {
		tables, err := s.DescribeRouteTables(ctx, []string{firstTable})
		if err != nil {
			t.Fatal(err)
		}

		got := map[string]string{}
		for i := range tables[0].Routes {
			got[tables[0].Routes[i].DestinationCidrBlock] = tables[0].Routes[i].State
		}

		if !maps.Equal(got, want) {
			t.Errorf("states = %v, want %v", got, want)
		}
	}
}

const subnetState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
	"subnets": {
		"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1", "CidrBlock": "10.1.1.0/24"},
		"subnet-2": {"SubnetID": "subnet-2", "VpcID": "vpc-1", "CidrBlock": "10.1.2.0/24"}
	}
}`

func associatedSubnets(acl *NetworkACL) []string {
	ids := make([]string, 0, len(acl.Associations))
	for _, a := range acl.Associations {
		ids = append(ids, a.SubnetID)
	}

	slices.Sort(ids)

	return ids
}

func checkDefaultNetworkACL(t *testing.T, store *MemoryStorage) {
	t.Helper()

	acl := store.defaultNetworkACLLocked("vpc-1")
	// An allow and a deny rule in each direction.
	if acl == nil || len(acl.Entries) != 4 || !slices.Equal(associatedSubnets(acl), []string{"subnet-1", "subnet-2"}) {
		t.Fatalf("default network ACL = %+v, want four entries and both subnets", acl)
	}

	again := loadState(t, subnetState).defaultNetworkACLLocked("vpc-1")
	for _, a := range acl.Associations {
		if again.NetworkACLID != acl.NetworkACLID || !slices.Contains(again.Associations, a) {
			t.Errorf("association %+v changed between loads: %+v", a, again.Associations)
		}
	}
}

const customACLState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
	"subnets": {"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1", "CidrBlock": "10.1.1.0/24"}},
	"networkAcls": {
		"acl-default": {"NetworkACLID": "acl-default", "VpcID": "vpc-1", "IsDefault": true},
		"acl-mine": {"NetworkACLID": "acl-mine", "VpcID": "vpc-1", "Associations": [
			{"NetworkACLAssociationID": "aclassoc-1", "NetworkACLID": "acl-mine", "SubnetID": "subnet-1"}
		]}
	}
}`

func checkCustomNetworkACL(t *testing.T, store *MemoryStorage) {
	t.Helper()

	if len(store.NetworkACLs) != 2 || len(associatedSubnets(store.NetworkACLs["acl-default"])) != 0 ||
		!slices.Equal(associatedSubnets(store.NetworkACLs["acl-mine"]), []string{"subnet-1"}) {
		t.Errorf("network ACLs = %+v, want the stored two as they were", store.NetworkACLs)
	}
}

const vpcState = `{"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}}}`

// checkDefaultGroup checks the added group and that its ID and rule IDs are the
// same at every load.
func checkDefaultGroup(t *testing.T, store *MemoryStorage) {
	t.Helper()

	identity := func(s *MemoryStorage) []string {
		ids := make([]string, 0, 4*len(s.SecurityGroups))

		for _, sg := range s.SecurityGroups {
			if sg.VpcID != "vpc-1" || sg.GroupName != DefaultSecurityGroupName ||
				len(sg.IngressRules) != 1 || len(sg.EgressRules) != 1 {
				t.Fatalf("group = %+v, want the default group with its rules", sg)
			}

			self := sg.IngressRules[0].UserIDGroupPairs[0]
			ids = append(ids, sg.GroupID, self.GroupID, self.RuleID, sg.EgressRules[0].IPRanges[0].RuleID)
		}

		return ids
	}

	ids := identity(store)
	if len(ids) != 4 || ids[0] != ids[1] || ids[2] == "" || ids[3] == "" {
		t.Fatalf("IDs = %v, want one group allowing itself, with rule IDs", ids)
	}

	if again := identity(loadState(t, vpcState)); !slices.Equal(again, ids) {
		t.Errorf("IDs changed between loads: %v, then %v", ids, again)
	}
}

// namedDefaultState holds groups the user named "default", and one whose VPC is
// gone.
const namedDefaultState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
	"securityGroups": {
		"sg-b": {"GroupID": "sg-b", "GroupName": "default", "VpcID": "vpc-1"},
		"sg-a": {"GroupID": "sg-a", "GroupName": "default", "VpcID": "vpc-1"},
		"sg-orphan": {"GroupID": "sg-orphan", "GroupName": "default", "VpcID": "vpc-gone"}
	}
}`

// checkNamedDefault checks that the smallest ID is the default group of the VPC
// and the others are ordinary.
func checkNamedDefault(t *testing.T, store *MemoryStorage) {
	t.Helper()

	ctx := t.Context()

	if len(store.SecurityGroups) != 3 || store.DeleteSecurityGroup(ctx, "sg-a", "") == nil {
		t.Fatalf("groups = %v, want the stored ones with sg-a the default", store.SecurityGroups)
	}

	if store.DeleteVpc(ctx, "vpc-1") == nil {
		t.Fatal("the VPC was deleted with another group left in it")
	}

	for _, id := range []string{"sg-b", "sg-orphan"} {
		if err := store.DeleteSecurityGroup(ctx, id, ""); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.DeleteVpc(ctx, "vpc-1"); err != nil || len(store.SecurityGroups) != 0 {
		t.Errorf("DeleteVpc = %v, groups left %v; want the default group gone with it", err, store.SecurityGroups)
	}
}

// natState holds a public NAT gateway stored before it had a network interface.
const natState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
	"subnets": {"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1", "CidrBlock": "10.1.1.0/24", "AvailableIPAddressCount": 251}},
	"natGateways": {"nat-1": {"NatGatewayID": "nat-1", "SubnetID": "subnet-1", "VpcID": "vpc-1",
		"State": "available", "ConnectivityType": "public", "AllocationID": "eipalloc-1"}},
	"addresses": {"eipalloc-1": {"AllocationID": "eipalloc-1", "PublicIP": "52.0.0.7", "AssociationID": "eipassoc-1"}}
}`

func checkNatInterface(t *testing.T, store *MemoryStorage) {
	t.Helper()

	gateway := store.NatGateways["nat-1"]
	if store.NetworkInterfaces[gateway.NetworkInterfaceID] == nil || gateway.PrivateIPAddress != "10.1.1.4" {
		t.Fatalf("gateway = %+v, want an interface at 10.1.1.4", gateway)
	}

	addr := store.Addresses["eipalloc-1"]
	if addr.NetworkInterfaceID != gateway.NetworkInterfaceID || addr.AssociationID != "eipassoc-1" {
		t.Errorf("address = %+v, want it on the interface", addr)
	}

	if got := store.Subnets["subnet-1"].AvailableIPAddressCount; got != 250 {
		t.Errorf("free addresses = %d, want 250", got)
	}

	// The interface is not saved before the next change, so its ID must not
	// differ between loads.
	if again := loadState(t, natState).NatGateways["nat-1"]; again.NetworkInterfaceID != gateway.NetworkInterfaceID {
		t.Errorf("interface ID changed between loads: %s, then %s", gateway.NetworkInterfaceID, again.NetworkInterfaceID)
	}
}

// countState holds counts that ignore the interface in each subnet, two of them
// with blocks accepted before.
const countState = `{
	"subnets": {
		"small": {"SubnetID": "small", "CidrBlock": "10.1.1.0/28", "AvailableIPAddressCount": 250},
		"tiny": {"SubnetID": "tiny", "CidrBlock": "10.1.4.0/30", "AvailableIPAddressCount": 250},
		"broken": {"SubnetID": "broken", "CidrBlock": "not a block", "AvailableIPAddressCount": 250}
	},
	"networkInterfaces": {
		"eni-1": {"NetworkInterfaceID": "eni-1", "SubnetID": "small", "PrivateIPAddress": "10.1.1.4"},
		"eni-2": {"NetworkInterfaceID": "eni-2", "SubnetID": "tiny", "PrivateIPAddress": "10.1.4.1"}
	}
}`

func checkFreeAddresses(t *testing.T, store *MemoryStorage) {
	t.Helper()

	got := map[string]int{}
	for id, subnet := range store.Subnets {
		got[id] = subnet.AvailableIPAddressCount
	}

	if want := map[string]int{"small": 10, "tiny": 0, "broken": 250}; !maps.Equal(got, want) {
		t.Errorf("free addresses = %v, want %v", got, want)
	}
}

// unmaskedState holds blocks with host bits, which were stored as given.
const unmaskedState = `{
	"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.2.0.18/16"}},
	"routeTables": {"rtb-1": {"RouteTableID": "rtb-1", "VpcID": "vpc-1", "Routes": [
		{"DestinationCidrBlock": "10.2.0.18/16", "GatewayId": "local", "State": "active", "Origin": "CreateRouteTable"},
		{"DestinationCidrBlock": "172.16.5.18/24", "GatewayId": "igw-1", "State": "active", "Origin": "CreateRoute"},
		{"DestinationCidrBlock": "2001:db8:1::/64", "GatewayId": "igw-1", "State": "active", "Origin": "CreateRoute"}
	]}}
}`

func checkUnmaskedDestinations(t *testing.T, store *MemoryStorage) {
	t.Helper()

	svc := New(store)
	call := func(handler http.HandlerFunc, status int, params ...string) {
		t.Helper()

		// The server hands a handler the parameters as JSON and as a form.
		fields := map[string]string{"RouteTableId": firstTable}
		for i := 0; i < len(params); i += 2 {
			fields[params[i]] = params[i+1]
		}

		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader(body))

		req.Form = url.Values{}
		for name, value := range fields {
			req.Form.Set(name, value)
		}

		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != status {
			t.Errorf("%v: status %d %s, want %d", params, rec.Code, rec.Body, status)
		}
	}

	call(svc.ReplaceRoute, http.StatusOK, destinationCIDRParameter, "10.2.0.0/16", "GatewayId", localGatewayID)
	call(svc.CreateRoute, http.StatusBadRequest, destinationCIDRParameter, "172.16.5.0/24", "GatewayId", "igw-1")
	call(svc.DeleteRoute, http.StatusOK, destinationCIDRParameter, "172.16.5.18/24")
	call(svc.DeleteRoute, http.StatusOK, destinationIPv6CIDRParameter, "2001:db8:1::/64")

	if got := len(store.RouteTables[firstTable].Routes); got != 1 {
		t.Errorf("routes left = %d, want the local one", got)
	}
}

const caseState = `{"securityGroups": {
	"sg-b": {"GroupID": "sg-b", "GroupName": "cache"},
	"sg-a": {"GroupID": "sg-a", "GroupName": "Cache"}
}}`

func checkGroupNames(t *testing.T, store *MemoryStorage) {
	t.Helper()

	for name, want := range map[string]string{"cache": "sg-b", "Cache": "sg-a", "CACHE": "sg-a"} {
		got, err := store.DescribeSecurityGroups(t.Context(), nil, []string{name})
		if err != nil || len(got) != 1 || got[0].GroupID != want {
			t.Errorf("DescribeSecurityGroups(%q) = %v, %v; want %s", name, got, err, want)
		}
	}
}

func checkRulesKept(t *testing.T, store *MemoryStorage) {
	t.Helper()

	ctx := t.Context()

	sg, err := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{GroupName: "authorized", GroupDescription: "authorized"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.AuthorizeSecurityGroupRules(ctx, sg.GroupID, "", false, []IPPermission{{
		IPProtocol: "tcp", FromPort: 443, ToPort: 443, IPRanges: []IPRange{{CidrIP: "10.0.0.0/8", Description: "d"}},
	}}, []Tag{{Key: "Name", Value: "kept"}}); err != nil {
		t.Fatal(err)
	}

	rules := func(s *MemoryStorage) string {
		got, err := s.DescribeSecurityGroupRules(ctx)
		if err != nil {
			t.Fatal(err)
		}

		slices.SortFunc(got, func(a, b *SecurityGroupRule) int { return strings.Compare(a.RuleID, b.RuleID) })

		data, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}

		return string(data)
	}

	if before, after := rules(store), rules(reload(t, store)); after != before {
		t.Errorf("rules after a restart = %s, were %s", after, before)
	}
}

func checkNoNil(t *testing.T, store *MemoryStorage) {
	t.Helper()

	v := reflect.ValueOf(store).Elem()
	for i := range v.NumField() {
		if field := v.Field(i); field.Kind() == reflect.Map && field.IsNil() {
			t.Errorf("%s is nil", v.Type().Field(i).Name)
		}
	}

	if store.LaunchTemplates["lt-1"].Versions == nil {
		t.Error("the launch template has no versions map")
	}
}
