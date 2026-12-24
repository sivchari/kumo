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

func TestMemoryStorage_UnmarshalJSON_Routes(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{
		"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
		"routeTables": {"rtb-1": {"RouteTableID": "rtb-1", "VpcID": "vpc-1", "Routes": [
			{"DestinationCidrBlock": "local", "GatewayID": "local", "State": "active"},
			{"DestinationCidrBlock": "0.0.0.0/0", "GatewayID": "igw-1", "State": "active"}
		]}}
	}`)

	want := []Route{
		localRoute("10.1.0.0/16"),
		{DestinationCidrBlock: "0.0.0.0/0", GatewayID: "igw-1", State: routeStateActive, Origin: routeOriginCreateRoute},
	}

	if got := store.RouteTables["rtb-1"].Routes; !slices.Equal(got, want) {
		t.Fatalf("routes = %+v, want %+v", got, want)
	}
}
