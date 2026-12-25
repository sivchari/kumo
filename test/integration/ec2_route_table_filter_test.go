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

// createRouteTable creates a route table of the run in the VPC.
func (d *describeRun) createRouteTable(t *testing.T, alias, env, vpcID string) string {
	t.Helper()

	out, err := d.client.CreateRouteTable(t.Context(), &ec2.CreateRouteTableInput{
		VpcId:             aws.String(vpcID),
		TagSpecifications: d.tags(types.ResourceTypeRouteTable, alias, env),
	})
	if err != nil {
		t.Fatal(err)
	}

	return d.add(out.RouteTable.RouteTableId, alias)
}

// createRoute adds a route to the route table.
func (d *describeRun) createRoute(t *testing.T, input *ec2.CreateRouteInput) {
	t.Helper()

	if _, err := d.client.CreateRoute(t.Context(), input); err != nil {
		t.Fatal(err)
	}
}

// associate associates the route table with the subnet and returns the
// association ID.
func (d *describeRun) associate(t *testing.T, routeTableID, subnetID string) string {
	t.Helper()

	out, err := d.client.AssociateRouteTable(t.Context(), &ec2.AssociateRouteTableInput{
		RouteTableId: aws.String(routeTableID), SubnetId: aws.String(subnetID),
	})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.AssociationId)
}

// routeTableIDs returns the IDs of the route tables.
func routeTableIDs(tables []types.RouteTable) []string {
	ids := make([]string, 0, len(tables))
	for _, rt := range tables {
		ids = append(ids, aws.ToString(rt.RouteTableId))
	}

	return ids
}

func TestEC2_DescribeRouteTables_Filters(t *testing.T) {
	d := newDescribeRun(t)
	blue := d.createVpc(t, "blue", "prod", "10.88.0.0/16")
	red := d.createVpc(t, "red", "dev", "10.89.0.0/16")
	subnet := d.createSubnet(t, "subnet", "prod", blue, "10.88.1.0/24", "us-east-1a")
	gateway := d.createInternetGateway(t, "gateway", "prod", blue)
	public := d.createRouteTable(t, "public", "prod", blue)
	private := d.createRouteTable(t, "private", "dev", blue)
	d.createRouteTable(t, "isolated", "dev", red)

	nat, err := d.client.CreateNatGateway(t.Context(), &ec2.CreateNatGatewayInput{
		SubnetId: aws.String(subnet), ConnectivityType: types.ConnectivityTypePrivate,
	})
	if err != nil {
		t.Fatal(err)
	}

	natID := aws.ToString(nat.NatGateway.NatGatewayId)

	// The subnet cannot be deleted while the gateway is in it.
	t.Cleanup(func() {
		_, _ = d.client.DeleteNatGateway(context.Background(), &ec2.DeleteNatGatewayInput{NatGatewayId: aws.String(natID)})
	})

	d.createRoute(t, &ec2.CreateRouteInput{
		RouteTableId: aws.String(public), DestinationCidrBlock: aws.String("0.0.0.0/0"), GatewayId: aws.String(gateway),
	})
	d.createRoute(t, &ec2.CreateRouteInput{
		RouteTableId: aws.String(private), DestinationCidrBlock: aws.String("172.16.0.0/12"), NatGatewayId: aws.String(natID),
	})

	association := d.associate(t, public, subnet)

	cases := map[string][]types.Filter{
		"vpc-id":                                 {filter("vpc-id", blue)},
		"route-table-id":                         {filter("route-table-id", public)},
		"values are ORed":                        {filter("route-table-id", public, private)},
		"filters are ANDed":                      {filter("vpc-id", blue), filter("tag-value", "dev")},
		"association.subnet-id":                  {filter("association.subnet-id", subnet)},
		"association.route-table-association-id": {filter("association.route-table-association-id", association)},
		"association.route-table-id":             {filter("association.route-table-id", public)},
		"association.main true":                  {filter("association.main", "true")},
		"association.main false":                 {filter("association.main", "false")},
		"route.destination-cidr-block":           {filter("route.destination-cidr-block", "172.16.0.0/12")},
		"route.gateway-id":                       {filter("route.gateway-id", gateway)},
		"route.nat-gateway-id":                   {filter("route.nat-gateway-id", natID)},
		"route.origin CreateRoute":               {filter("route.origin", "CreateRoute")},
		"route.origin CreateRouteTable":          {filter("route.origin", "CreateRouteTable")},
		"route.state":                            {filter("route.state", "blackhole")},
		"owner-id":                               {filter("owner-id", testAccountID)},
		"tag:Name":                               {filter("tag:Name", "isolated")},
		"tag-key":                                {filter("tag-key", "env")},
		"tag-value":                              {filter("tag-value", "prod")},
		"unmodelled association.gateway-id":      {filter("association.gateway-id", "*")},
		"unmodelled route.instance-id":           {filter("route.instance-id", "*")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeRouteTables(t.Context(), &ec2.DescribeRouteTablesInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		return routeTableIDs(out.RouteTables), nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeRouteTables_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	inputs := map[string]*ec2.DescribeRouteTablesInput{
		"unknown filter":     {Filters: []types.Filter{filter("subnet-id", "x")}},
		"MaxResults below 5": {MaxResults: aws.Int32(4)},
	}

	got := map[string]ec2APIError{}

	for name, input := range inputs {
		_, err := client.DescribeRouteTables(t.Context(), input)
		got[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_DescribeRouteTables_Pagination(t *testing.T) {
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "vpc", "dev", "10.90.0.0/16")

	for i := range 6 {
		d.createRouteTable(t, fmt.Sprintf("table-%d", i), "dev", vpcID)
	}

	pager := ec2.NewDescribeRouteTablesPaginator(d.client,
		&ec2.DescribeRouteTablesInput{Filters: []types.Filter{d.scope()}},
		func(o *ec2.DescribeRouteTablesPaginatorOptions) { o.Limit = 5 })

	got := d.pages(t, pager.HasMorePages, func(ctx context.Context) ([]string, error) {
		out, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		return routeTableIDs(out.RouteTables), nil
	})

	golden.New(t).Assert(t.Name()+"_pages", got)
}
