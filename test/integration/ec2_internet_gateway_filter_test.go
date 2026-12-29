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

// createInternetGateway creates an internet gateway of the run, attached to the
// VPC unless vpcID is empty.
func (d *describeRun) createInternetGateway(t *testing.T, alias, env, vpcID string) string {
	t.Helper()

	out, err := d.client.CreateInternetGateway(t.Context(), &ec2.CreateInternetGatewayInput{
		TagSpecifications: d.tags(types.ResourceTypeInternetGateway, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := d.add(out.InternetGateway.InternetGatewayId, alias)

	t.Cleanup(func() {
		ctx := context.Background()

		if vpcID != "" {
			_, _ = d.client.DetachInternetGateway(ctx, &ec2.DetachInternetGatewayInput{
				InternetGatewayId: aws.String(id), VpcId: aws.String(vpcID),
			})
		}

		_, _ = d.client.DeleteInternetGateway(ctx, &ec2.DeleteInternetGatewayInput{InternetGatewayId: aws.String(id)})
	})

	if vpcID != "" {
		if _, err := d.client.AttachInternetGateway(t.Context(), &ec2.AttachInternetGatewayInput{
			InternetGatewayId: aws.String(id), VpcId: aws.String(vpcID),
		}); err != nil {
			t.Fatal(err)
		}
	}

	return id
}

// internetGatewayIDs returns the IDs of the internet gateways.
func internetGatewayIDs(gateways []types.InternetGateway) []string {
	ids := make([]string, 0, len(gateways))
	for _, g := range gateways {
		ids = append(ids, aws.ToString(g.InternetGatewayId))
	}

	return ids
}

func TestEC2_DescribeInternetGateways_Filters(t *testing.T) {
	d := newDescribeRun(t)
	blue := d.createVpc(t, "blue", "prod", "10.86.0.0/16")
	red := d.createVpc(t, "red", "dev", "10.87.0.0/16")
	web := d.createInternetGateway(t, "web", "prod", blue)
	d.createInternetGateway(t, "batch", "dev", red)
	d.createInternetGateway(t, "spare", "dev", "")

	cases := map[string][]types.Filter{
		"attachment.vpc-id":   {filter("attachment.vpc-id", blue)},
		"values are ORed":     {filter("attachment.vpc-id", blue, red)},
		"filters are ANDed":   {filter("tag-value", "dev"), filter("attachment.state", "available")},
		"attachment.state":    {filter("attachment.state", "avail*")},
		"internet-gateway-id": {filter("internet-gateway-id", web)},
		"owner-id":            {filter("owner-id", testAccountID)},
		"tag:Name":            {filter("tag:Name", "spare")},
		"tag-key":             {filter("tag-key", "env")},
		"tag-value":           {filter("tag-value", "prod")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeInternetGateways(t.Context(), &ec2.DescribeInternetGatewaysInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		return internetGatewayIDs(out.InternetGateways), nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeInternetGateways_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	inputs := map[string]*ec2.DescribeInternetGatewaysInput{
		"unknown filter":     {Filters: []types.Filter{filter("vpc-id", "x")}},
		"MaxResults below 5": {MaxResults: aws.Int32(4)},
	}

	got := map[string]ec2APIError{}

	for name, input := range inputs {
		_, err := client.DescribeInternetGateways(t.Context(), input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

// A VPC takes one internet gateway, and a gateway one VPC.
func TestEC2_AttachInternetGateway_OneOfEach(t *testing.T) {
	client := newEC2Client(t)
	attached := newTestVpc(t, client, "10.0.0.0/16")
	other := newTestVpc(t, client, "10.1.0.0/16")
	gateway := func() string {
		out, err := client.CreateInternetGateway(t.Context(), &ec2.CreateInternetGatewayInput{})
		if err != nil {
			t.Fatal(err)
		}

		id := aws.ToString(out.InternetGateway.InternetGatewayId)

		t.Cleanup(func() {
			for _, vpc := range []string{attached, other} {
				_, _ = client.DetachInternetGateway(context.Background(), &ec2.DetachInternetGatewayInput{
					InternetGatewayId: aws.String(id), VpcId: aws.String(vpc),
				})
			}

			_, _ = client.DeleteInternetGateway(context.Background(), &ec2.DeleteInternetGatewayInput{InternetGatewayId: aws.String(id)})
		})

		return id
	}
	attach := func(gatewayID, vpcID string) error {
		_, err := client.AttachInternetGateway(t.Context(), &ec2.AttachInternetGatewayInput{
			InternetGatewayId: aws.String(gatewayID), VpcId: aws.String(vpcID),
		})

		return err
	}

	first, second := gateway(), gateway()
	if err := attach(first, attached); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_errors", struct{ SecondGateway, SecondVpc string }{
		SecondGateway: asEC2APIError(t, attach(second, attached)).Code,
		SecondVpc:     asEC2APIError(t, attach(first, other)).Code,
	})
}

func TestEC2_DescribeInternetGateways_Pagination(t *testing.T) {
	d := newDescribeRun(t)
	for i := range 6 {
		d.createInternetGateway(t, fmt.Sprintf("igw-%d", i), "dev", "")
	}

	pager := ec2.NewDescribeInternetGatewaysPaginator(d.client,
		&ec2.DescribeInternetGatewaysInput{Filters: []types.Filter{d.scope()}},
		func(o *ec2.DescribeInternetGatewaysPaginatorOptions) { o.Limit = 5 })

	got := d.pages(t, pager.HasMorePages, func(ctx context.Context) ([]string, error) {
		out, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		return internetGatewayIDs(out.InternetGateways), nil
	})

	golden.New(t).Assert(t.Name()+"_pages", got)
}
