package ec2

import (
	"testing"
)

const (
	paramCidrBlock = "CidrBlock"
	paramVpcID     = "VpcId"
)

// cidrCases are the blocks CreateVpc and CreateSubnet treat alike. rangeCode
// is the code each of them answers for a block of a size AWS does not allow.
func cidrCases(rangeCode string) []struct {
	name, cidr, want, code string
} {
	return []struct{ name, cidr, want, code string }{
		{name: "canonical", cidr: "100.70.64.0/18", want: "100.70.64.0/18"},
		{name: "host bits", cidr: "100.70.0.18/18", want: "100.70.0.0/18"},
		{name: "largest", cidr: "100.70.9.9/16", want: "100.70.0.0/16"},
		{name: "smallest", cidr: "100.70.0.17/28", want: "100.70.0.16/28"},
		{name: "too large", cidr: "100.70.0.0/15", code: rangeCode},
		{name: "too small", cidr: "100.70.0.0/29", code: rangeCode},
		{name: "no netmask", cidr: "100.70.0.0", code: errInvalidParameter},
		{name: "netmask past the address", cidr: "100.70.0.0/33", code: errInvalidParameter},
		{name: "IPv6", cidr: "2001:db8::/24", code: errInvalidParameter},
		{name: "IPv4-mapped IPv6", cidr: "::ffff:100.70.0.0/24", code: errInvalidParameter},
	}
}

func TestCreateVpc_CidrBlock(t *testing.T) {
	t.Parallel()

	for _, tt := range cidrCases("InvalidVpc.Range") {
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

func TestCreateSubnet_CidrBlock(t *testing.T) {
	t.Parallel()

	for _, tt := range cidrCases("InvalidSubnet.Range") {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage()

			vpc, err := store.CreateVpc(t.Context(), &CreateVpcRequest{CidrBlock: "100.70.0.0/16"})
			if err != nil {
				t.Fatal(err)
			}

			w := queryEC2(t, New(store).CreateSubnet,
				map[string]string{paramVpcID: vpc.VpcID, paramCidrBlock: tt.cidr})

			subnets, err := store.DescribeSubnets(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}

			if tt.code != "" {
				assertEC2Error(t, w, tt.code)

				if len(subnets) != 0 {
					t.Errorf("a refused block created %d subnets", len(subnets))
				}

				return
			}

			assertEC2OK(t, w)

			if len(subnets) != 1 || subnets[0].CidrBlock != tt.want {
				t.Fatalf("subnets = %v, want one with %s", subnets, tt.want)
			}
		})
	}
}
