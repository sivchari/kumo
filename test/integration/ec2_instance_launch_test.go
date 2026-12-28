//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// launchIgnore are the values of a launched instance that differ from run to
// run.
var launchIgnore = []string{
	"InstanceId", "ReservationId", "RequesterId", "OwnerId", "LaunchTime", "PrivateIpAddress", "PrivateDnsName",
	"PublicIpAddress", "PublicDnsName", "VolumeId", "AttachTime", "SubnetId", "VpcId", "GroupId", "SnapshotId",
	"CreateTime", "ResultMetadata",
}

// runLaunchInstance launches one instance and terminates it on cleanup,
// lifting its termination protection first.
func runLaunchInstance(t *testing.T, client *ec2.Client, input *ec2.RunInstancesInput) *ec2.RunInstancesOutput {
	t.Helper()

	input.MinCount, input.MaxCount = aws.Int32(1), aws.Int32(1)

	out, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to run instance: %v", err)
	}

	id := *out.Instances[0].InstanceId

	t.Cleanup(func() { terminateProtectedInstance(client, id) })

	return out
}

func tags(kv ...string) []types.Tag {
	out := make([]types.Tag, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, types.Tag{Key: aws.String(kv[i]), Value: aws.String(kv[i+1])})
	}

	return out
}

func TestEC2_RunInstances_Settings(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	subnetID := createTestSubnet(t, client, "10.72.0.0/16", "10.72.1.0/24")
	userData := base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\necho tf-launch\n"))

	out := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:                           aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType:                      types.InstanceTypeT3Micro,
		SubnetId:                          aws.String(subnetID),
		PrivateIpAddress:                  aws.String("10.72.1.50"),
		UserData:                          aws.String(userData),
		DisableApiTermination:             aws.Bool(true),
		DisableApiStop:                    aws.Bool(true),
		InstanceInitiatedShutdownBehavior: types.ShutdownBehaviorTerminate,
		Monitoring:                        &types.RunInstancesMonitoringEnabled{Enabled: aws.Bool(true)},
		CreditSpecification:               &types.CreditSpecificationRequest{CpuCredits: aws.String("standard")},
		CpuOptions:                        &types.CpuOptionsRequest{CoreCount: aws.Int32(1), ThreadsPerCore: aws.Int32(1)},
		MetadataOptions: &types.InstanceMetadataOptionsRequest{
			HttpTokens:              types.HttpTokensStateRequired,
			HttpPutResponseHopLimit: aws.Int32(2),
			InstanceMetadataTags:    types.InstanceMetadataTagsStateEnabled,
		},
		IamInstanceProfile: &types.IamInstanceProfileSpecification{Name: aws.String("tf-launch-profile")},
		HibernationOptions: &types.HibernationOptionsRequest{Configured: aws.Bool(true)},
		Placement:          &types.Placement{Tenancy: types.TenancyDedicated},
		BlockDeviceMappings: []types.BlockDeviceMapping{
			{
				DeviceName: aws.String("/dev/xvda"),
				Ebs: &types.EbsBlockDevice{
					VolumeSize:          aws.Int32(30),
					VolumeType:          types.VolumeTypeGp3,
					Iops:                aws.Int32(4000),
					Throughput:          aws.Int32(250),
					DeleteOnTermination: aws.Bool(true),
				},
			},
			{
				DeviceName: aws.String("/dev/sdf"),
				Ebs: &types.EbsBlockDevice{
					VolumeSize:          aws.Int32(10),
					VolumeType:          types.VolumeTypeGp3,
					DeleteOnTermination: aws.Bool(false),
					Encrypted:           aws.Bool(true),
				},
			},
			{DeviceName: aws.String("/dev/sdg"), VirtualName: aws.String("ephemeral0")},
		},
		TagSpecifications: []types.TagSpecification{
			{ResourceType: types.ResourceTypeInstance, Tags: tags("Name", "tf-launch", "Env", "test")},
			{ResourceType: types.ResourceTypeVolume, Tags: tags("Name", "tf-launch-volume")},
		},
	})
	golden.New(t, golden.WithIgnoreFields(launchIgnore...)).Assert(t.Name()+"_run", out)

	id := *out.Instances[0].InstanceId

	described := describeTestInstance(t, client, id)
	if got, want := aws.ToString(described.SubnetId), subnetID; got != want {
		t.Errorf("subnet = %q, want %q", got, want)
	}

	if got := aws.ToString(described.PrivateIpAddress); got != "10.72.1.50" {
		t.Errorf("private IP = %q, want 10.72.1.50", got)
	}

	vols, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{
		Filters: []types.Filter{filter("attachment.instance-id", id)},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(launchIgnore...)).Assert(t.Name()+"_volumes", vols)

	// The /dev/sdf volume survives the termination that deletes the root.
	var root, data string

	for _, v := range vols.Volumes {
		switch aws.ToString(v.Attachments[0].Device) {
		case "/dev/xvda":
			root = *v.VolumeId
		case "/dev/sdf":
			data = *v.VolumeId
		}
	}

	if root == "" || data == "" {
		t.Fatalf("volumes %+v do not hold the root and the data volume", vols.Volumes)
	}

	// The root volume comes from the snapshot of the image.
	for _, v := range vols.Volumes {
		if aws.ToString(v.VolumeId) == root && aws.ToString(v.SnapshotId) != "snap-0a1b2c3d4e5f60001" {
			t.Errorf("root volume snapshot = %q, want the one of the image", aws.ToString(v.SnapshotId))
		}
	}

	// EBS optimization is a choice on types that do not have it by default.
	optimized := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-12345678"), InstanceType: types.InstanceTypeM4Large, EbsOptimized: aws.Bool(true),
	})
	if !aws.ToBool(optimized.Instances[0].EbsOptimized) {
		t.Error("an instance launched with EbsOptimized is not EBS optimized")
	}

	_, err = client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
	golden.New(t).Assert(t.Name()+"_terminate_protected", asEC2APIErrorFor(t, err, id))

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:            aws.String(id),
		DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(false)},
	}); err != nil {
		t.Fatal(err)
	}

	// The stop protection of the launch refuses termination too.
	_, err = client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
	golden.New(t).Assert(t.Name()+"_terminate_stop_protected", asEC2APIErrorFor(t, err, id))

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:     aws.String(id),
		DisableApiStop: &types.AttributeBooleanValue{Value: aws.Bool(false)},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{id}}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{root}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_root_deleted", asEC2APIError(t, err))

	left, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{data}})
	if err != nil {
		t.Fatalf("the data volume did not survive the termination: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields(launchIgnore...)).Assert(t.Name()+"_data_kept", left)

	if _, err := client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: aws.String(data)}); err != nil {
		t.Fatal(err)
	}
}

func TestEC2_RunInstances_NetworkInterface(t *testing.T) {
	client := newEC2Client(t)

	subnetID := createTestSubnet(t, client, "10.73.0.0/16", "10.73.1.0/24")

	described, err := client.DescribeSubnets(t.Context(), &ec2.DescribeSubnetsInput{SubnetIds: []string{subnetID}})
	if err != nil {
		t.Fatal(err)
	}

	group, err := client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName: aws.String("it-interface"), Description: aws.String("interface"), VpcId: described.Subnets[0].VpcId,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Registered before the launch, so the group is deleted after the instance.
	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: group.GroupId})
	})

	out := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType: types.InstanceTypeT3Micro,
		NetworkInterfaces: []types.InstanceNetworkInterfaceSpecification{{
			DeviceIndex:              aws.Int32(0),
			SubnetId:                 aws.String(subnetID),
			PrivateIpAddress:         aws.String("10.73.1.10"),
			AssociatePublicIpAddress: aws.Bool(true),
			Groups:                   []string{aws.ToString(group.GroupId)},
		}},
	})
	golden.New(t, golden.WithIgnoreFields(launchIgnore...)).Assert(t.Name(), out)

	if got := out.Instances[0].SecurityGroups; len(got) != 1 || aws.ToString(got[0].GroupId) != aws.ToString(group.GroupId) {
		t.Errorf("groups = %+v, want the group of the interface", got)
	}

	inst := out.Instances[0]
	if aws.ToString(inst.PrivateIpAddress) != "10.73.1.10" || aws.ToString(inst.PublicIpAddress) == "" {
		t.Errorf("addresses = %s / %s, want 10.73.1.10 and a public address",
			aws.ToString(inst.PrivateIpAddress), aws.ToString(inst.PublicIpAddress))
	}

	// Without a request for it the instance takes the subnet's choice, which
	// is no public address, and the lowest free private one.
	plain := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType: types.InstanceTypeT3Micro,
		SubnetId:     aws.String(subnetID),
	})

	if got := aws.ToString(plain.Instances[0].PrivateIpAddress); got != "10.73.1.4" {
		t.Errorf("private IP = %q, want 10.73.1.4", got)
	}

	if aws.ToString(plain.Instances[0].PublicIpAddress) != "" {
		t.Errorf("public IP = %q, want none", aws.ToString(plain.Instances[0].PublicIpAddress))
	}
}

func TestEC2_RunInstances_NetworkErrors(t *testing.T) {
	client := newEC2Client(t)

	subnetID := createTestSubnet(t, client, "10.74.0.0/16", "10.74.1.0/24")
	taken := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeT3Micro,
		SubnetId: aws.String(subnetID), PrivateIpAddress: aws.String("10.74.1.9"),
	})

	if aws.ToString(taken.Instances[0].PrivateIpAddress) != "10.74.1.9" {
		t.Fatalf("private IP = %q, want 10.74.1.9", aws.ToString(taken.Instances[0].PrivateIpAddress))
	}

	base := func() *ec2.RunInstancesInput {
		return &ec2.RunInstancesInput{
			ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeT3Micro,
			MinCount: aws.Int32(1), MaxCount: aws.Int32(1),
		}
	}

	cases := map[string]func(*ec2.RunInstancesInput){
		"unknown_subnet": func(in *ec2.RunInstancesInput) { in.SubnetId = aws.String("subnet-00000000000000000") },
		"zone_mismatch": func(in *ec2.RunInstancesInput) {
			in.SubnetId = aws.String(subnetID)
			in.Placement = &types.Placement{AvailabilityZone: aws.String(testOtherZone)}
		},
		"address_outside_subnet": func(in *ec2.RunInstancesInput) {
			in.SubnetId = aws.String(subnetID)
			in.PrivateIpAddress = aws.String("10.99.1.9")
		},
		"address_in_use": func(in *ec2.RunInstancesInput) {
			in.SubnetId = aws.String(subnetID)
			in.PrivateIpAddress = aws.String("10.74.1.9")
		},
		"address_reserved": func(in *ec2.RunInstancesInput) {
			in.SubnetId = aws.String(subnetID)
			in.PrivateIpAddress = aws.String("10.74.1.2")
		},
		"interface_and_subnet": func(in *ec2.RunInstancesInput) {
			in.SubnetId = aws.String(subnetID)
			in.NetworkInterfaces = []types.InstanceNetworkInterfaceSpecification{{
				DeviceIndex: aws.Int32(0), SubnetId: aws.String(subnetID),
			}}
		},
		"secondary_interface": func(in *ec2.RunInstancesInput) {
			in.NetworkInterfaces = []types.InstanceNetworkInterfaceSpecification{{
				DeviceIndex: aws.Int32(1), SubnetId: aws.String(subnetID),
			}}
		},
		"existing_interface": func(in *ec2.RunInstancesInput) {
			in.NetworkInterfaces = []types.InstanceNetworkInterfaceSpecification{{
				DeviceIndex: aws.Int32(0), NetworkInterfaceId: aws.String("eni-00000000000000000"),
			}}
		},
		"unknown_group": func(in *ec2.RunInstancesInput) {
			in.SubnetId = aws.String(subnetID)
			in.SecurityGroupIds = []string{"sg-00000000000000000"}
		},
	}

	for name, mutate := range cases {
		in := base()
		mutate(in)

		_, err := client.RunInstances(t.Context(), in)
		if err == nil {
			t.Errorf("%s: the launch succeeded", name)

			continue
		}

		// The message of a zone mismatch names the subnet, whose ID is random.
		g := golden.New(t)
		if name == "zone_mismatch" {
			g = golden.New(t, golden.WithIgnoreFields("Message"))
		}

		g.Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}

func TestEC2_RunInstances_Errors(t *testing.T) {
	client := newEC2Client(t)

	base := func() *ec2.RunInstancesInput {
		return &ec2.RunInstancesInput{
			ImageId: aws.String("ami-0a1b2c3d4e5f60001"), InstanceType: types.InstanceTypeT3Micro,
			MinCount: aws.Int32(1), MaxCount: aws.Int32(1),
		}
	}

	rootEbs := func(ebs *types.EbsBlockDevice) []types.BlockDeviceMapping {
		return []types.BlockDeviceMapping{{DeviceName: aws.String("/dev/xvda"), Ebs: ebs}}
	}

	cases := map[string]func(*ec2.RunInstancesInput){
		"user_data_not_base64": func(in *ec2.RunInstancesInput) { in.UserData = aws.String("not base64!") },
		"user_data_too_large": func(in *ec2.RunInstancesInput) {
			in.UserData = aws.String(base64.StdEncoding.EncodeToString(make([]byte, 16385)))
		},
		"shutdown_behavior": func(in *ec2.RunInstancesInput) {
			in.InstanceInitiatedShutdownBehavior = types.ShutdownBehavior("hibernate")
		},
		"metadata_tokens": func(in *ec2.RunInstancesInput) {
			in.MetadataOptions = &types.InstanceMetadataOptionsRequest{HttpTokens: types.HttpTokensState("maybe")}
		},
		"metadata_hop_limit": func(in *ec2.RunInstancesInput) {
			in.MetadataOptions = &types.InstanceMetadataOptionsRequest{HttpPutResponseHopLimit: aws.Int32(65)}
		},
		"credits_on_fixed_performance": func(in *ec2.RunInstancesInput) {
			in.InstanceType = types.InstanceTypeM6iLarge
			in.CreditSpecification = &types.CreditSpecificationRequest{CpuCredits: aws.String("unlimited")}
		},
		"credits_value": func(in *ec2.RunInstancesInput) {
			in.CreditSpecification = &types.CreditSpecificationRequest{CpuCredits: aws.String("burst")}
		},
		"cpu_cores": func(in *ec2.RunInstancesInput) {
			in.CpuOptions = &types.CpuOptionsRequest{CoreCount: aws.Int32(4)}
		},
		"cpu_threads": func(in *ec2.RunInstancesInput) {
			in.CpuOptions = &types.CpuOptionsRequest{ThreadsPerCore: aws.Int32(3)}
		},
		"cpu_options_on_graviton": func(in *ec2.RunInstancesInput) {
			in.InstanceType = types.InstanceTypeT4gSmall
			in.CpuOptions = &types.CpuOptionsRequest{CoreCount: aws.Int32(1)}
		},
		"tenancy": func(in *ec2.RunInstancesInput) {
			in.Placement = &types.Placement{Tenancy: types.Tenancy("shared")}
		},
		"root_smaller_than_image": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = rootEbs(&types.EbsBlockDevice{VolumeSize: aws.Int32(4)})
		},
		"root_type": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = rootEbs(&types.EbsBlockDevice{VolumeType: types.VolumeType("fast")})
		},
		"root_iops_on_gp2": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = rootEbs(&types.EbsBlockDevice{VolumeType: types.VolumeTypeGp2, Iops: aws.Int32(3000)})
		},
		"root_io1_without_iops": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = rootEbs(&types.EbsBlockDevice{VolumeType: types.VolumeTypeIo1})
		},
		"root_kms_without_encryption": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = rootEbs(&types.EbsBlockDevice{KmsKeyId: aws.String("alias/tf")})
		},
		"duplicate_device": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = []types.BlockDeviceMapping{
				{DeviceName: aws.String("/dev/sdf"), Ebs: &types.EbsBlockDevice{VolumeSize: aws.Int32(1)}},
				{DeviceName: aws.String("/dev/sdf"), Ebs: &types.EbsBlockDevice{VolumeSize: aws.Int32(2)}},
			}
		},
		"extra_without_size": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = []types.BlockDeviceMapping{{
				DeviceName: aws.String("/dev/sdf"), Ebs: &types.EbsBlockDevice{VolumeType: types.VolumeTypeGp3},
			}}
		},
		"unknown_snapshot": func(in *ec2.RunInstancesInput) {
			in.BlockDeviceMappings = []types.BlockDeviceMapping{{
				DeviceName: aws.String("/dev/sdf"), Ebs: &types.EbsBlockDevice{SnapshotId: aws.String("snap-00000000000000000")},
			}}
		},
	}

	before := countVolumes(t, client)

	for name, mutate := range cases {
		in := base()
		mutate(in)

		_, err := client.RunInstances(t.Context(), in)
		if err == nil {
			t.Errorf("%s: the launch succeeded", name)

			continue
		}

		golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}

	// A launch that fails changes nothing: no volume is left.
	if after := countVolumes(t, client); after != before {
		t.Errorf("failed launches changed the number of volumes from %d to %d", before, after)
	}
}

// countVolumes returns the number of volumes in the account.
func countVolumes(t *testing.T, client *ec2.Client) int {
	t.Helper()

	n := 0

	pages := ec2.NewDescribeVolumesPaginator(client, &ec2.DescribeVolumesInput{})
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		n += len(page.Volumes)
	}

	return n
}

func TestEC2_RunInstances_Defaults(t *testing.T) {
	client := newEC2Client(t)

	// An image outside the catalog and an instance type outside the described
	// subset launch with the settings AWS applies when the request has none.
	out := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
	})
	golden.New(t, golden.WithIgnoreFields(launchIgnore...)).Assert(t.Name(), out)

	odd := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceType("x9.nano"),
	})

	inst := odd.Instances[0]
	if inst.CpuOptions != nil || inst.RootDeviceName == nil || len(inst.BlockDeviceMappings) != 1 {
		t.Errorf("instance of an unknown type = %+v, want a root volume and no CPU options", inst)
	}
}

func TestEC2_RunInstances_Spot(t *testing.T) {
	client := newEC2Client(t)

	out := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT3Micro,
		InstanceMarketOptions: &types.InstanceMarketOptionsRequest{
			MarketType: types.MarketTypeSpot,
		},
	})

	described, err := client.DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{
		Filters: []types.Filter{
			{Name: aws.String("instance-id"), Values: []string{aws.ToString(out.Instances[0].InstanceId)}},
			{Name: aws.String("instance-lifecycle"), Values: []string{"spot"}},
		},
	})
	if err != nil {
		t.Fatalf("failed to describe instances: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields(launchIgnore...)).Assert(t.Name(), described)
}
