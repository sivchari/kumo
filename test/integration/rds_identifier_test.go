//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/sivchari/golden"
)

// TestRDS_IdentifiersIgnoreCase covers that identifiers are stored in lowercase
// and name the same resource in any case.
func TestRDS_IdentifiersIgnoreCase(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID, instanceID, snapshotID := "Test-Case-Cluster", "Test-Case-Instance", "Test-Case-Snapshot"

	createRDSClusterForDelete(t, client, clusterID)
	createRDSInstanceForDelete(t, client, instanceID, "TEST-CASE-CLUSTER")
	deleteRDSSnapshotOnCleanup(t, client, snapshotID)
	deleteRDSClusterSnapshotOnCleanup(t, client, "test-case-final-cluster")

	_, duplicateInstanceErr := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String("test-case-INSTANCE"),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
	})
	_, duplicateClusterErr := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String("test-case-CLUSTER"),
		Engine:              aws.String("aurora-mysql"),
	})

	snapshot, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
		DBSnapshotIdentifier: aws.String(snapshotID),
		DBInstanceIdentifier: aws.String("test-case-instance"),
	})
	if err != nil {
		t.Fatalf("failed to create snapshot: %v", err)
	}

	instances, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{
		DBInstanceIdentifier: aws.String("TEST-case-instance"),
		Filters:              []types.Filter{{Name: aws.String("db-cluster-id"), Values: []string{clusterID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	clusters, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatal(err)
	}

	snapshots, err := client.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{
		DBSnapshotIdentifier: aws.String("TEST-CASE-SNAPSHOT"),
		DBInstanceIdentifier: aws.String(instanceID),
		Filters:              []types.Filter{{Name: aws.String("db-snapshot-id"), Values: []string{snapshotID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	tags, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{
		ResourceName: aws.String("arn:aws:rds:us-east-1:000000000000:db:Test-Case-Instance"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteDBSnapshot(ctx, &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String(snapshotID)}); err != nil {
		t.Fatalf("failed to delete snapshot: %v", err)
	}

	deleted, err := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(clusterID),
		FinalDBSnapshotIdentifier: aws.String("Test-Case-Final-Cluster"),
	}, withRDSFormParam("DeleteDBInstances", "true"))
	if err != nil {
		t.Fatalf("failed to delete cluster: %v", err)
	}

	clusterSnapshots, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{
		DBClusterSnapshotIdentifier: aws.String("TEST-CASE-FINAL-CLUSTER"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// The cluster is gone, so only the snapshot says what it was taken of.
	ofCluster, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{
		DBClusterIdentifier: aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}

	// A create refuses what a rename does.
	_, invalidInstanceErr := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String("two--hyphens"),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
	})
	_, invalidClusterErr := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String("1-starts-with-a-digit"),
		Engine:              aws.String("aurora-mysql"),
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"invalid_instance":     rdsErrorOf(t, invalidInstanceErr),
		"invalid_cluster":      rdsErrorOf(t, invalidClusterErr),
		"snapshots_of_cluster": len(ofCluster.DBClusterSnapshots),
		"duplicate_instance":   rdsErrorOf(t, duplicateInstanceErr),
		"duplicate_cluster":    rdsErrorOf(t, duplicateClusterErr),
		"snapshot":             aws.ToString(snapshot.DBSnapshot.DBSnapshotIdentifier),
		"snapshot_of":          aws.ToString(snapshot.DBSnapshot.DBInstanceIdentifier),
		"instance":             aws.ToString(instances.DBInstances[0].DBInstanceIdentifier),
		"instance_cluster":     aws.ToString(instances.DBInstances[0].DBClusterIdentifier),
		"cluster_member":       aws.ToString(clusters.DBClusters[0].DBClusterMembers[0].DBInstanceIdentifier),
		"snapshots_found":      len(snapshots.DBSnapshots),
		"tags":                 tags.TagList,
		"deleted_cluster":      aws.ToString(deleted.DBCluster.DBClusterIdentifier),
		"cluster_snapshot":     aws.ToString(clusterSnapshots.DBClusterSnapshots[0].DBClusterSnapshotIdentifier),
	})
}

func TestRDS_ModifyDBInstanceIdentifierCase(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	createRDSInstanceForDelete(t, client, "test-rename-case-instance", "")

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String("test-renamed-case-instance"), SkipFinalSnapshot: aws.Bool(true),
		})
	})

	renamed, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier:    aws.String("TEST-RENAME-CASE-INSTANCE"),
		NewDBInstanceIdentifier: aws.String("Test-Renamed-Case-Instance"),
		ApplyImmediately:        aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := aws.ToString(renamed.DBInstance.DBInstanceIdentifier), "test-renamed-case-instance"; got != want {
		t.Errorf("DBInstanceIdentifier = %q, want %q", got, want)
	}

	// A rename to the same name in another case renames nothing.
	again, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier:    aws.String("test-renamed-case-instance"),
		NewDBInstanceIdentifier: aws.String("TEST-RENAMED-CASE-INSTANCE"),
		ApplyImmediately:        aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := aws.ToString(again.DBInstance.DBInstanceIdentifier), "test-renamed-case-instance"; got != want {
		t.Errorf("DBInstanceIdentifier after a rename in case only = %q, want %q", got, want)
	}
}

// TestRDS_CreateDBSnapshotTags covers which tags a manual snapshot takes.
func TestRDS_CreateDBSnapshotTags(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID := "test-snapshot-tags-instance"
	createRDSInstanceForDelete(t, client, instanceID, "")

	create := func(snapshotID string, tags []types.Tag) []types.Tag {
		deleteRDSSnapshotOnCleanup(t, client, snapshotID)

		out, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
			DBSnapshotIdentifier: aws.String(snapshotID),
			DBInstanceIdentifier: aws.String(instanceID),
			Tags:                 tags,
		})
		if err != nil {
			t.Fatalf("failed to create snapshot %s: %v", snapshotID, err)
		}

		return out.DBSnapshot.TagList
	}

	copied := create("test-snapshot-tags-copied", nil)
	own := create("test-snapshot-tags-own", []types.Tag{{Key: aws.String("owner"), Value: aws.String("test")}})

	if _, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		CopyTagsToSnapshot:   aws.Bool(false),
		ApplyImmediately:     aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"copied":     copied,
		"own":        own,
		"not_copied": create("test-snapshot-tags-none", nil),
	})
}

func TestRDS_CreateDBSnapshotErrors(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID, takenID := "test-snapshot-errors-instance", "test-snapshot-errors-taken"
	createRDSInstanceForDelete(t, client, instanceID, "")
	deleteRDSSnapshotOnCleanup(t, client, takenID)

	create := func(snapshotID, sourceID string) error {
		_, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
			DBSnapshotIdentifier: aws.String(snapshotID),
			DBInstanceIdentifier: aws.String(sourceID),
		})

		return err
	}

	if err := create(takenID, instanceID); err != nil {
		t.Fatalf("failed to create snapshot: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"leading_digit":   rdsErrorOf(t, create("1-snapshot", instanceID)),
		"trailing_hyphen": rdsErrorOf(t, create("snapshot-", instanceID)),
		"underscore":      rdsErrorOf(t, create("snap_shot", instanceID)),
		"taken":           rdsErrorOf(t, create("Test-Snapshot-Errors-Taken", instanceID)),
		"no_instance":     rdsErrorOf(t, create("test-snapshot-errors-unused", "test-snapshot-errors-absent")),
	})
}

// TestRDS_DescribeDBSnapshots covers that the snapshots of an instance are
// paged in the order of their identifiers, filtered, and gone once deleted.
func TestRDS_DescribeDBSnapshots(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	const instanceID, otherID = "test-describe-snapshots", "test-describe-snapshots-other"

	createRDSInstanceForDelete(t, client, instanceID, "")
	createRDSInstanceForDelete(t, client, otherID, "")

	create := func(snapshotID, sourceID string) {
		t.Helper()

		deleteRDSSnapshotOnCleanup(t, client, snapshotID)

		if _, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
			DBSnapshotIdentifier: aws.String(snapshotID),
			DBInstanceIdentifier: aws.String(sourceID),
		}); err != nil {
			t.Fatalf("failed to create snapshot %s: %v", snapshotID, err)
		}
	}

	const total = 21

	want := make([]string, 0, total)

	for i := range total {
		id := fmt.Sprintf("test-describe-snapshot-%02d", i)
		create(id, instanceID)

		want = append(want, id)
	}

	create("test-describe-snapshot-other", otherID)

	describe := func(input *rds.DescribeDBSnapshotsInput) ([]string, *string) {
		t.Helper()

		out, err := client.DescribeDBSnapshots(ctx, input)
		if err != nil {
			t.Fatalf("failed to describe snapshots: %v", err)
		}

		ids := make([]string, 0, len(out.DBSnapshots))
		for i := range out.DBSnapshots {
			ids = append(ids, aws.ToString(out.DBSnapshots[i].DBSnapshotIdentifier))
		}

		return ids, out.Marker
	}

	first, marker := describe(&rds.DescribeDBSnapshotsInput{
		DBInstanceIdentifier: aws.String(instanceID), MaxRecords: aws.Int32(20),
	})
	if marker == nil {
		t.Fatalf("first page of %d snapshots has no marker", len(first))
	}

	rest, marker := describe(&rds.DescribeDBSnapshotsInput{
		DBInstanceIdentifier: aws.String(instanceID), MaxRecords: aws.Int32(20), Marker: marker,
	})
	if got := slices.Concat(first, rest); !slices.Equal(got, want) || marker != nil {
		t.Errorf("snapshots = %v (marker %v), want %v", got, aws.ToString(marker), want)
	}

	filtered, _ := describe(&rds.DescribeDBSnapshotsInput{
		Filters: []types.Filter{{Name: aws.String("db-snapshot-id"), Values: []string{want[1]}}},
	})
	if !slices.Equal(filtered, want[1:2]) {
		t.Errorf("filtered snapshots = %v, want %v", filtered, want[1:2])
	}

	if _, err := client.DeleteDBSnapshot(ctx, &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String(want[0])}); err != nil {
		t.Fatalf("failed to delete snapshot: %v", err)
	}

	_, err := client.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{DBSnapshotIdentifier: aws.String(want[0])})
	if code := clusterGroupErrorCode(err); code != "DBSnapshotNotFound" {
		t.Errorf("describe a deleted snapshot: code %q, want DBSnapshotNotFound", code)
	}
}

func TestRDS_DBSnapshotAttributes(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID, snapshotID := "test-attributes-instance", "test-attributes-snapshot"
	createRDSInstanceForDelete(t, client, instanceID, "")
	deleteRDSSnapshotOnCleanup(t, client, snapshotID)

	if _, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
		DBSnapshotIdentifier: aws.String(snapshotID),
		DBInstanceIdentifier: aws.String(instanceID),
	}); err != nil {
		t.Fatalf("failed to create snapshot: %v", err)
	}

	describe := func() *types.DBSnapshotAttributesResult {
		out, err := client.DescribeDBSnapshotAttributes(ctx, &rds.DescribeDBSnapshotAttributesInput{
			DBSnapshotIdentifier: aws.String("Test-Attributes-Snapshot"),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.DBSnapshotAttributesResult
	}

	modify := func(add, remove []string) *types.DBSnapshotAttributesResult {
		out, err := client.ModifyDBSnapshotAttribute(ctx, &rds.ModifyDBSnapshotAttributeInput{
			DBSnapshotIdentifier: aws.String(snapshotID),
			AttributeName:        aws.String("restore"),
			ValuesToAdd:          add,
			ValuesToRemove:       remove,
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.DBSnapshotAttributesResult
	}

	initial := describe()
	// A leading zero and none, since the server reads form values as numbers.
	added := modify([]string{"012345678901", "123456789012"}, nil)
	public := modify([]string{"all"}, []string{"012345678901"})

	golden.New(t).Assert(t.Name(), map[string]any{
		"initial":   initial,
		"added":     added,
		"public":    public,
		"described": describe(),
	})
}

func TestRDS_DBSnapshotAttributeErrors(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID, snapshotID := "test-attribute-errors-instance", "test-attribute-errors-snapshot"
	encryptedID := "test-attribute-errors-encrypted"

	createRDSInstanceForDelete(t, client, instanceID, "")
	deleteRDSSnapshotOnCleanup(t, client, snapshotID)
	deleteRDSSnapshotOnCleanup(t, client, encryptedID)

	if _, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(encryptedID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		StorageEncrypted:     aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(encryptedID), SkipFinalSnapshot: aws.Bool(true),
		})
	})

	for snapshot, source := range map[string]string{snapshotID: instanceID, encryptedID: encryptedID} {
		if _, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
			DBSnapshotIdentifier: aws.String(snapshot),
			DBInstanceIdentifier: aws.String(source),
		}); err != nil {
			t.Fatalf("failed to create snapshot %s: %v", snapshot, err)
		}
	}

	modify := func(id, attribute string, add ...string) error {
		_, err := client.ModifyDBSnapshotAttribute(ctx, &rds.ModifyDBSnapshotAttributeInput{
			DBSnapshotIdentifier: aws.String(id),
			AttributeName:        aws.String(attribute),
			ValuesToAdd:          add,
		})

		return err
	}

	tooMany := make([]string, 0, 21)
	for i := range 21 {
		tooMany = append(tooMany, fmt.Sprintf("%012d", i))
	}

	_, missingErr := client.DescribeDBSnapshotAttributes(ctx, &rds.DescribeDBSnapshotAttributesInput{
		DBSnapshotIdentifier: aws.String("test-attribute-errors-absent"),
	})

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"describe_missing":  rdsErrorOf(t, missingErr),
		"modify_missing":    rdsErrorOf(t, modify("test-attribute-errors-absent", "restore", "all")),
		"unknown_attribute": rdsErrorOf(t, modify(snapshotID, "copy", "all")),
		"not_an_account":    rdsErrorOf(t, modify(snapshotID, "restore", "everyone")),
		"encrypted_public":  rdsErrorOf(t, modify(encryptedID, "restore", "all")),
		"too_many_accounts": rdsErrorOf(t, modify(snapshotID, "restore", tooMany...)),
	})
}
