package ec2

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

const (
	raceRounds = 100

	cidrSubnet   = "10.0.1.0/24"
	changedValue = "changed"
)

// runConcurrently runs writer and reader against each other raceRounds times.
// It is only meaningful under -race: the reader touches every field of what the
// storage returned, as the handlers do once the storage lock is released.
func runConcurrently(writer, reader func(i int)) {
	var wg sync.WaitGroup

	wg.Go(func() {
		for i := range raceRounds {
			writer(i)
		}
	})

	wg.Go(func() {
		for i := range raceRounds {
			reader(i)
		}
	})

	wg.Wait()
}

// TestDescribeSecurityGroups_ConcurrentRuleChanges checks that a described
// security group does not share its rules with the stored one, which Authorize
// and Revoke mutate while the handler converts the result to XML.
func TestDescribeSecurityGroups_ConcurrentRuleChanges(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()

	sg, err := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{GroupName: "race", GroupDescription: "race"})
	if err != nil {
		t.Fatal(err)
	}

	perm := func(i int) []IPPermission {
		return []IPPermission{{
			IPProtocol: protocolTCP, FromPort: 1024 + i, ToPort: 1024 + i,
			IPRanges: []IPRange{{CidrIP: cidrTenSlash8}},
		}}
	}

	runConcurrently(
		func(i int) {
			for _, egress := range []bool{false, true} {
				_, _ = store.AuthorizeSecurityGroupRules(ctx, sg.GroupID, "", egress, perm(i), []Tag{{Key: "k", Value: "v"}})
				_, _ = store.RevokeSecurityGroupRules(ctx, sg.GroupID, "", egress, perm(i), nil)
			}
		},
		func(int) {
			groups, err := store.DescribeSecurityGroups(ctx, nil, nil)
			if err != nil {
				t.Error(err)

				return
			}

			for _, g := range groups {
				_ = convertToXMLSecurityGroup(g)
			}
		},
	)
}

// TestDescribeSecurityGroups_ResultIsACopy checks that changing a described
// group changes nothing the storage holds.
func TestDescribeSecurityGroups_ResultIsACopy(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()

	sg, err := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{GroupName: "copy", GroupDescription: "copy"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.AuthorizeSecurityGroupRules(ctx, sg.GroupID, "", false, []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 22, ToPort: 22, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}},
	}}, []Tag{{Key: "k", Value: "v"}}); err != nil {
		t.Fatal(err)
	}

	got, err := store.DescribeSecurityGroups(ctx, []string{sg.GroupID}, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("DescribeSecurityGroups = %v, %v", got, err)
	}

	got[0].IngressRules[0].IPRanges[0].CidrIP = changedValue
	got[0].IngressRules[0].IPRanges[0].Tags[0].Value = changedValue
	got[0].IngressRules = nil
	got[0].EgressRules[0].IPRanges[0].CidrIP = changedValue

	rules, err := store.DescribeSecurityGroupRules(ctx)
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range rules {
		if r.CidrIPv4 == changedValue || (len(r.Tags) > 0 && r.Tags[0].Value == changedValue) {
			t.Errorf("a change to a described group reached the stored rule %+v", r)
		}
	}

	if len(rules) != 2 {
		t.Errorf("%d rules held, want the ingress rule and the default egress rule", len(rules))
	}
}

// TestDescribe_ConcurrentWrites runs every Describe and Create of the storage
// against the writes that mutate the stored value in place.
func TestDescribe_ConcurrentWrites(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// setup returns the writer and the reader to run against each other.
		setup func(ctx context.Context, t *testing.T, s *MemoryStorage) (writer, reader func(i int))
	}{
		{name: "instances", setup: instanceRace},
		{name: "vpcs", setup: vpcRace},
		{name: "subnets", setup: subnetRace},
		{name: "internet gateways", setup: igwRace},
		{name: "route tables", setup: routeTableRace},
		{name: "nat gateways", setup: natRace},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			writer, reader := tt.setup(ctx, t, NewMemoryStorage())

			runConcurrently(writer, reader)
		})
	}
}

// touch reads every field of v, the way the XML conversion of a handler does.
func touch(v any) {
	_ = fmt.Sprintf("%+v", v)
}

func tagWith(i int) []Tag {
	return []Tag{{Key: "k", Value: fmt.Sprint(i)}}
}

func mustCreateVpc(ctx context.Context, t *testing.T, s *MemoryStorage) *Vpc {
	t.Helper()

	vpc, err := s.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	if err != nil {
		t.Fatal(err)
	}

	return vpc
}

func instanceRace(ctx context.Context, t *testing.T, s *MemoryStorage) (writer, reader func(int)) {
	t.Helper()

	instances, _, err := s.RunInstances(ctx, &RunInstancesRequest{ImageID: "ami-1", InstanceType: "t3.micro", MinCount: 1, MaxCount: 1})
	if err != nil {
		t.Fatal(err)
	}

	id := instances[0].InstanceID

	return func(i int) {
			_ = s.CreateTags(ctx, []string{id}, tagWith(i))
			_, _ = s.StopInstances(ctx, []string{id})
			_, _ = s.StartInstances(ctx, []string{id})
		}, func(int) {
			reservations, _ := s.DescribeInstances(ctx, nil)
			for _, r := range reservations {
				for _, inst := range r.Instances {
					touch(inst)
				}
			}
		}
}

func vpcRace(ctx context.Context, t *testing.T, s *MemoryStorage) (writer, reader func(int)) {
	t.Helper()

	id := mustCreateVpc(ctx, t, s).VpcID

	return func(i int) {
			_ = s.CreateTags(ctx, []string{id}, tagWith(i))
			_ = s.ModifyVpcAttribute(ctx, id, VpcAttributeUpdates{EnableDNSHostnames: new(i%2 == 0)})
		}, func(int) {
			vpcs, _ := s.DescribeVpcs(ctx, nil)
			for _, v := range vpcs {
				touch(v)
			}
		}
}

func subnetRace(ctx context.Context, t *testing.T, s *MemoryStorage) (writer, reader func(int)) {
	t.Helper()

	vpc := mustCreateVpc(ctx, t, s)

	subnet, err := s.CreateSubnet(ctx, &CreateSubnetRequest{VpcID: vpc.VpcID, CidrBlock: cidrSubnet})
	if err != nil {
		t.Fatal(err)
	}

	return func(i int) {
			_ = s.CreateTags(ctx, []string{subnet.SubnetID}, tagWith(i))
			_ = s.ModifySubnetAttribute(ctx, subnet.SubnetID, SubnetAttributeUpdates{MapPublicIPOnLaunch: new(i%2 == 0)})
		}, func(int) {
			subnets, _ := s.DescribeSubnets(ctx, nil)
			for _, sn := range subnets {
				touch(sn)
			}
		}
}

func igwRace(ctx context.Context, t *testing.T, s *MemoryStorage) (writer, reader func(int)) {
	t.Helper()

	vpc := mustCreateVpc(ctx, t, s)

	igw, err := s.CreateInternetGateway(ctx, &CreateInternetGatewayRequest{})
	if err != nil {
		t.Fatal(err)
	}

	return func(i int) {
			_ = s.CreateTags(ctx, []string{igw.InternetGatewayID}, tagWith(i))
			_ = s.AttachInternetGateway(ctx, igw.InternetGatewayID, vpc.VpcID)
			_ = s.DetachInternetGateway(ctx, igw.InternetGatewayID, vpc.VpcID)
		}, func(int) {
			igws, _ := s.DescribeInternetGateways(ctx, nil)
			for _, g := range igws {
				touch(g)
			}
		}
}

func routeTableRace(ctx context.Context, t *testing.T, s *MemoryStorage) (writer, reader func(int)) {
	t.Helper()

	vpc := mustCreateVpc(ctx, t, s)

	rt, err := s.CreateRouteTable(ctx, &CreateRouteTableRequest{VpcID: vpc.VpcID})
	if err != nil {
		t.Fatal(err)
	}

	subnet, err := s.CreateSubnet(ctx, &CreateSubnetRequest{VpcID: vpc.VpcID, CidrBlock: cidrSubnet})
	if err != nil {
		t.Fatal(err)
	}

	return func(i int) {
			_ = s.CreateRoute(ctx, &CreateRouteRequest{RouteTableID: rt.RouteTableID, DestinationCidrBlock: fmt.Sprintf("10.%d.0.0/16", i+1), RouteTargetParameters: RouteTargetParameters{RouteTarget: RouteTarget{GatewayID: "igw-1"}}})
			_, _ = s.AssociateRouteTable(ctx, &AssociateRouteTableRequest{RouteTableID: rt.RouteTableID, SubnetID: subnet.SubnetID})
			_ = s.CreateTags(ctx, []string{rt.RouteTableID}, tagWith(i))
		}, func(int) {
			tables, _ := s.DescribeRouteTables(ctx, nil)
			for _, r := range tables {
				touch(r)
			}
		}
}

func natRace(ctx context.Context, t *testing.T, s *MemoryStorage) (writer, reader func(int)) {
	t.Helper()

	vpc := mustCreateVpc(ctx, t, s)

	subnet, err := s.CreateSubnet(ctx, &CreateSubnetRequest{VpcID: vpc.VpcID, CidrBlock: cidrSubnet})
	if err != nil {
		t.Fatal(err)
	}

	nat, err := s.CreateNatGateway(ctx, &CreateNatGatewayRequest{SubnetID: subnet.SubnetID, AllocationID: "eipalloc-1"})
	if err != nil {
		t.Fatal(err)
	}

	return func(i int) {
			_ = s.CreateTags(ctx, []string{nat.NatGatewayID}, tagWith(i))
		}, func(int) {
			gateways, _ := s.DescribeNatGateways(ctx, nil)
			for _, g := range gateways {
				touch(g)
			}
		}
}
