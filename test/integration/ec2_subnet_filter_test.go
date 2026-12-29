//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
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

// A subnet goes into a zone of the region, which a request names by its name or
// its ID.
func TestEC2_CreateSubnet_AvailabilityZone(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.36.0.0/16")
	create := func(input ec2.CreateSubnetInput) (*ec2.CreateSubnetOutput, error) {
		input.VpcId = aws.String(vpcID)

		out, err := client.CreateSubnet(t.Context(), &input)
		if err == nil {
			t.Cleanup(func() {
				_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: out.Subnet.SubnetId})
			})
		}

		return out, err
	}

	byID, err := create(ec2.CreateSubnetInput{CidrBlock: aws.String("10.36.1.0/24"), AvailabilityZoneId: aws.String("use1-az2")})
	if err != nil {
		t.Fatal(err)
	}

	refused := make(map[string]ec2APIError)

	for name, input := range map[string]ec2.CreateSubnetInput{
		"unknown_name": {AvailabilityZone: aws.String("us-east-1z")},
		"unknown_id":   {AvailabilityZoneId: aws.String("use1-az9")},
		"disagreeing":  {AvailabilityZone: aws.String("us-east-1a"), AvailabilityZoneId: aws.String("use1-az2")},
	} {
		input.CidrBlock = aws.String("10.36.2.0/24")
		_, err := create(input)
		refused[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name(), struct {
		Zone, ZoneID string
		Refused      map[string]ec2APIError
	}{aws.ToString(byID.Subnet.AvailabilityZone), aws.ToString(byID.Subnet.AvailabilityZoneId), refused})
}

// TestEC2_CreateSubnet_RequestRegion checks that a subnet is in a zone of the
// region the request is signed for, not of the one the server runs as, and that
// what goes into the subnet takes that zone.
func TestEC2_CreateSubnet_RequestRegion(t *testing.T) {
	cfg := awsConfig(t)
	cfg.Region = "ap-northeast-1"
	client := ec2.NewFromConfig(cfg, func(o *ec2.Options) { o.BaseEndpoint = aws.String(testEndpoint()) })
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.38.0.0/16")
	create := func(input ec2.CreateSubnetInput, want string) string {
		t.Helper()

		input.VpcId = aws.String(vpcID)

		out, err := client.CreateSubnet(ctx, &input)
		if err != nil {
			t.Fatal(err)
		}

		id := aws.ToString(out.Subnet.SubnetId)

		t.Cleanup(func() {
			_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(id)})
		})

		if got := aws.ToString(out.Subnet.AvailabilityZone) + " " + aws.ToString(out.Subnet.AvailabilityZoneId); got != want {
			t.Errorf("zone = %s, want %s", got, want)
		}

		return id
	}

	subnetID := create(ec2.CreateSubnetInput{CidrBlock: aws.String("10.38.1.0/24")}, "ap-northeast-1a apne1-az1")
	create(ec2.CreateSubnetInput{
		CidrBlock: aws.String("10.38.2.0/24"), AvailabilityZone: aws.String("ap-northeast-1c"),
	}, "ap-northeast-1c apne1-az3")
	create(ec2.CreateSubnetInput{
		CidrBlock: aws.String("10.38.3.0/24"), AvailabilityZoneId: aws.String("apne1-az4"),
	}, "ap-northeast-1d apne1-az4")

	_, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId: aws.String(vpcID), CidrBlock: aws.String("10.38.4.0/24"), AvailabilityZone: aws.String("us-east-1a"),
	})
	if got := asEC2APIError(t, err).Code; got != "InvalidParameterValue" {
		t.Errorf("zone of another region: code = %s, want InvalidParameterValue", got)
	}

	const service = "com.amazonaws.ap-northeast-1.ssm"

	services, err := client.DescribeVpcEndpointServices(ctx,
		&ec2.DescribeVpcEndpointServicesInput{ServiceNames: []string{service}})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"ap-northeast-1a", "ap-northeast-1c", "ap-northeast-1d"}
	if got := services.ServiceDetails[0].AvailabilityZones; !slices.Equal(got, want) {
		t.Errorf("zones of the endpoint service = %v, want %v", got, want)
	}

	createTestVpcEndpoint(t, client, &ec2.CreateVpcEndpointInput{
		VpcId: aws.String(vpcID), ServiceName: aws.String(service),
		VpcEndpointType: types.VpcEndpointTypeInterface, SubnetIds: []string{subnetID},
	})

	found, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{runTestInstanceInSubnet(t, client, subnetID)},
		Filters:     []types.Filter{{Name: aws.String("availability-zone-id"), Values: []string{"apne1-az1"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(found.Reservations) != 1 {
		t.Errorf("%d reservations in apne1-az1, want the instance of the subnet", len(found.Reservations))
	}

	// An instance launched outside a subnet is in a zone of the server's
	// region, so a volume for it has to be accepted there too.
	outside, err := client.DescribeInstances(ctx,
		&ec2.DescribeInstancesInput{InstanceIds: []string{runTestInstance(t, client)}})
	if err != nil {
		t.Fatal(err)
	}

	for _, zone := range []*string{aws.String("ap-northeast-1a"), outside.Reservations[0].Instances[0].Placement.AvailabilityZone} {
		volume, err := client.CreateVolume(ctx, &ec2.CreateVolumeInput{AvailabilityZone: zone, Size: aws.Int32(1)})
		if err != nil {
			t.Errorf("CreateVolume in %s: %v", aws.ToString(zone), err)

			continue
		}

		t.Cleanup(func() {
			_, _ = client.DeleteVolume(context.Background(), &ec2.DeleteVolumeInput{VolumeId: volume.VolumeId})
		})
	}
}

func TestEC2_ModifySubnetAttribute_AssignIpv6AddressOnCreation(t *testing.T) {
	client := newEC2Client(t)
	subnetID := createTestSubnet(t, client, "10.37.0.0/16", "10.37.1.0/24")
	assigns := func(enabled bool) {
		t.Helper()

		if _, err := client.ModifySubnetAttribute(t.Context(), &ec2.ModifySubnetAttributeInput{
			SubnetId: aws.String(subnetID), AssignIpv6AddressOnCreation: &types.AttributeBooleanValue{Value: aws.Bool(enabled)},
		}); err != nil {
			t.Fatal(err)
		}

		out, err := client.DescribeSubnets(t.Context(), &ec2.DescribeSubnetsInput{SubnetIds: []string{subnetID}})
		if err != nil {
			t.Fatal(err)
		}

		if got := out.Subnets[0].AssignIpv6AddressOnCreation; got == nil || *got != enabled {
			t.Errorf("AssignIpv6AddressOnCreation = %v, want %t", got, enabled)
		}
	}

	assigns(true)
	assigns(false)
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
