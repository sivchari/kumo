//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// createSubnet creates a subnet of the run in the VPC.
func (d *describeRun) createSubnet(t *testing.T, alias, env, vpcID, cidr, zone string) string {
	t.Helper()

	out, err := d.client.CreateSubnet(t.Context(), &ec2.CreateSubnetInput{
		VpcId:             aws.String(vpcID),
		CidrBlock:         aws.String(cidr),
		AvailabilityZone:  aws.String(zone),
		TagSpecifications: d.tags(types.ResourceTypeSubnet, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.Subnet.SubnetId, alias)

	t.Cleanup(func() {
		_, _ = d.client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(id)})
	})

	return id
}

// subnetIDs returns the IDs of the subnets.
func subnetIDs(subnets []types.Subnet) []string {
	ids := make([]string, 0, len(subnets))
	for _, s := range subnets {
		ids = append(ids, aws.ToString(s.SubnetId))
	}

	return ids
}

func TestEC2_DescribeSubnets_Filters(t *testing.T) {
	d := newDescribeRun(t)
	blue := d.createVpc(t, "blue", "prod", "10.83.0.0/16")
	red := d.createVpc(t, "red", "dev", "10.84.0.0/16")
	web := d.createSubnet(t, "web", "prod", blue, "10.83.1.0/24", "us-east-1a")
	d.createSubnet(t, "db", "dev", blue, "10.83.2.0/24", "us-east-1b")
	d.createSubnet(t, "batch", "dev", red, "10.84.1.0/24", "us-east-1a")

	if _, err := d.client.ModifySubnetAttribute(t.Context(), &ec2.ModifySubnetAttributeInput{
		SubnetId:            aws.String(web),
		MapPublicIpOnLaunch: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	}); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]types.Filter{
		"vpc-id":                     {filter("vpc-id", blue)},
		"subnet-id":                  {filter("subnet-id", web)},
		"values are ORed":            {filter("availability-zone", "us-east-1b", "us-east-1c")},
		"filters are ANDed":          {filter("vpc-id", blue), filter("availability-zone", "us-east-1a")},
		"availabilityZone":           {filter("availabilityZone", "us-east-1a")},
		"availability-zone-id":       {filter("availability-zone-id", "use1-az2")},
		"availabilityZoneId":         {filter("availabilityZoneId", "use1-az1")},
		"cidr-block":                 {filter("cidr-block", "10.83.1.0/24")},
		"cidrBlock wildcard":         {filter("cidrBlock", "10.83.*")},
		"cidr":                       {filter("cidr", "10.84.1.0/24")},
		"available-ip-address-count": {filter("available-ip-address-count", "251")},
		"default-for-az":             {filter("default-for-az", "true")},
		"defaultForAz":               {filter("defaultForAz", "false")},
		"map-public-ip-on-launch":    {filter("map-public-ip-on-launch", "true")},
		"ipv6-native":                {filter("ipv6-native", "true")},
		"hostname-type":              {filter("private-dns-name-options-on-launch.hostname-type", "ip-name")},
		"owner-id":                   {filter("owner-id", testAccountID)},
		"state":                      {filter("state", "available")},
		"subnet-arn":                 {filter("subnet-arn", "arn:aws:ec2:us-east-1:*:subnet/"+web)},
		"tag:Name":                   {filter("tag:Name", "db", "batch")},
		"tag-key":                    {filter("tag-key", "en?")},
		"tag-value":                  {filter("tag-value", "prod")},
		"unmodelled outpost-arn":     {filter("outpost-arn", "*")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeSubnets(t.Context(), &ec2.DescribeSubnetsInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		return subnetIDs(out.Subnets), nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeSubnets_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	inputs := map[string]*ec2.DescribeSubnetsInput{
		"unknown filter":     {Filters: []types.Filter{filter("no-such-filter", "x")}},
		"MaxResults below 5": {MaxResults: aws.Int32(4)},
	}

	got := map[string]ec2APIError{}

	for name, input := range inputs {
		_, err := client.DescribeSubnets(t.Context(), input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_DescribeSubnets_Pagination(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "vpc", "dev", "10.85.0.0/16")

	for i := range 6 {
		d.createSubnet(t, fmt.Sprintf("subnet-%d", i), "dev", vpcID, fmt.Sprintf("10.85.%d.0/24", i), "us-east-1a")
	}

	pager := ec2.NewDescribeSubnetsPaginator(d.client,
		&ec2.DescribeSubnetsInput{Filters: []types.Filter{d.scope()}},
		func(o *ec2.DescribeSubnetsPaginatorOptions) { o.Limit = 5 })

	got := d.pages(t, pager.HasMorePages, func(ctx context.Context) ([]string, error) {
		out, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		return subnetIDs(out.Subnets), nil
	})

	golden.New(t).Assert(t.Name()+"_pages", got)
}
