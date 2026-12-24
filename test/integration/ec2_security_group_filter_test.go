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

// createSecurityGroup creates a security group of the run in the VPC.
func (d *describeRun) createSecurityGroup(t *testing.T, alias, env, vpcID string) string {
	t.Helper()

	out, err := d.client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName:         aws.String(d.id + "-" + alias),
		Description:       aws.String("group for " + alias),
		VpcId:             aws.String(vpcID),
		TagSpecifications: d.tags(types.ResourceTypeSecurityGroup, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.GroupId, alias)

	t.Cleanup(func() {
		_, _ = d.client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(id)})
	})

	return id
}

// securityGroupIDs returns the IDs of the security groups.
func securityGroupIDs(groups []types.SecurityGroup) []string {
	ids := make([]string, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, aws.ToString(g.GroupId))
	}

	return ids
}

func TestEC2_DescribeSecurityGroups_Filters(t *testing.T) {
	d := newDescribeRun(t)
	blue := d.createVpc(t, "blue", "prod", "10.95.0.0/16")
	red := d.createVpc(t, "red", "dev", "10.96.0.0/16")
	web := d.createSecurityGroup(t, "web", "prod", blue)
	db := d.createSecurityGroup(t, "db", "dev", blue)
	d.createSecurityGroup(t, "batch", "dev", red)

	if _, err := d.client.AuthorizeSecurityGroupIngress(t.Context(), &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(web),
		IpPermissions: []types.IpPermission{
			{
				IpProtocol: aws.String("tcp"), FromPort: aws.Int32(443), ToPort: aws.Int32(443),
				IpRanges:   []types.IpRange{{CidrIp: aws.String("203.0.113.0/24")}},
				Ipv6Ranges: []types.Ipv6Range{{CidrIpv6: aws.String("2001:db8::/32")}},
			},
			{
				IpProtocol: aws.String("udp"), FromPort: aws.Int32(53), ToPort: aws.Int32(54),
				PrefixListIds: []types.PrefixListId{{PrefixListId: aws.String("pl-12345678")}},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := d.client.AuthorizeSecurityGroupIngress(t.Context(), &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(db),
		IpPermissions: []types.IpPermission{{
			IpProtocol: aws.String("tcp"), FromPort: aws.Int32(5432), ToPort: aws.Int32(5432),
			UserIdGroupPairs: []types.UserIdGroupPair{{GroupId: aws.String(web)}},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]types.Filter{
		"vpc-id":                           {filter("vpc-id", blue)},
		"group-id":                         {filter("group-id", web)},
		"group-name wildcard":              {filter("group-name", "*-db")},
		"values are ORed":                  {filter("group-id", web, db)},
		"filters are ANDed":                {filter("vpc-id", blue), filter("tag-value", "dev")},
		"description":                      {filter("description", "group for batch")},
		"owner-id":                         {filter("owner-id", testAccountID)},
		"ip-permission.cidr":               {filter("ip-permission.cidr", "203.0.113.0/24")},
		"ip-permission.ipv6-cidr":          {filter("ip-permission.ipv6-cidr", "2001:db8::/32")},
		"ip-permission.prefix-list-id":     {filter("ip-permission.prefix-list-id", "pl-12345678")},
		"ip-permission.from-port":          {filter("ip-permission.from-port", "443")},
		"ip-permission.to-port":            {filter("ip-permission.to-port", "54")},
		"ip-permission.protocol":           {filter("ip-permission.protocol", "udp")},
		"ip-permission.protocol number":    {filter("ip-permission.protocol", "6")},
		"ip-permission.group-id":           {filter("ip-permission.group-id", web)},
		"ip-permission.group-name":         {filter("ip-permission.group-name", "*-web")},
		"ip-permission.user-id":            {filter("ip-permission.user-id", testAccountID)},
		"rule filters span rules":          {filter("ip-permission.from-port", "53"), filter("ip-permission.cidr", "203.0.113.0/24")},
		"egress.ip-permission.cidr":        {filter("egress.ip-permission.cidr", "0.0.0.0/0")},
		"egress.ip-permission.protocol":    {filter("egress.ip-permission.protocol", "-1")},
		"egress.ip-permission.from-port":   {filter("egress.ip-permission.from-port", "*")},
		"egress.ip-permission.to-port":     {filter("egress.ip-permission.to-port", "*")},
		"egress.ip-permission.group-id":    {filter("egress.ip-permission.group-id", web)},
		"egress.ip-permission.group-name":  {filter("egress.ip-permission.group-name", "*")},
		"egress.ip-permission.ipv6-cidr":   {filter("egress.ip-permission.ipv6-cidr", "*")},
		"egress.ip-permission.prefix-list": {filter("egress.ip-permission.prefix-list-id", "*")},
		"egress.ip-permission.user-id":     {filter("egress.ip-permission.user-id", "*")},
		"tag:Name":                         {filter("tag:Name", "batch")},
		"tag-key":                          {filter("tag-key", "env")},
		"tag-value":                        {filter("tag-value", "prod")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeSecurityGroups(t.Context(), &ec2.DescribeSecurityGroupsInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		return securityGroupIDs(out.SecurityGroups), nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeSecurityGroups_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	inputs := map[string]*ec2.DescribeSecurityGroupsInput{
		"unknown filter":     {Filters: []types.Filter{filter("ip-permission.port", "22")}},
		"MaxResults below 5": {MaxResults: aws.Int32(4)},
	}

	got := map[string]ec2APIError{}

	for name, input := range inputs {
		_, err := client.DescribeSecurityGroups(t.Context(), input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_DescribeSecurityGroups_Pagination(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "vpc", "dev", "10.97.0.0/16")

	for i := range 6 {
		d.createSecurityGroup(t, fmt.Sprintf("group-%d", i), "dev", vpcID)
	}

	pager := ec2.NewDescribeSecurityGroupsPaginator(d.client,
		&ec2.DescribeSecurityGroupsInput{Filters: []types.Filter{d.scope()}},
		func(o *ec2.DescribeSecurityGroupsPaginatorOptions) { o.Limit = 5 })

	got := d.pages(t, pager.HasMorePages, func(ctx context.Context) ([]string, error) {
		out, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		return securityGroupIDs(out.SecurityGroups), nil
	})

	golden.New(t).Assert(t.Name()+"_pages", got)
}
