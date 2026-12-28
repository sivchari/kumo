package ec2

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

const (
	paramRouteTableID = "RouteTableId"
	paramGatewayID    = "GatewayId"
	routeTestGateway  = "igw-route-test"
)

// queryEC2 calls the handler the way the query dispatcher does, with the
// parameters both as the form and as the JSON body.
func queryEC2(t *testing.T, handler http.HandlerFunc, params map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader(body))
	r.Form = url.Values{}

	for name, value := range params {
		r.Form.Set(name, value)
	}

	w := httptest.NewRecorder()
	handler(w, r)

	return w
}

// newRouteTestService returns a service with one route table in a VPC.
func newRouteTestService(t *testing.T, vpcCIDR string) (*Service, *MemoryStorage, string) {
	t.Helper()

	store := NewMemoryStorage()

	vpc, err := store.CreateVpc(t.Context(), &CreateVpcRequest{CidrBlock: vpcCIDR})
	if err != nil {
		t.Fatal(err)
	}

	table, err := store.CreateRouteTable(t.Context(), &CreateRouteTableRequest{VpcID: vpc.VpcID})
	if err != nil {
		t.Fatal(err)
	}

	return New(store), store, table.RouteTableID
}

// createdDestinations returns the destinations of the routes of the table
// except the local one.
func createdDestinations(t *testing.T, store *MemoryStorage, tableID string) []string {
	t.Helper()

	store.mu.RLock()
	defer store.mu.RUnlock()

	var out []string

	routes := store.RouteTables[tableID].Routes
	for i := range routes {
		if routes[i].Origin != routeOriginCreateRouteTable {
			out = append(out, routes[i].destination())
		}
	}

	return out
}

func assertEC2Error(t *testing.T, w *httptest.ResponseRecorder, code string) {
	t.Helper()

	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "<Code>"+code+"</Code>") {
		t.Errorf("response = %d %s, want %s", w.Code, w.Body, code)
	}
}

func assertEC2OK(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()

	if w.Code != http.StatusOK {
		t.Errorf("response = %d %s, want success", w.Code, w.Body)
	}
}

func TestRouteDestination_NotIPv4(t *testing.T) {
	t.Parallel()

	const block = "2001:db8::/64"

	svc, store, tableID := newRouteTestService(t, cidrTenSlash16)

	assertEC2OK(t, queryEC2(t, svc.CreateRoute, map[string]string{
		paramRouteTableID: tableID, destinationIPv6CIDRParameter: block, paramGatewayID: routeTestGateway,
	}))

	handlers := map[string]http.HandlerFunc{
		"CreateRoute":  svc.CreateRoute,
		"ReplaceRoute": svc.ReplaceRoute,
		"DeleteRoute":  svc.DeleteRoute,
	}

	for name, handler := range handlers {
		for _, destination := range []string{block, "10.1.0.0", "10.1.0.0/33", "anywhere"} {
			t.Run(name+" "+destination, func(t *testing.T) {
				assertEC2Error(t, queryEC2(t, handler, map[string]string{
					paramRouteTableID: tableID, destinationCIDRParameter: destination, paramGatewayID: "igw-other",
				}), errInvalidParameter)
			})
		}
	}

	if got := createdDestinations(t, store, tableID); !slices.Equal(got, []string{block}) {
		t.Errorf("destinations = %v, want the IPv6 route alone", got)
	}
}

func TestRouteDestination_IPv4Masked(t *testing.T) {
	t.Parallel()

	const (
		given  = "10.1.0.18/24"
		masked = "10.1.0.0/24"
	)

	svc, store, tableID := newRouteTestService(t, cidrTenSlash16)
	route := func(destination string) map[string]string {
		return map[string]string{
			paramRouteTableID: tableID, destinationCIDRParameter: destination, paramGatewayID: routeTestGateway,
		}
	}

	assertEC2OK(t, queryEC2(t, svc.CreateRoute, route(given)))

	if got := createdDestinations(t, store, tableID); !slices.Equal(got, []string{masked}) {
		t.Errorf("destinations = %v, want %s", got, masked)
	}

	assertEC2Error(t, queryEC2(t, svc.CreateRoute, route(masked)), errCodeRouteAlreadyExists)
	assertEC2OK(t, queryEC2(t, svc.ReplaceRoute, route("10.1.0.99/24")))
	assertEC2OK(t, queryEC2(t, svc.DeleteRoute, route(given)))

	if got := createdDestinations(t, store, tableID); len(got) != 0 {
		t.Errorf("destinations = %v, want none", got)
	}
}

// Snapshots from before blocks were masked hold destinations, and the CIDR
// blocks of VPCs, as they were given.
func TestRouteDestination_UnmaskedInStorage(t *testing.T) {
	t.Parallel()

	const given = "172.16.5.18/24"

	svc, store, tableID := newRouteTestService(t, "10.2.0.0/16")

	// An old VPC and its local route name the block with the host bits.
	table := store.RouteTables[tableID]
	store.Vpcs[table.VpcID].CidrBlock = "10.2.0.18/16"
	table.Routes[0].DestinationCidrBlock = "10.2.0.18/16"

	for _, destination := range []string{given, "2001:db8:1::/64"} {
		// An IPv6 block could be given as the IPv4 destination then.
		if err := store.CreateRoute(t.Context(), &CreateRouteRequest{
			RouteTableID:          tableID,
			DestinationCidrBlock:  destination,
			RouteTargetParameters: RouteTargetParameters{RouteTarget: RouteTarget{GatewayID: routeTestGateway}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	params := map[string]string{paramRouteTableID: tableID, destinationCIDRParameter: given}

	assertEC2OK(t, queryEC2(t, svc.ReplaceRoute, map[string]string{
		paramRouteTableID: tableID, destinationCIDRParameter: "10.2.0.0/16", paramGatewayID: localGatewayID,
	}))
	assertEC2Error(t, queryEC2(t, svc.CreateRoute, map[string]string{
		paramRouteTableID: tableID, destinationCIDRParameter: "172.16.5.0/24", paramGatewayID: routeTestGateway,
	}), errCodeRouteAlreadyExists)
	assertEC2OK(t, queryEC2(t, svc.DeleteRoute, params))
	assertEC2OK(t, queryEC2(t, svc.DeleteRoute, map[string]string{
		paramRouteTableID: tableID, destinationIPv6CIDRParameter: "2001:db8:1::/64",
	}))

	if got := createdDestinations(t, store, tableID); len(got) != 0 {
		t.Errorf("destinations = %v, want none", got)
	}
}
