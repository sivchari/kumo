package ec2

import (
	"slices"
	"strings"
	"testing"
)

// endpointFixture is a VPC with a gateway endpoint in a route table and an
// interface endpoint in a subnet.
type endpointFixture struct {
	subnetID     string
	routeTableID string
	freeAddrs    int
	gateway      *VpcEndpoint
	iface        *VpcEndpoint
}

func newEndpointFixture(t *testing.T, store *MemoryStorage) endpointFixture {
	t.Helper()

	ctx := t.Context()

	vpc, err := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	if err != nil {
		t.Fatal(err)
	}

	subnet, err := store.CreateSubnet(ctx, &CreateSubnetRequest{VpcID: vpc.VpcID, CidrBlock: "10.0.1.0/24"})
	if err != nil {
		t.Fatal(err)
	}

	routeTable, err := store.CreateRouteTable(ctx, &CreateRouteTableRequest{VpcID: vpc.VpcID})
	if err != nil {
		t.Fatal(err)
	}

	f := endpointFixture{subnetID: subnet.SubnetID, routeTableID: routeTable.RouteTableID, freeAddrs: subnet.AvailableIPAddressCount}

	f.gateway, err = store.CreateVpcEndpoint(ctx, &CreateVpcEndpointRequest{
		VpcID:           vpc.VpcID,
		ServiceName:     "com.amazonaws.us-east-1.s3",
		VpcEndpointType: vpcEndpointTypeGateway,
		Change:          VpcEndpointChange{AddRouteTableIDs: []string{f.routeTableID}},
	})
	if err != nil {
		t.Fatal(err)
	}

	f.iface, err = store.CreateVpcEndpoint(ctx, &CreateVpcEndpointRequest{
		VpcID:           vpc.VpcID,
		ServiceName:     "com.amazonaws.us-east-1.ssm",
		VpcEndpointType: vpcEndpointTypeInterface,
		Change:          VpcEndpointChange{AddSubnetIDs: []string{f.subnetID}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return f
}

// An endpoint keeps its route and interface across a restart, and deleting it
// after the restart takes both away.
func TestDeleteVpcEndpoints_AfterRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))
	f := newEndpointFixture(t, store)

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reloaded := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() {
		if err := reloaded.Close(); err != nil {
			t.Error(err)
		}
	})

	endpoints, err := reloaded.DescribeVpcEndpoints(ctx, []string{f.iface.VpcEndpointID})
	if err != nil {
		t.Fatal(err)
	}

	enis := endpoints[0].NetworkInterfaceIDs
	if !slices.Equal(enis, f.iface.NetworkInterfaceIDs) || len(enis) != 1 {
		t.Fatalf("network interfaces = %v, want %v", enis, f.iface.NetworkInterfaceIDs)
	}

	if err := reloaded.DeleteNetworkInterface(ctx, enis[0]); err == nil {
		t.Error("deleted the interface of an endpoint")
	}

	missing := reloaded.DeleteVpcEndpoints(ctx, []string{f.gateway.VpcEndpointID, f.iface.VpcEndpointID})
	if len(missing) != 0 {
		t.Errorf("missing = %v, want none", missing)
	}

	if got := reloaded.Subnets[f.subnetID].AvailableIPAddressCount; got != f.freeAddrs {
		t.Errorf("available addresses = %d, want %d", got, f.freeAddrs)
	}

	routes := reloaded.RouteTables[f.routeTableID].Routes
	if slices.ContainsFunc(routes, func(r Route) bool { return r.GatewayID == f.gateway.VpcEndpointID }) {
		t.Errorf("routes = %+v, want none to the endpoint", routes)
	}
}

// The China regions name some interface services "cn.com.amazonaws" and end
// their host names in amazonaws.com.cn.
func TestEndpointDNSEntries_China(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"cn.com.amazonaws.cn-north-1.ecr.api": "api.ecr.cn-north-1.amazonaws.com.cn",
		"com.amazonaws.cn-north-1.ssm":        "ssm.cn-north-1.amazonaws.com.cn",
	} {
		if err := checkEndpointService(vpcEndpointTypeInterface, name, "cn-north-1", "cn-north-1"); err != nil {
			t.Errorf("service %s: %v", name, err)

			continue
		}

		entries := endpointDNSEntries(&VpcEndpoint{
			VpcEndpointType: vpcEndpointTypeInterface,
			ServiceName:     name,
			ServiceRegion:   "cn-north-1",
			SubnetIDs:       []string{"subnet-0a"},
			PrivateDNS:      true,
		})

		if got := entries[1].DNSName; got != want {
			t.Errorf("private DNS name of %s = %s, want %s", name, got, want)
		}

		if got := entries[0].DNSName; !strings.HasSuffix(got, ".cn-north-1.vpce.amazonaws.com.cn") {
			t.Errorf("own DNS name of %s = %s", name, got)
		}
	}
}

// A snapshot without endpoints, or with a null map, loads and takes one.
func TestUnmarshalJSON_WithoutVpcEndpoints(t *testing.T) {
	t.Parallel()

	for _, snapshot := range []string{`{}`, `{"vpcEndpoints":null}`} {
		store := NewMemoryStorage()
		if err := store.UnmarshalJSON([]byte(snapshot)); err != nil {
			t.Fatal(err)
		}

		newEndpointFixture(t, store)
	}
}
