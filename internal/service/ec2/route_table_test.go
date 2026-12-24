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
