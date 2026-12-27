package ec2

import (
	"encoding/json"
	"slices"
	"testing"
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

// A NAT gateway or an egress-only internet gateway named as the gateway is
// reported under its own attribute, as EC2 does.
func TestRouteTargetParameters_GatewayOfAnotherKind(t *testing.T) {
	t.Parallel()

	for gateway, want := range map[string]RouteTarget{
		"nat-0a":  {NatGatewayID: "nat-0a"},
		"eigw-0a": {EgressOnlyInternetGatewayID: "eigw-0a"},
		"igw-0a":  {GatewayID: "igw-0a"},
		"vgw-0a":  {GatewayID: "vgw-0a"},
		"local":   {GatewayID: "local"},
	} {
		params := RouteTargetParameters{RouteTarget: RouteTarget{GatewayID: gateway}}
		if got := params.target(); got != want {
			t.Errorf("target of gateway %s = %+v, want %+v", gateway, got, want)
		}
	}
}

// mainRouteTables returns the main route tables of the VPC.
func mainRouteTables(store *MemoryStorage, vpcID string) []*RouteTable {
	var out []*RouteTable

	for _, rt := range store.RouteTables {
		if rt.VpcID == vpcID && rt.isMain() {
			out = append(out, rt)
		}
	}

	return out
}

func TestMemoryStorage_UnmarshalJSON_MainRouteTable(t *testing.T) {
	t.Parallel()

	// vpc-1 was stored without a main route table, vpc-2 with one.
	const state = `{
		"vpcs": {
			"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"},
			"vpc-2": {"VpcID": "vpc-2", "CidrBlock": "10.2.0.0/16"}
		},
		"routeTables": {"rtb-2": {"RouteTableID": "rtb-2", "VpcID": "vpc-2", "Associations": [
			{"RouteTableAssociationID": "rtbassoc-2", "RouteTableID": "rtb-2", "Main": true}
		]}}
	}`

	store := loadState(t, state)

	if got := mainRouteTables(store, "vpc-2"); len(got) != 1 || got[0].RouteTableID != "rtb-2" {
		t.Fatalf("main route tables of vpc-2 = %+v, want rtb-2 alone", got)
	}

	got := mainRouteTables(store, "vpc-1")
	if len(got) != 1 || !slices.Equal(got[0].Routes, []Route{localRoute("10.1.0.0/16")}) {
		t.Fatalf("main route tables of vpc-1 = %+v, want one with the local route", got)
	}

	// The IDs do not depend on the state having been saved after a load.
	again := mainRouteTables(loadState(t, state), "vpc-1")
	if again[0].RouteTableID != got[0].RouteTableID ||
		again[0].Associations[0].RouteTableAssociationID != got[0].Associations[0].RouteTableAssociationID {
		t.Fatalf("IDs changed between loads: %+v, then %+v", got[0], again[0])
	}
}

func TestMemoryStorage_UnmarshalJSON_LocalRouteReplaced(t *testing.T) {
	t.Parallel()

	// A route to the VPC's CIDR block could be created beside the local route,
	// and a route elsewhere could be given the target "local".
	store := loadState(t, `{
		"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
		"routeTables": {"rtb-1": {"RouteTableID": "rtb-1", "VpcID": "vpc-1", "Routes": [
			{"DestinationCidrBlock": "local", "GatewayID": "local", "State": "active"},
			{"DestinationCidrBlock": "10.1.0.0/16", "NatGatewayID": "nat-2", "State": "active"},
			{"DestinationCidrBlock": "192.0.2.0/24", "GatewayID": "local", "State": "active"}
		]}}
	}`)

	want := []Route{
		{DestinationCidrBlock: "10.1.0.0/16", RouteTarget: RouteTarget{NatGatewayID: "nat-2"}, State: routeStateActive, Origin: routeOriginCreateRouteTable},
		{DestinationCidrBlock: "192.0.2.0/24", RouteTarget: RouteTarget{GatewayID: localGatewayID}, State: routeStateActive, Origin: routeOriginCreateRoute},
	}

	if got := store.RouteTables["rtb-1"].Routes; !slices.Equal(got, want) {
		t.Fatalf("routes = %+v, want %+v", got, want)
	}
}

func TestMemoryStorage_UnmarshalJSON_Associations(t *testing.T) {
	t.Parallel()

	// subnet-1 is associated three times, once with a table of another VPC,
	// and subnet-gone was deleted.
	const state = `{
		"vpcs": {
			"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"},
			"vpc-2": {"VpcID": "vpc-2", "CidrBlock": "10.2.0.0/16"}
		},
		"subnets": {
			"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1"},
			"subnet-2": {"SubnetID": "subnet-2", "VpcID": "vpc-1"}
		},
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

	want := map[string][]string{"rtb-1": nil, "rtb-2": {"rtbassoc-b", "rtbassoc-d"}, "rtb-3": nil}
	store := loadState(t, state)

	for id, ids := range want {
		var got []string

		for _, a := range store.RouteTables[id].Associations {
			got = append(got, a.RouteTableAssociationID)
		}

		if !slices.Equal(got, ids) {
			t.Errorf("associations of %s = %v, want %v", id, got, ids)
		}
	}
}

func TestMemoryStorage_UnmarshalJSON_Routes(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{
		"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
		"routeTables": {"rtb-1": {"RouteTableID": "rtb-1", "VpcID": "vpc-1", "Routes": [
			{"DestinationCidrBlock": "local", "GatewayID": "local", "State": "active"},
			{"DestinationCidrBlock": "0.0.0.0/0", "GatewayID": "igw-1", "State": "active"},
			{"DestinationCidrBlock": "192.0.2.0/24", "NatGatewayID": "nat-1", "State": "active"}
		]}}
	}`)

	want := []Route{
		localRoute("10.1.0.0/16"),
		{DestinationCidrBlock: "0.0.0.0/0", RouteTarget: RouteTarget{GatewayID: "igw-1"}, State: routeStateActive, Origin: routeOriginCreateRoute},
		{DestinationCidrBlock: "192.0.2.0/24", RouteTarget: RouteTarget{NatGatewayID: "nat-1"}, State: routeStateActive, Origin: routeOriginCreateRoute},
	}

	if got := store.RouteTables["rtb-1"].Routes; !slices.Equal(got, want) {
		t.Fatalf("routes = %+v, want %+v", got, want)
	}
}
