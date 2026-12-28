package ec2

import (
	"testing"
)

const (
	paramCidrBlock = "CidrBlock"
	paramVpcID     = "VpcId"
)

func TestCreateVpc_CidrBlock(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, cidr, want, code string }{
		{name: "host bits", cidr: "100.70.0.18/18", want: "100.70.0.0/18"},
		{name: "largest", cidr: "100.70.9.9/16", want: "100.70.0.0/16"},
		{name: "smallest", cidr: "100.70.0.17/28", want: "100.70.0.16/28"},
		{name: "too large", cidr: "100.70.0.0/15", code: "InvalidVpc.Range"},
		{name: "too small", cidr: "100.70.0.0/29", code: "InvalidVpc.Range"},
		{name: "no netmask", cidr: "100.70.0.0", code: errInvalidParameter},
		{name: "IPv4-mapped IPv6", cidr: "::ffff:100.70.0.0/24", code: errInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage()
			w := queryEC2(t, New(store).CreateVpc, map[string]string{paramCidrBlock: tt.cidr})

			vpcs, err := store.DescribeVpcs(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}

			if tt.code != "" {
				assertEC2Error(t, w, tt.code)

				if len(vpcs) != 0 {
					t.Errorf("a refused block created %d VPCs", len(vpcs))
				}

				return
			}

			assertEC2OK(t, w)

			if len(vpcs) != 1 || vpcs[0].CidrBlock != tt.want {
				t.Fatalf("VPCs = %v, want one with %s", vpcs, tt.want)
			}

			tables, err := store.DescribeRouteTables(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}

			if len(tables) != 1 || len(tables[0].Routes) != 1 || tables[0].Routes[0].DestinationCidrBlock != tt.want {
				t.Errorf("route tables = %v, want a local route to %s", tables, tt.want)
			}
		})
	}
}

// CreateSubnet reads its block the way CreateVpc does, and answers its own code
// for a size AWS does not allow.
func TestCreateSubnet_CidrBlock(t *testing.T) {
	t.Parallel()

	store, vpcID := newSubnetTestVpc(t, "100.70.0.0/16")
	svc := New(store)

	assertEC2Error(t, queryEC2(t, svc.CreateSubnet,
		map[string]string{paramVpcID: vpcID, paramCidrBlock: "100.70.0.0/29"}), "InvalidSubnet.Range")
	assertEC2OK(t, queryEC2(t, svc.CreateSubnet,
		map[string]string{paramVpcID: vpcID, paramCidrBlock: "100.70.0.18/24"}))

	subnets, err := store.DescribeSubnets(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(subnets) != 1 || subnets[0].CidrBlock != "100.70.0.0/24" {
		t.Errorf("subnets = %v, want one with 100.70.0.0/24", subnets)
	}
}
