package ec2

import (
	"encoding/json"
	"maps"
	"testing"
)

// routeStates returns the state of the routes of rtb-1 by destination.
func routeStates(t *testing.T, store *MemoryStorage) map[string]string {
	t.Helper()

	tables, err := store.DescribeRouteTables(t.Context(), []string{"rtb-1"})
	if err != nil {
		t.Fatal(err)
	}

	states := make(map[string]string, len(tables[0].Routes))
	for i := range tables[0].Routes {
		states[tables[0].Routes[i].DestinationCidrBlock] = tables[0].Routes[i].State
	}

	return states
}

// routeTargetsState is a stored state with one route for each kind of target,
// named by its destination.
const routeTargetsState = `{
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

// Deleted resources stay known to their routes, whether the stored state still
// holds them or not, and IDs that kumo never held stay reachable.
func TestRouteState_StoredTargets(t *testing.T) {
	t.Parallel()

	store := loadState(t, routeTargetsState)

	if missing := store.DeleteVpcEndpoints(t.Context(), []string{"vpce-1"}); len(missing) != 0 {
		t.Fatalf("missing endpoints = %v", missing)
	}

	if err := store.DeleteNetworkInterface(t.Context(), "eni-1"); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteInternetGateway(t.Context(), "igw-3"); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"nat":            routeStateBlackhole,
		"nat-as-gateway": routeStateBlackhole,
		"endpoint":       routeStateBlackhole,
		"instance":       routeStateBlackhole,
		"attached":       routeStateActive,
		"detached":       routeStateBlackhole,
		"eni":            routeStateBlackhole,
		"gateway":        routeStateBlackhole,
		"unknown":        routeStateActive,
	}

	if got := routeStates(t, store); !maps.Equal(got, want) {
		t.Errorf("states = %v, want %v", got, want)
	}

	data, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}

	if got := routeStates(t, loadState(t, string(data))); !maps.Equal(got, want) {
		t.Errorf("states after a restart = %v, want %v", got, want)
	}
}
