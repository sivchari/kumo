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

// createNatGateway creates a private NAT gateway of the run in the subnet. The
// tags are set afterwards, as CreateNatGateway keeps none.
func (d *describeRun) createNatGateway(t *testing.T, alias, env, subnetID string) string {
	t.Helper()

	out, err := d.client.CreateNatGateway(t.Context(), &ec2.CreateNatGatewayInput{
		SubnetId: aws.String(subnetID), ConnectivityType: types.ConnectivityTypePrivate,
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.NatGateway.NatGatewayId, alias)

	t.Cleanup(func() {
		_, _ = d.client.DeleteNatGateway(context.Background(), &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(id)})
	})

	if _, err := d.client.CreateTags(t.Context(), &ec2.CreateTagsInput{
		Resources: []string{id},
		Tags:      d.tags(types.ResourceTypeNatgateway, alias, env)[0].Tags,
	}); err != nil {
		t.Fatal(err)
	}

	return id
}

// natGatewayIDs returns the IDs of the NAT gateways.
func natGatewayIDs(gateways []types.NatGateway) []string {
	ids := make([]string, 0, len(gateways))
	for _, g := range gateways {
		ids = append(ids, aws.ToString(g.NatGatewayId))
	}

	return ids
}

func TestEC2_DescribeNatGateways_Filters(t *testing.T) {
	d := newDescribeRun(t)
	blue := d.createVpc(t, "blue", "prod", "10.91.0.0/16")
	red := d.createVpc(t, "red", "dev", "10.92.0.0/16")
	web := d.createSubnet(t, "web-subnet", "prod", blue, "10.91.1.0/24", "us-east-1a")
	batch := d.createSubnet(t, "batch-subnet", "dev", red, "10.92.1.0/24", "us-east-1a")
	first := d.createNatGateway(t, "web", "prod", web)
	d.createNatGateway(t, "batch", "dev", batch)
	gone := d.createNatGateway(t, "gone", "dev", batch)

	if _, err := d.client.DeleteNatGateway(t.Context(), &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(gone)}); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]types.Filter{
		"vpc-id":            {filter("vpc-id", blue)},
		"subnet-id":         {filter("subnet-id", web)},
		"nat-gateway-id":    {filter("nat-gateway-id", first)},
		"values are ORed":   {filter("subnet-id", web, batch)},
		"filters are ANDed": {filter("vpc-id", red), filter("state", "available")},
		"state":             {filter("state", "deleted")},
		"tag:Name":          {filter("tag:Name", "b*")},
		"tag-key":           {filter("tag-key", "env")},
		"tag-value":         {filter("tag-value", "prod")},
	}

	// DescribeNatGateways names the member Filter rather than Filters.
	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeNatGateways(t.Context(), &ec2.DescribeNatGatewaysInput{Filter: filters})
		if err != nil {
			return nil, err
		}

		return natGatewayIDs(out.NatGateways), nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeNatGateways_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	inputs := map[string]*ec2.DescribeNatGatewaysInput{
		"unknown filter":     {Filter: []types.Filter{filter("connectivity-type", "x")}},
		"MaxResults below 5": {MaxResults: aws.Int32(4)},
	}

	got := map[string]ec2APIError{}

	for name, input := range inputs {
		_, err := client.DescribeNatGateways(t.Context(), input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_DescribeNatGateways_Pagination(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "vpc", "dev", "10.94.0.0/16")
	subnetID := d.createSubnet(t, "subnet", "dev", vpcID, "10.94.1.0/24", "us-east-1a")

	for i := range 6 {
		d.createNatGateway(t, fmt.Sprintf("nat-%d", i), "dev", subnetID)
	}

	pager := ec2.NewDescribeNatGatewaysPaginator(d.client,
		&ec2.DescribeNatGatewaysInput{Filter: []types.Filter{filter("subnet-id", subnetID)}},
		func(o *ec2.DescribeNatGatewaysPaginatorOptions) { o.Limit = 5 })

	got := d.pages(t, pager.HasMorePages, func(ctx context.Context) ([]string, error) {
		out, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		return natGatewayIDs(out.NatGateways), nil
	})

	golden.New(t).Assert(t.Name()+"_pages", got)
}
