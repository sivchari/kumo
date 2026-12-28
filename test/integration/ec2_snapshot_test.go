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

// createTestSnapshot snapshots a volume and deletes the snapshot on cleanup.
func createTestSnapshot(t *testing.T, client *ec2.Client, input *ec2.CreateSnapshotInput) *ec2.CreateSnapshotOutput {
	t.Helper()

	out, err := client.CreateSnapshot(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to create snapshot: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSnapshot(context.Background(), &ec2.DeleteSnapshotInput{SnapshotId: out.SnapshotId})
	})

	return out
}

func TestEC2_Snapshot_CreateDescribeDelete(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	vol := createTestVolume(t, client, newTestVolumeInput(testZone, 12))

	// A second snapshot, which no selector below may return.
	createTestSnapshot(t, client, &ec2.CreateSnapshotInput{VolumeId: vol.VolumeId})

	created := createTestSnapshot(t, client, &ec2.CreateSnapshotInput{
		VolumeId:    vol.VolumeId,
		Description: aws.String("tf-snapshot-data"),
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeSnapshot,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("tf-snapshot-data")}},
		}},
	})
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_create", created)

	byID, err := client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{SnapshotIds: []string{*created.SnapshotId}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_describe_by_id", byID)

	// Every selector below must select the created snapshot and no other.
	snapFilter := types.Filter{Name: aws.String("snapshot-id"), Values: []string{*created.SnapshotId}}
	selectors := map[string]*ec2.DescribeSnapshotsInput{
		"owner self":     {OwnerIds: []string{"self"}, Filters: []types.Filter{snapFilter}},
		"restorable by":  {RestorableByUserIds: []string{"self"}, Filters: []types.Filter{snapFilter}},
		"volume-id":      {Filters: []types.Filter{snapFilter, {Name: aws.String("volume-id"), Values: []string{*vol.VolumeId}}}},
		"status":         {Filters: []types.Filter{snapFilter, {Name: aws.String("status"), Values: []string{"completed"}}}},
		"description":    {Filters: []types.Filter{snapFilter, {Name: aws.String("description"), Values: []string{"tf-snapshot-*"}}}},
		"volume-size":    {Filters: []types.Filter{snapFilter, {Name: aws.String("volume-size"), Values: []string{"12"}}}},
		"encrypted":      {Filters: []types.Filter{snapFilter, {Name: aws.String("encrypted"), Values: []string{"false"}}}},
		"tag":            {Filters: []types.Filter{snapFilter, {Name: aws.String("tag:Name"), Values: []string{"tf-snapshot-data"}}}},
		"tag-key":        {Filters: []types.Filter{snapFilter, {Name: aws.String("tag-key"), Values: []string{"Name"}}}},
		"storage-tier":   {Filters: []types.Filter{snapFilter, {Name: aws.String("storage-tier"), Values: []string{"standard"}}}},
		"progress":       {Filters: []types.Filter{snapFilter, {Name: aws.String("progress"), Values: []string{"100%"}}}},
		"owner-id":       {Filters: []types.Filter{snapFilter, {Name: aws.String("owner-id"), Values: []string{*created.OwnerId}}}},
		"snapshot by id": {SnapshotIds: []string{*created.SnapshotId}},
	}

	for name, in := range selectors {
		out, err := client.DescribeSnapshots(ctx, in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if len(out.Snapshots) != 1 || *out.Snapshots[0].SnapshotId != *created.SnapshotId {
			t.Errorf("%s selected %d snapshots, want only %s", name, len(out.Snapshots), *created.SnapshotId)
		}
	}

	for name, in := range map[string]*ec2.DescribeSnapshotsInput{
		"owner amazon":   {OwnerIds: []string{"amazon"}, Filters: []types.Filter{snapFilter}},
		"owner other":    {OwnerIds: []string{"111122223333"}, Filters: []types.Filter{snapFilter}},
		"restorable all": {RestorableByUserIds: []string{"all"}, Filters: []types.Filter{snapFilter}},
		"status pending": {Filters: []types.Filter{snapFilter, {Name: aws.String("status"), Values: []string{"pending"}}}},
	} {
		out, err := client.DescribeSnapshots(ctx, in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if len(out.Snapshots) != 0 {
			t.Errorf("%s selected %d snapshots, want none", name, len(out.Snapshots))
		}
	}

	if _, err := client.DeleteSnapshot(ctx, &ec2.DeleteSnapshotInput{SnapshotId: created.SnapshotId}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{SnapshotIds: []string{*created.SnapshotId}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_describe_deleted", asEC2APIError(t, err))

	_, err = client.DeleteSnapshot(ctx, &ec2.DeleteSnapshotInput{SnapshotId: created.SnapshotId})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_delete_twice", asEC2APIError(t, err))
}

func TestEC2_Snapshot_RestoreVolume(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	source := createTestVolume(t, client, &ec2.CreateVolumeInput{
		AvailabilityZone: aws.String(testZone),
		Size:             aws.Int32(10),
		Encrypted:        aws.Bool(true),
	})
	snap := createTestSnapshot(t, client, &ec2.CreateSnapshotInput{VolumeId: source.VolumeId})

	restored := createTestVolume(t, client, &ec2.CreateVolumeInput{
		AvailabilityZone: aws.String(testOtherZone),
		SnapshotId:       snap.SnapshotId,
	})
	golden.New(t, golden.WithIgnoreFields(volumeIgnore...)).Assert(t.Name()+"_restore", restored)

	if aws.ToString(restored.SnapshotId) != *snap.SnapshotId || *restored.Size != 10 || !*restored.Encrypted {
		t.Errorf("restored volume = snapshot %s, size %d, encrypted %v; want %s, 10, true",
			aws.ToString(restored.SnapshotId), aws.ToInt32(restored.Size), aws.ToBool(restored.Encrypted), *snap.SnapshotId)
	}

	_, err := client.CreateVolume(ctx, &ec2.CreateVolumeInput{
		AvailabilityZone: aws.String(testZone),
		SnapshotId:       snap.SnapshotId,
		Size:             aws.Int32(5),
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_restore_too_small", asEC2APIError(t, err))

	// Deleting the volume leaves its snapshot, and the snapshot a volume made from it.
	if _, err := client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: source.VolumeId}); err != nil {
		t.Fatal(err)
	}

	desc, err := client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{SnapshotIds: []string{*snap.SnapshotId}})
	if err != nil || len(desc.Snapshots) != 1 || *desc.Snapshots[0].VolumeId != *source.VolumeId {
		t.Fatalf("snapshot after its volume was deleted = %+v, %v", desc, err)
	}

	if _, err := client.DeleteSnapshot(ctx, &ec2.DeleteSnapshotInput{SnapshotId: snap.SnapshotId}); err != nil {
		t.Fatal(err)
	}

	desc2, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{*restored.VolumeId}})
	if err != nil || len(desc2.Volumes) != 1 {
		t.Fatalf("volume after its snapshot was deleted = %+v, %v", desc2, err)
	}
}

func TestEC2_Snapshot_Pagination(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	vol := createTestVolume(t, client, newTestVolumeInput(testZone, 1))

	const total = 7

	ids := make(map[string]bool, total)

	for range total {
		snap := createTestSnapshot(t, client, &ec2.CreateSnapshotInput{
			VolumeId:    vol.VolumeId,
			Description: aws.String("tf-snapshot-page"),
		})
		ids[*snap.SnapshotId] = true
	}

	filters := []types.Filter{{Name: aws.String("volume-id"), Values: []string{*vol.VolumeId}}}

	var (
		seen  = map[string]bool{}
		token *string
		pages int
	)

	for {
		out, err := client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{
			Filters: filters, MaxResults: aws.Int32(5), NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		pages++

		for _, s := range out.Snapshots {
			seen[*s.SnapshotId] = true
		}

		if token = out.NextToken; token == nil {
			break
		}
	}

	if len(seen) != total || pages < 2 {
		t.Errorf("paging saw %d snapshots in %d pages, want %d in at least 2", len(seen), pages, total)
	}

	for id := range ids {
		if !seen[id] {
			t.Errorf("snapshot %s missing from the pages", id)
		}
	}
}

func TestEC2_Snapshot_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	_, err := client.CreateSnapshot(ctx, &ec2.CreateSnapshotInput{VolumeId: aws.String("vol-0123456789abcdef0")})
	golden.New(t).Assert(t.Name()+"_create_unknown_volume", asEC2APIError(t, err))

	_, err = client.CreateSnapshot(ctx, &ec2.CreateSnapshotInput{VolumeId: aws.String("volume-1")})
	golden.New(t).Assert(t.Name()+"_create_malformed_volume", asEC2APIError(t, err))

	_, err = client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{SnapshotIds: []string{"snap-0123456789abcdef0"}})
	golden.New(t).Assert(t.Name()+"_describe_unknown", asEC2APIError(t, err))

	_, err = client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{SnapshotIds: []string{"snapshot-1"}})
	golden.New(t).Assert(t.Name()+"_describe_malformed", asEC2APIError(t, err))

	_, err = client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{
		Filters: []types.Filter{{Name: aws.String("no-such-filter"), Values: []string{"x"}}},
	})
	golden.New(t).Assert(t.Name()+"_describe_unknown_filter", asEC2APIError(t, err))

	_, err = client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{
		SnapshotIds: []string{"snap-0123456789abcdef0"}, MaxResults: aws.Int32(5),
	})
	golden.New(t).Assert(t.Name()+"_describe_ids_with_max_results", asEC2APIError(t, err))

	_, err = client.DeleteSnapshot(ctx, &ec2.DeleteSnapshotInput{SnapshotId: aws.String("snap-0123456789abcdef0")})
	golden.New(t).Assert(t.Name()+"_delete_unknown", asEC2APIError(t, err))
}
