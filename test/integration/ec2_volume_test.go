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

const (
	testZone      = "us-east-1a"
	testOtherZone = "us-east-1b"
)

// volumeIgnore lists the dynamic fields of the volume and snapshot responses.
var volumeIgnore = []string{
	"VolumeId", "SnapshotId", "CreateTime", "StartTime", "AttachTime", "InstanceId", "OwnerId", "ResultMetadata",
}

// createTestVolume creates a volume and deletes it on cleanup, detaching it
// first when something still holds it.
func createTestVolume(t *testing.T, client *ec2.Client, input *ec2.CreateVolumeInput) *ec2.CreateVolumeOutput {
	t.Helper()

	out, err := client.CreateVolume(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to create volume: %v", err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		_, _ = client.DetachVolume(ctx, &ec2.DetachVolumeInput{VolumeId: out.VolumeId})
		_, _ = client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: out.VolumeId})
	})

	return out
}

func newTestVolumeInput(zone string, size int32) *ec2.CreateVolumeInput {
	return &ec2.CreateVolumeInput{AvailabilityZone: aws.String(zone), Size: aws.Int32(size)}
}

func TestEC2_Volume_CreateDescribeDelete(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	created := createTestVolume(t, client, &ec2.CreateVolumeInput{
		AvailabilityZone: aws.String(testZone),
		Size:             aws.Int32(20),
		VolumeType:       types.VolumeTypeGp3,
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeVolume,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("tf-volume-data")}},
		}},
	})
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_create", created)

	byID, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*created.VolumeId}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_describe_by_id", byID)

	// Every filter below must select the created volume.
	filters := map[string]types.Filter{
		"volume-id":         {Name: aws.String("volume-id"), Values: []string{*created.VolumeId}},
		"status":            {Name: aws.String("status"), Values: []string{"available"}},
		"availability-zone": {Name: aws.String("availability-zone"), Values: []string{testZone}},
		"volume-type":       {Name: aws.String("volume-type"), Values: []string{"gp3"}},
		"size":              {Name: aws.String("size"), Values: []string{"20"}},
		"tag":               {Name: aws.String("tag:Name"), Values: []string{"tf-volume-*"}},
		"tag-key":           {Name: aws.String("tag-key"), Values: []string{"Name"}},
	}

	for name, f := range filters {
		out, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{Filters: []types.Filter{
			f, {Name: aws.String("volume-id"), Values: []string{*created.VolumeId}},
		}})
		if err != nil {
			t.Fatalf("filter %s: %v", name, err)
		}

		if len(out.Volumes) != 1 {
			t.Errorf("filter %s selected %d volumes, want 1", name, len(out.Volumes))
		}
	}

	miss, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{Filters: []types.Filter{
		{Name: aws.String("volume-id"), Values: []string{*created.VolumeId}},
		{Name: aws.String("status"), Values: []string{"in-use"}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if len(miss.Volumes) != 0 {
		t.Errorf("a filter the volume does not satisfy selected %d volumes", len(miss.Volumes))
	}

	if _, err := client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: created.VolumeId}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*created.VolumeId}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_describe_deleted", asEC2APIError(t, err))

	_, err = client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: created.VolumeId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_delete_twice", asEC2APIError(t, err))
}

func TestEC2_Volume_Types(t *testing.T) {
	client := newEC2Client(t)

	gp2 := createTestVolume(t, client, newTestVolumeInput(testZone, 100))
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_gp2", gp2)

	io2 := createTestVolume(t, client, &ec2.CreateVolumeInput{
		AvailabilityZone:   aws.String(testZone),
		Size:               aws.Int32(8),
		VolumeType:         types.VolumeTypeIo2,
		Iops:               aws.Int32(1000),
		MultiAttachEnabled: aws.Bool(true),
	})
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_io2", io2)

	enc := createTestVolume(t, client, &ec2.CreateVolumeInput{
		AvailabilityZone: aws.String(testZone),
		Size:             aws.Int32(1),
		Encrypted:        aws.Bool(true),
	})
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_encrypted", enc)
}

func TestEC2_Volume_AttachDetach(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	instanceID := runTestInstance(t, client)
	vol := createTestVolume(t, client, newTestVolumeInput(testZone, 5))
	other := createTestVolume(t, client, newTestVolumeInput(testZone, 5))
	elsewhere := createTestVolume(t, client, newTestVolumeInput(testOtherZone, 5))

	attached, err := client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId:   vol.VolumeId,
		InstanceId: aws.String(instanceID),
		Device:     aws.String("/dev/sdf"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_attach", attached)

	desc, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*vol.VolumeId}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_describe_attached", desc)

	byInstance, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{Filters: []types.Filter{
		{Name: aws.String("attachment.instance-id"), Values: []string{instanceID}},
		{Name: aws.String("attachment.status"), Values: []string{"attached"}},
		{Name: aws.String("attachment.device"), Values: []string{"/dev/sdf"}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if len(byInstance.Volumes) != 1 || *byInstance.Volumes[0].VolumeId != *vol.VolumeId {
		t.Errorf("attachment filters selected %d volumes, want only %s", len(byInstance.Volumes), *vol.VolumeId)
	}

	inst, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{instanceID}})
	if err != nil {
		t.Fatal(err)
	}

	// The root volume is attached from the launch, next to the new volume.
	devices := map[string]string{}
	for _, m := range inst.Reservations[0].Instances[0].BlockDeviceMappings {
		devices[*m.DeviceName] = *m.Ebs.VolumeId
	}

	if len(devices) != 2 || devices["/dev/sdf"] != *vol.VolumeId || devices["/dev/xvda"] == "" {
		t.Errorf("block device mappings = %v, want the root volume and %s at /dev/sdf", devices, *vol.VolumeId)
	}

	if got := aws.ToString(inst.Reservations[0].Instances[0].Placement.AvailabilityZone); got != testZone {
		t.Errorf("instance zone = %q, want %q", got, testZone)
	}

	_, err = client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: vol.VolumeId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_delete_attached", asEC2APIError(t, err))

	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: vol.VolumeId, InstanceId: aws.String(instanceID), Device: aws.String("/dev/sdg"),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_attach_twice", asEC2APIError(t, err))

	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: other.VolumeId, InstanceId: aws.String(instanceID), Device: aws.String("/dev/sdf"),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_attach_device_in_use", asEC2APIError(t, err))

	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: elsewhere.VolumeId, InstanceId: aws.String(instanceID), Device: aws.String("/dev/sdh"),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_attach_zone_mismatch", asEC2APIError(t, err))

	second := runTestInstance(t, client)
	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: vol.VolumeId, InstanceId: aws.String(second), Device: aws.String("/dev/sdf"),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_attach_second_instance", asEC2APIError(t, err))

	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{second}}); err != nil {
		t.Fatal(err)
	}

	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: other.VolumeId, InstanceId: aws.String(second), Device: aws.String("/dev/sdf"),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_attach_terminated", asEC2APIError(t, err))

	_, err = client.DetachVolume(ctx, &ec2.DetachVolumeInput{
		VolumeId: vol.VolumeId, InstanceId: aws.String("i-00000000000000000"),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_detach_other_instance", asEC2APIError(t, err))

	detached, err := client.DetachVolume(ctx, &ec2.DetachVolumeInput{VolumeId: vol.VolumeId, InstanceId: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_detach", detached)

	after, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*vol.VolumeId}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_describe_detached", after)

	_, err = client.DetachVolume(ctx, &ec2.DetachVolumeInput{VolumeId: vol.VolumeId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_detach_twice", asEC2APIError(t, err))
}

func TestEC2_Volume_TerminateDetaches(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	instanceID := runTestInstance(t, client)
	vol := createTestVolume(t, client, newTestVolumeInput(testZone, 5))

	if _, err := client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: vol.VolumeId, InstanceId: aws.String(instanceID), Device: aws.String("/dev/sdf"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}}); err != nil {
		t.Fatal(err)
	}

	desc, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*vol.VolumeId}})
	if err != nil {
		t.Fatal(err)
	}

	if v := desc.Volumes[0]; v.State != types.VolumeStateAvailable || len(v.Attachments) != 0 {
		t.Errorf("volume after its instance terminated = %s with %d attachments, want available with none", v.State, len(v.Attachments))
	}
}

func TestEC2_Volume_MultiAttach(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	first, second := runTestInstance(t, client), runTestInstance(t, client)
	vol := createTestVolume(t, client, &ec2.CreateVolumeInput{
		AvailabilityZone:   aws.String(testZone),
		Size:               aws.Int32(8),
		VolumeType:         types.VolumeTypeIo1,
		Iops:               aws.Int32(500),
		MultiAttachEnabled: aws.Bool(true),
	})

	for _, id := range []string{first, second} {
		if _, err := client.AttachVolume(ctx, &ec2.AttachVolumeInput{
			VolumeId: vol.VolumeId, InstanceId: aws.String(id), Device: aws.String("/dev/sdf"),
		}); err != nil {
			t.Fatalf("attach to %s: %v", id, err)
		}
	}

	desc, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*vol.VolumeId}})
	if err != nil {
		t.Fatal(err)
	}

	if got := len(desc.Volumes[0].Attachments); got != 2 {
		t.Fatalf("attachments = %d, want 2", got)
	}

	if _, err := client.DetachVolume(ctx, &ec2.DetachVolumeInput{VolumeId: vol.VolumeId, InstanceId: aws.String(first)}); err != nil {
		t.Fatal(err)
	}

	desc, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*vol.VolumeId}})
	if err != nil {
		t.Fatal(err)
	}

	if v := desc.Volumes[0]; v.State != types.VolumeStateInUse || len(v.Attachments) != 1 || *v.Attachments[0].InstanceId != second {
		t.Errorf("volume after one detach = %s %+v, want in-use and held by %s only", v.State, v.Attachments, second)
	}
}

func TestEC2_Volume_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	cases := map[string]*ec2.CreateVolumeInput{
		"create_unknown_zone":       newTestVolumeInput("us-east-1z", 1),
		"create_no_size":            {AvailabilityZone: aws.String(testZone)},
		"create_size_too_small":     {AvailabilityZone: aws.String(testZone), Size: aws.Int32(0)},
		"create_size_too_large":     {AvailabilityZone: aws.String(testZone), Size: aws.Int32(20000)},
		"create_unknown_type":       {AvailabilityZone: aws.String(testZone), Size: aws.Int32(1), VolumeType: "nvme"},
		"create_io1_no_iops":        {AvailabilityZone: aws.String(testZone), Size: aws.Int32(8), VolumeType: types.VolumeTypeIo1},
		"create_gp2_iops":           {AvailabilityZone: aws.String(testZone), Size: aws.Int32(8), Iops: aws.Int32(500)},
		"create_gp2_throughput":     {AvailabilityZone: aws.String(testZone), Size: aws.Int32(8), Throughput: aws.Int32(200)},
		"create_gp3_iops_range":     {AvailabilityZone: aws.String(testZone), Size: aws.Int32(8), VolumeType: types.VolumeTypeGp3, Iops: aws.Int32(100)},
		"create_multi_attach_gp2":   {AvailabilityZone: aws.String(testZone), Size: aws.Int32(8), MultiAttachEnabled: aws.Bool(true)},
		"create_kms_not_encrypted":  {AvailabilityZone: aws.String(testZone), Size: aws.Int32(8), KmsKeyId: aws.String("alias/k")},
		"create_unknown_snapshot":   {AvailabilityZone: aws.String(testZone), SnapshotId: aws.String("snap-0123456789abcdef0")},
		"create_malformed_snapshot": {AvailabilityZone: aws.String(testZone), SnapshotId: aws.String("snapshot-1")},
	}

	for name, input := range cases {
		_, err := client.CreateVolume(ctx, input)
		golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}

	_, err := client.CreateVolume(ctx, &ec2.CreateVolumeInput{AvailabilityZone: aws.String(""), Size: aws.Int32(1)})
	golden.New(t).Assert(t.Name()+"_create_no_zone", asEC2APIError(t, err))

	_, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{"vol-0123456789abcdef0"}})
	golden.New(t).Assert(t.Name()+"_describe_unknown", asEC2APIError(t, err))

	_, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{"volume-1"}})
	golden.New(t).Assert(t.Name()+"_describe_malformed", asEC2APIError(t, err))

	_, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{
		Filters: []types.Filter{{Name: aws.String("no-such-filter"), Values: []string{"x"}}},
	})
	golden.New(t).Assert(t.Name()+"_describe_unknown_filter", asEC2APIError(t, err))

	_, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{MaxResults: aws.Int32(2)})
	golden.New(t).Assert(t.Name()+"_describe_max_results_too_small", asEC2APIError(t, err))

	_, err = client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{"vol-0123456789abcdef0"}, MaxResults: aws.Int32(5)})
	golden.New(t).Assert(t.Name()+"_describe_ids_with_max_results", asEC2APIError(t, err))

	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: aws.String("vol-0123456789abcdef0"), InstanceId: aws.String("i-00000000000000000"), Device: aws.String("/dev/sdf"),
	})
	golden.New(t).Assert(t.Name()+"_attach_unknown_instance", asEC2APIError(t, err))

	instanceID := runTestInstance(t, client)

	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: aws.String("vol-0123456789abcdef0"), InstanceId: aws.String(instanceID), Device: aws.String("/dev/sdf"),
	})
	golden.New(t).Assert(t.Name()+"_attach_unknown_volume", asEC2APIError(t, err))

	_, err = client.AttachVolume(ctx, &ec2.AttachVolumeInput{
		VolumeId: aws.String("vol-0123456789abcdef0"), InstanceId: aws.String(instanceID), Device: aws.String(" "),
	})
	golden.New(t).Assert(t.Name()+"_attach_blank_device", asEC2APIError(t, err))

	_, err = client.DetachVolume(ctx, &ec2.DetachVolumeInput{VolumeId: aws.String("vol-0123456789abcdef0")})
	golden.New(t).Assert(t.Name()+"_detach_unknown", asEC2APIError(t, err))

	_, err = client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: aws.String("vol-0123456789abcdef0")})
	golden.New(t).Assert(t.Name()+"_delete_unknown", asEC2APIError(t, err))
}

func TestEC2_RunInstances_Placement(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	out, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
		Placement:    &types.Placement{AvailabilityZone: aws.String(testOtherZone)},
	})
	if err != nil {
		t.Fatal(err)
	}

	instanceID := *out.Instances[0].InstanceId

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}})
	})

	if got := aws.ToString(out.Instances[0].Placement.AvailabilityZone); got != testOtherZone {
		t.Errorf("RunInstances placement = %q, want %q", got, testOtherZone)
	}

	_, err = client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
		Placement:    &types.Placement{AvailabilityZone: aws.String("us-east-1z")},
	})
	golden.New(t).Assert(t.Name()+"_unknown_zone", asEC2APIError(t, err))
}
