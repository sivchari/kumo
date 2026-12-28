//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// createVolume creates a volume of the run in the zone.
func (d *describeRun) createVolume(t *testing.T, alias, env, zone string) string {
	t.Helper()

	out, err := d.client.CreateVolume(t.Context(), &ec2.CreateVolumeInput{
		AvailabilityZone:  aws.String(zone),
		Size:              aws.Int32(1),
		TagSpecifications: d.tags(types.ResourceTypeVolume, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.VolumeId, alias)

	t.Cleanup(func() {
		_, _ = d.client.DeleteVolume(context.Background(), &ec2.DeleteVolumeInput{VolumeId: aws.String(id)})
	})

	return id
}

// createNetworkInterface creates a network interface of the run in the subnet
// and returns it.
func (d *describeRun) createNetworkInterface(t *testing.T, alias, env, subnetID string) *types.NetworkInterface {
	t.Helper()

	out, err := d.client.CreateNetworkInterface(t.Context(), &ec2.CreateNetworkInterfaceInput{
		SubnetId:          aws.String(subnetID),
		TagSpecifications: d.tags(types.ResourceTypeNetworkInterface, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.NetworkInterface.NetworkInterfaceId, alias)

	t.Cleanup(func() {
		_, _ = d.client.DeleteNetworkInterface(context.Background(),
			&ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: aws.String(id)})
	})

	return out.NetworkInterface
}

// allocateAddress allocates an Elastic IP address of the run.
func (d *describeRun) allocateAddress(t *testing.T, alias, env string) *ec2.AllocateAddressOutput {
	t.Helper()

	out, err := d.client.AllocateAddress(t.Context(), &ec2.AllocateAddressInput{
		TagSpecifications: d.tags(types.ResourceTypeElasticIp, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.AllocationId, alias)

	t.Cleanup(func() {
		_, _ = d.client.ReleaseAddress(context.Background(), &ec2.ReleaseAddressInput{AllocationId: aws.String(id)})
	})

	return out
}

func TestEC2_DescribeVolumes_Filters(t *testing.T) {
	d := newDescribeRun(t)
	d.createVolume(t, "data", "prod", "us-east-1a")
	d.createVolume(t, "scratch", "dev", "us-east-1b")

	cases := map[string][]types.Filter{
		"tag-value":            {filter("tag-value", "prod")},
		"availability-zone-id": {filter("availability-zone-id", "use1-az2")},
		"operator.managed":     {filter("operator.managed", "false")},
		"unmodelled operator":  {filter("operator.principal", "*")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeVolumes(t.Context(), &ec2.DescribeVolumesInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		ids := make([]string, 0, len(out.Volumes))
		for _, v := range out.Volumes {
			ids = append(ids, aws.ToString(v.VolumeId))
		}

		return ids, nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeNetworkInterfaces_Filters(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "vpc", "prod", "10.100.0.0/16")
	subnetA := d.createSubnet(t, "subnet-a", "prod", vpcID, "10.100.1.0/24", "us-east-1a")
	subnetB := d.createSubnet(t, "subnet-b", "dev", vpcID, "10.100.2.0/24", "us-east-1b")
	web := d.createNetworkInterface(t, "web", "prod", subnetA)
	d.createNetworkInterface(t, "batch", "dev", subnetB)
	address := d.allocateAddress(t, "address", "prod")

	association, err := d.client.AssociateAddress(t.Context(), &ec2.AssociateAddressInput{
		AllocationId: address.AllocationId, NetworkInterfaceId: web.NetworkInterfaceId,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = d.client.DisassociateAddress(context.Background(),
			&ec2.DisassociateAddressInput{AssociationId: association.AssociationId})
	})

	cases := map[string][]types.Filter{
		"tag-value":                       {filter("tag-value", "dev")},
		"availability-zone-id":            {filter("availability-zone-id", "use1-az2")},
		"group-id":                        {filter("group-id", aws.ToString(web.Groups[0].GroupId))},
		"private-dns-name":                {filter("private-dns-name", aws.ToString(web.PrivateDnsName))},
		"source-dest-check":               {filter("source-dest-check", "true")},
		"operator.managed":                {filter("operator.managed", "false")},
		"requester-managed":               {filter("requester-managed", "true")},
		"addresses.primary":               {filter("addresses.primary", "true")},
		"addresses.association.public-ip": {filter("addresses.association.public-ip", aws.ToString(address.PublicIp))},
		"addresses.association.owner-id":  {filter("addresses.association.owner-id", "amazon")},
		"association.ip-owner-id":         {filter("association.ip-owner-id", "amazon")},
		"unmodelled attachment":           {filter("attachment.status", "*")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeNetworkInterfaces(t.Context(), &ec2.DescribeNetworkInterfacesInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		ids := make([]string, 0, len(out.NetworkInterfaces))
		for _, n := range out.NetworkInterfaces {
			ids = append(ids, aws.ToString(n.NetworkInterfaceId))
		}

		return ids, nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeAddresses_Filters(t *testing.T) {
	d := newDescribeRun(t)
	d.allocateAddress(t, "web", "prod")
	d.allocateAddress(t, "batch", "dev")

	cases := map[string][]types.Filter{"tag-value": {filter("tag-value", "prod")}}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeAddresses(t.Context(), &ec2.DescribeAddressesInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		ids := make([]string, 0, len(out.Addresses))
		for _, a := range out.Addresses {
			ids = append(ids, aws.ToString(a.AllocationId))
		}

		return ids, nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeSecurityGroupRules_TagFilters(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "vpc", "prod", "10.101.0.0/16")
	groupID := d.createSecurityGroup(t, "web", "prod", vpcID)

	for alias, port := range map[string]int32{"http": 80, "https": 443} {
		out, err := d.client.AuthorizeSecurityGroupIngress(t.Context(), &ec2.AuthorizeSecurityGroupIngressInput{
			GroupId: aws.String(groupID),
			IpPermissions: []types.IpPermission{{
				IpProtocol: aws.String("tcp"), FromPort: aws.Int32(port), ToPort: aws.Int32(port),
				IpRanges: []types.IpRange{{CidrIp: aws.String("203.0.113.0/24")}},
			}},
			TagSpecifications: d.tags(types.ResourceTypeSecurityGroupRule, alias, alias),
		})
		if err != nil {
			t.Fatal(err)
		}

		d.add(out.SecurityGroupRules[0].SecurityGroupRuleId, alias)
	}

	cases := map[string][]types.Filter{
		"tag-value": {filter("tag-value", "https")},
		"tag-key":   {filter("tag-key", "env")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeSecurityGroupRules(t.Context(), &ec2.DescribeSecurityGroupRulesInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		ids := make([]string, 0, len(out.SecurityGroupRules))
		for _, r := range out.SecurityGroupRules {
			ids = append(ids, aws.ToString(r.SecurityGroupRuleId))
		}

		return ids, nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeTaggedResources_FilterErrors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	unknown := []types.Filter{filter("tag-values", "x")}

	_, volumes := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{Filters: unknown})
	_, interfaces := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{Filters: unknown})
	_, addresses := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{Filters: unknown})
	_, rules := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{Filters: unknown})

	golden.New(t).Assert(t.Name()+"_errors", map[string]ec2APIError{
		"DescribeAddresses":          asEC2APIError(t, addresses),
		"DescribeNetworkInterfaces":  asEC2APIError(t, interfaces),
		"DescribeSecurityGroupRules": asEC2APIError(t, rules),
		"DescribeVolumes":            asEC2APIError(t, volumes),
	})
}
