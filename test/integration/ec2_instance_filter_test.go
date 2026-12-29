//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

const (
	filterRunTag = "kumo-filter-run"
	amiAL2023X86 = "ami-0a1b2c3d4e5f60001"
	amiAL2023ARM = "ami-0a1b2c3d4e5f60002"
)

// filterFixture is the instances the DescribeInstances filter tests select
// from, known by an alias so that results read the same on every run.
type filterFixture struct {
	client  *ec2.Client
	run     string
	aliases map[string]string
}

// scope is the filter that limits a description to the fixture's instances.
func (f *filterFixture) scope() types.Filter { return filter("tag:"+filterRunTag, f.run) }

// matched returns the aliases of the instances the filters select among the
// fixture's.
func (f *filterFixture) matched(t *testing.T, ids []string, filters ...types.Filter) []string {
	t.Helper()

	out, err := f.client.DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{
		InstanceIds: ids,
		Filters:     append([]types.Filter{f.scope()}, filters...),
	})
	if err != nil {
		t.Fatal(err)
	}

	aliases := []string{}

	for _, r := range out.Reservations {
		if len(r.Instances) == 0 {
			t.Errorf("reservation %s has no instances", aws.ToString(r.ReservationId))
		}

		for _, i := range r.Instances {
			aliases = append(aliases, f.aliases[aws.ToString(i.InstanceId)])
		}
	}

	slices.Sort(aliases)

	return aliases
}

// launch runs instances carrying the run tag and remembers them by alias.
func (f *filterFixture) launch(t *testing.T, input *ec2.RunInstancesInput, tags []types.Tag, aliases ...string) *ec2.RunInstancesOutput {
	t.Helper()

	input.MinCount = aws.Int32(int32(len(aliases)))
	input.MaxCount = input.MinCount
	input.TagSpecifications = []types.TagSpecification{{
		ResourceType: types.ResourceTypeInstance,
		Tags:         append(tags, types.Tag{Key: aws.String(filterRunTag), Value: aws.String(f.run)}),
	}}

	out, err := f.client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	ids := make([]string, 0, len(out.Instances))
	for i, inst := range out.Instances {
		ids = append(ids, aws.ToString(inst.InstanceId))
		f.aliases[ids[i]] = aliases[i]
	}

	t.Cleanup(func() {
		_, _ = f.client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: ids})
	})

	return out
}

func newFilterFixture(t *testing.T) *filterFixture {
	t.Helper()

	return &filterFixture{
		client:  newEC2Client(t),
		run:     uniqueName(t.Name()),
		aliases: map[string]string{},
	}
}

func nameAndEnv(name, env string) []types.Tag {
	return []types.Tag{
		{Key: aws.String("Name"), Value: aws.String(name)},
		{Key: aws.String("env"), Value: aws.String(env)},
	}
}

// createFilterNetwork creates a VPC with a subnet and a security group.
func createFilterNetwork(t *testing.T, client *ec2.Client, groupName string) (vpcID, subnetID, groupID string) {
	t.Helper()

	ctx := t.Context()

	vpc, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{CidrBlock: aws.String("10.71.0.0/16")})
	if err != nil {
		t.Fatal(err)
	}

	vpcID = aws.ToString(vpc.Vpc.VpcId)

	subnet, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{VpcId: aws.String(vpcID), CidrBlock: aws.String("10.71.1.0/24")})
	if err != nil {
		t.Fatal(err)
	}

	group, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName: aws.String(groupName), Description: aws.String("filters"), VpcId: aws.String(vpcID),
	})
	if err != nil {
		t.Fatal(err)
	}

	return vpcID, aws.ToString(subnet.Subnet.SubnetId), aws.ToString(group.GroupId)
}

func TestEC2_DescribeInstances_Filters(t *testing.T) {
	f := newFilterFixture(t)
	ctx := t.Context()
	groupName := "filters-" + f.run
	vpcID, subnetID, groupID := createFilterNetwork(t, f.client, groupName)

	web := f.launch(t, &ec2.RunInstancesInput{
		ImageId:          aws.String(amiAL2023X86),
		InstanceType:     types.InstanceTypeT3Micro,
		SubnetId:         aws.String(subnetID),
		SecurityGroupIds: []string{groupID},
		ClientToken:      aws.String("web-" + f.run),
	}, nameAndEnv("web", "prod"), "web0", "web1")
	db := f.launch(t, &ec2.RunInstancesInput{
		ImageId:            aws.String(amiAL2023ARM),
		InstanceType:       types.InstanceTypeT4gSmall,
		IamInstanceProfile: &types.IamInstanceProfileSpecification{Name: aws.String("filters-db-profile")},
	}, nameAndEnv("db", "dev"), "db")

	web0, web1 := aws.ToString(web.Instances[0].InstanceId), aws.ToString(web.Instances[1].InstanceId)
	dbID := aws.ToString(db.Instances[0].InstanceId)

	stopTestInstance(t, f.client, dbID)

	address, err := f.client.AllocateAddress(ctx, &ec2.AllocateAddressInput{Domain: types.DomainTypeVpc})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = f.client.ReleaseAddress(context.Background(), &ec2.ReleaseAddressInput{AllocationId: address.AllocationId})
	})

	if _, err := f.client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: address.AllocationId, InstanceId: aws.String(web1),
	}); err != nil {
		t.Fatal(err)
	}

	associated := describeTestInstance(t, f.client, web1)
	dbVolume := aws.ToString(describeTestInstance(t, f.client, dbID).BlockDeviceMappings[0].Ebs.VolumeId)
	privateIP := aws.ToString(web.Instances[0].PrivateIpAddress)

	cases := map[string][]types.Filter{
		"tag":                              {filter("tag:env", "prod")},
		"values are ORed":                  {filter("tag:env", "prod", "dev")},
		"filters are ANDed":                {filter("tag:env", "prod"), filter("instance-type", "t4g.small")},
		"tag-key":                          {filter("tag-key", "env")},
		"tag-value":                        {filter("tag-value", "dev")},
		"tag wildcard":                     {filter("tag:Name", "w*")},
		"question mark is zero or one":     {filter("instance-type", "t3.micro?")},
		"escaped wildcard is literal":      {filter("tag:Name", `w\*`)},
		"values are case sensitive":        {filter("tag:Name", "WEB")},
		"instance-state-name":              {filter("instance-state-name", "stopped")},
		"instance-state-code":              {filter("instance-state-code", "16")},
		"instance-type wildcard":           {filter("instance-type", "t4g.*")},
		"instance-id":                      {filter("instance-id", dbID)},
		"image-id":                         {filter("image-id", amiAL2023X86)},
		"architecture":                     {filter("architecture", "arm64")},
		"subnet-id":                        {filter("subnet-id", subnetID)},
		"vpc-id":                           {filter("vpc-id", vpcID)},
		"network-interface.subnet-id":      {filter("network-interface.subnet-id", subnetID)},
		"instance.group-id":                {filter("instance.group-id", groupID)},
		"instance.group-name":              {filter("instance.group-name", groupName)},
		"EC2-Classic group-id":             {filter("group-id", groupID)},
		"EC2-Classic group-name":           {filter("group-name", groupName)},
		"iam-instance-profile.name":        {filter("iam-instance-profile.name", "filters-db-profile")},
		"private-ip-address":               {filter("private-ip-address", privateIP)},
		"network-interface private ip":     {filter("network-interface.addresses.private-ip-address", privateIP)},
		"ip-address":                       {filter("ip-address", aws.ToString(address.PublicIp))},
		"dns-name":                         {filter("dns-name", aws.ToString(associated.PublicDnsName))},
		"association allocation-id":        {filter("network-interface.association.allocation-id", aws.ToString(address.AllocationId))},
		"reservation-id":                   {filter("reservation-id", aws.ToString(web.ReservationId))},
		"launch-index":                     {filter("launch-index", "1")},
		"owner-id":                         {filter("owner-id", aws.ToString(web.OwnerId))},
		"availability-zone":                {filter("availability-zone", "us-east-1a")},
		"availability-zone-id":             {filter("availability-zone-id", "use1-az1")},
		"block-device-mapping.device-name": {filter("block-device-mapping.device-name", "/dev/xvda")},
		"block-device-mapping.volume-id":   {filter("block-device-mapping.volume-id", dbVolume)},
		"root-device-type":                 {filter("root-device-type", "ebs")},
		"attribute no instance has":        {filter("instance-lifecycle", "spot")},
		"attribute kumo does not record":   {filter("reason", "*")},
		"client-token":                     {filter("client-token", "web-"+f.run)},
	}

	matches := make(map[string][]string, len(cases)+1)
	for name, filters := range cases {
		matches[name] = f.matched(t, nil, filters...)
	}

	matches["instance IDs and filters"] = f.matched(t, []string{web0, dbID}, filter("tag:env", "prod"))

	golden.New(t).Assert(t.Name()+"_matches", matches)
}

func TestEC2_DescribeInstances_FilterErrors(t *testing.T) {
	client := newEC2Client(t)
	id := runTestInstance(t, client)

	cases := map[string]*ec2.DescribeInstancesInput{
		"unknown":          {Filters: []types.Filter{filter("no-such-filter", "x")}},
		"tag without key":  {Filters: []types.Filter{filter("tag:", "x")}},
		"undocumented":     {Filters: []types.Filter{filter("security-group-id", "x")}},
		"MaxResults low":   {MaxResults: aws.Int32(4)},
		"MaxResults + IDs": {MaxResults: aws.Int32(5), InstanceIds: []string{id}},
		"bad NextToken":    {NextToken: aws.String("!!!")},
	}

	refused := make(map[string]ec2APIError, len(cases))
	for name, input := range cases {
		_, err := client.DescribeInstances(t.Context(), input)
		refused[name] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", refused)
}

func TestEC2_RunInstances_ClientToken(t *testing.T) {
	client := newEC2Client(t)
	// A token of digits is still a string.
	token := uniqueSuffix()
	input := &ec2.RunInstancesInput{
		ImageId:     aws.String(amiAL2023X86),
		MinCount:    aws.Int32(2),
		MaxCount:    aws.Int32(2),
		ClientToken: aws.String(token),
	}

	first, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	ids := instanceIDs(first.Instances)

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: ids})
	})

	retry, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	described, err := client.DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{
		Filters: []types.Filter{filter("client-token", token)},
	})
	if err != nil {
		t.Fatal(err)
	}

	input.InstanceType = types.InstanceTypeM5Large
	_, err = client.RunInstances(t.Context(), input)

	golden.New(t).Assert(t.Name()+"_retry", struct {
		SameInstances   bool
		SameReservation bool
		Described       int
		OtherParameters ec2APIError
	}{
		SameInstances:   slices.Equal(ids, instanceIDs(retry.Instances)),
		SameReservation: aws.ToString(first.ReservationId) == aws.ToString(retry.ReservationId),
		Described:       len(described.Reservations[0].Instances),
		OtherParameters: asEC2APIError(t, err),
	})
}

// Each instance of a reservation carries its position in the launch, in every
// answer that shows it.
func TestEC2_RunInstances_AmiLaunchIndex(t *testing.T) {
	client := newEC2Client(t)
	input := &ec2.RunInstancesInput{
		ImageId: aws.String(amiAL2023X86), MinCount: aws.Int32(3), MaxCount: aws.Int32(3),
		ClientToken: aws.String(uniqueSuffix()),
	}

	launched, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	ids := instanceIDs(launched.Instances)

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: ids})
	})

	retry, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	last, err := client.DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{InstanceIds: ids[2:]})
	if err != nil {
		t.Fatal(err)
	}

	indexes := func(instances []types.Instance) []int32 {
		out := make([]int32, 0, len(instances))
		for _, i := range instances {
			out = append(out, aws.ToInt32(i.AmiLaunchIndex))
		}

		return out
	}

	for name, got := range map[string][]int32{
		"launch": indexes(launched.Instances),
		"retry":  indexes(retry.Instances),
	} {
		if !slices.Equal(got, []int32{0, 1, 2}) {
			t.Errorf("indexes of the %s = %v, want 0 1 2", name, got)
		}
	}

	if got := indexes(last.Reservations[0].Instances); !slices.Equal(got, []int32{2}) {
		t.Errorf("index of the third instance described alone = %v, want 2", got)
	}
}

// instanceIDs returns the IDs of the instances, in order.
func instanceIDs(instances []types.Instance) []string {
	ids := make([]string, 0, len(instances))
	for _, i := range instances {
		ids = append(ids, aws.ToString(i.InstanceId))
	}

	return ids
}

// Pages count instances, so a reservation larger than a page spans two.
func TestEC2_DescribeInstances_Pagination(t *testing.T) {
	f := newFilterFixture(t)
	input := func() *ec2.RunInstancesInput {
		return &ec2.RunInstancesInput{ImageId: aws.String(amiAL2023X86), InstanceType: types.InstanceTypeT3Micro}
	}

	f.launch(t, input(), nil, "a0", "a1", "a2", "a3")
	f.launch(t, input(), nil, "b0", "b1", "b2")

	var (
		pageSizes []int
		seen      = map[string]bool{}
	)

	pages := ec2.NewDescribeInstancesPaginator(f.client, &ec2.DescribeInstancesInput{
		Filters: []types.Filter{f.scope()}, MaxResults: aws.Int32(5),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		size := 0

		for _, r := range page.Reservations {
			for _, i := range r.Instances {
				seen[f.aliases[aws.ToString(i.InstanceId)]] = true
				size++
			}
		}

		pageSizes = append(pageSizes, size)
	}

	// A page size above the 1000 results AWS returns is accepted.
	large, err := f.client.DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{
		Filters: []types.Filter{f.scope()}, MaxResults: aws.Int32(5000),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_pages", struct {
		PageSizes         []int
		Instances         int
		LargeReservations int
	}{pageSizes, len(seen), len(large.Reservations)})
}
