//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	"github.com/aws/aws-sdk-go-v2/service/neptune/types"
	"github.com/sivchari/golden"
)

var neptuneSnapshotIgnore = []string{"DBClusterSnapshotArn", "SnapshotCreateTime", "ClusterCreateTime", "ResultMetadata"}

// createNeptuneClusterForDelete creates a DB cluster and deletes it without a
// final snapshot when the test ends.
func createNeptuneClusterForDelete(t *testing.T, client *neptune.Client, id string) {
	t.Helper()

	if _, err := client.CreateDBCluster(t.Context(), &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(id),
		Engine:              aws.String("neptune"),
		CopyTagsToSnapshot:  aws.Bool(true),
		Tags:                []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}); err != nil {
		t.Fatalf("failed to create cluster %s: %v", id, err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
	})
}

func deleteNeptuneClusterSnapshotOnCleanup(t *testing.T, client *neptune.Client, id string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteDBClusterSnapshot(context.Background(), &neptune.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(id)})
	})
}

func TestNeptune_FinalDBClusterSnapshot(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID, snapshotID := "test-neptune-final-cluster", "test-neptune-final-snapshot"

	deleteNeptuneClusterSnapshotOnCleanup(t, client, snapshotID)
	createNeptuneClusterForDelete(t, client, clusterID)

	if _, err := client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(clusterID),
		FinalDBSnapshotIdentifier: aws.String(snapshotID),
	}); err != nil {
		t.Fatalf("failed to delete with a final snapshot: %v", err)
	}

	byIdentifier, err := client.DescribeDBClusterSnapshots(ctx, &neptune.DescribeDBClusterSnapshotsInput{DBClusterSnapshotIdentifier: aws.String(snapshotID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(neptuneSnapshotIgnore...)).Assert(t.Name()+"_by_identifier", byIdentifier)

	// The cluster is gone, its snapshot is not.
	ofCluster, err := client.DescribeDBClusterSnapshots(ctx, &neptune.DescribeDBClusterSnapshotsInput{
		DBClusterIdentifier: aws.String(clusterID),
		SnapshotType:        aws.String("manual"),
	})
	if err != nil {
		t.Fatal(err)
	}

	automated, err := client.DescribeDBClusterSnapshots(ctx, &neptune.DescribeDBClusterSnapshotsInput{
		DBClusterIdentifier: aws.String(clusterID),
		SnapshotType:        aws.String("automated"),
	})
	if err != nil {
		t.Fatal(err)
	}

	tags, err := client.ListTagsForResource(ctx, &neptune.ListTagsForResourceInput{ResourceName: byIdentifier.DBClusterSnapshots[0].DBClusterSnapshotArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_lookups", map[string]any{
		"of_cluster": len(ofCluster.DBClusterSnapshots),
		"automated":  len(automated.DBClusterSnapshots),
		"tags":       tags.TagList,
	})

	deleted, err := client.DeleteDBClusterSnapshot(ctx, &neptune.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(snapshotID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(neptuneSnapshotIgnore...)).Assert(t.Name()+"_delete", deleted)

	_, goneErr := client.DescribeDBClusterSnapshots(ctx, &neptune.DescribeDBClusterSnapshotsInput{DBClusterSnapshotIdentifier: aws.String(snapshotID)})
	if goneErr == nil {
		t.Fatal("expected the deleted snapshot to be gone")
	}

	golden.New(t).Assert(t.Name()+"_gone", rdsErrorOf(t, goneErr))
}

func TestNeptune_FinalSnapshotErrors(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID, takenID := "test-neptune-final-errors", "test-neptune-final-errors-taken"
	instanceID, unusedID := "test-neptune-final-errors-instance", "test-neptune-final-errors-unused"

	deleteNeptuneClusterSnapshotOnCleanup(t, client, takenID)
	createNeptuneClusterForDelete(t, client, takenID)

	if _, err := client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(takenID),
		FinalDBSnapshotIdentifier: aws.String(takenID),
	}); err != nil {
		t.Fatalf("failed to take a cluster snapshot: %v", err)
	}

	createNeptuneClusterForDelete(t, client, clusterID)

	deleteCluster := func(skip bool, snapshotID string) error {
		input := &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(skip)}
		if snapshotID != "" {
			input.FinalDBSnapshotIdentifier = aws.String(snapshotID)
		}

		_, err := client.DeleteDBCluster(ctx, input)

		return err
	}

	errs := map[string]*rdsError{}
	record := func(name string, err error) {
		t.Helper()

		if err == nil {
			t.Fatalf("%s: expected an error, got nil", name)
		}

		errs[name] = rdsErrorOf(t, err)
	}

	record("neither", deleteCluster(false, ""))
	record("both", deleteCluster(true, unusedID))
	record("invalid_identifier", deleteCluster(false, "two--hyphens"))
	record("identifier_taken", deleteCluster(false, takenID))

	_, err := client.DescribeDBClusterSnapshots(ctx, &neptune.DescribeDBClusterSnapshotsInput{
		DBClusterIdentifier:         aws.String(takenID),
		DBClusterSnapshotIdentifier: aws.String(takenID),
	})
	record("describe_both_identifiers", err)

	_, err = client.DescribeDBClusterSnapshots(ctx, &neptune.DescribeDBClusterSnapshotsInput{MaxRecords: aws.Int32(19)})
	record("describe_max_records", err)

	_, err = client.DeleteDBClusterSnapshot(ctx, &neptune.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(unusedID)})
	record("snapshot_missing", err)

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
	})

	if _, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
	}); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	record("cluster_with_instances", deleteCluster(false, unusedID))

	_, err = client.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{
		DBInstanceIdentifier:      aws.String(instanceID),
		FinalDBSnapshotIdentifier: aws.String(unusedID),
	})
	record("instance_with_identifier", err)

	golden.New(t).Assert(t.Name(), errs)

	// A refused delete leaves what it was asked to delete, and an instance of a
	// cluster needs neither parameter.
	if _, err := client.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)}); err != nil {
		t.Errorf("failed to delete a cluster instance without parameters: %v", err)
	}

	if err := deleteCluster(true, ""); err != nil {
		t.Errorf("failed to delete the cluster: %v", err)
	}
}
