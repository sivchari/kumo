//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/sivchari/golden"
)

var rdsSnapshotIgnore = []string{
	"DBSnapshotArn", "DBClusterSnapshotArn", "DBInstanceArn", "DBClusterArn", "DbiResourceId", "DbClusterResourceId",
	"SnapshotCreateTime", "ClusterCreateTime", "InstanceCreateTime", "Address", "Endpoint", "ReaderEndpoint", "ResultMetadata",
}

// createRDSInstanceForDelete creates a DB instance, in the cluster clusterID if
// it is not empty, and deletes it without a final snapshot when the test ends.
func createRDSInstanceForDelete(t *testing.T, client *rds.Client, id, clusterID string) {
	t.Helper()

	input := &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(id),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		CopyTagsToSnapshot:   aws.Bool(true),
		Tags:                 []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}
	if clusterID != "" {
		input.DBClusterIdentifier = aws.String(clusterID)
		input.Engine = aws.String("aurora-mysql")
	}

	if _, err := client.CreateDBInstance(t.Context(), input); err != nil {
		t.Fatalf("failed to create instance %s: %v", id, err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
	})
}

// createRDSClusterForDelete is createRDSInstanceForDelete for an Aurora cluster.
func createRDSClusterForDelete(t *testing.T, client *rds.Client, id string) {
	t.Helper()

	if _, err := client.CreateDBCluster(t.Context(), &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(id),
		Engine:              aws.String("aurora-mysql"),
		CopyTagsToSnapshot:  aws.Bool(true),
		Tags:                []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}); err != nil {
		t.Fatalf("failed to create cluster %s: %v", id, err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
	})
}

func deleteRDSSnapshotOnCleanup(t *testing.T, client *rds.Client, id string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteDBSnapshot(context.Background(), &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String(id)})
	})
}

func deleteRDSClusterSnapshotOnCleanup(t *testing.T, client *rds.Client, id string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteDBClusterSnapshot(context.Background(), &rds.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(id)})
	})
}

func TestRDS_FinalDBSnapshot(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID, snapshotID := "test-final-snapshot-instance", "test-final-snapshot-of-instance"

	deleteRDSSnapshotOnCleanup(t, client, snapshotID)
	createRDSInstanceForDelete(t, client, instanceID, "")

	source, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{
		DBInstanceIdentifier:      aws.String(instanceID),
		FinalDBSnapshotIdentifier: aws.String(snapshotID),
	}); err != nil {
		t.Fatalf("failed to delete with a final snapshot: %v", err)
	}

	byIdentifier, err := client.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{DBSnapshotIdentifier: aws.String(snapshotID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSnapshotIgnore...)).Assert(t.Name()+"_by_identifier", byIdentifier)

	// The golden file ignores the resource ID, which is that of the instance.
	want := aws.ToString(source.DBInstances[0].DbiResourceId)
	if got := aws.ToString(byIdentifier.DBSnapshots[0].DbiResourceId); want == "" || got != want {
		t.Errorf("snapshot DbiResourceId = %q, want %q", got, want)
	}

	// The instance is gone, its snapshot is not.
	filtered, err := client.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{
		DBInstanceIdentifier: aws.String(instanceID),
		SnapshotType:         aws.String("manual"),
		Filters:              []types.Filter{{Name: aws.String("db-snapshot-id"), Values: []string{snapshotID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	automated, err := client.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{
		DBInstanceIdentifier: aws.String(instanceID),
		SnapshotType:         aws.String("automated"),
	})
	if err != nil {
		t.Fatal(err)
	}

	tags, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: byIdentifier.DBSnapshots[0].DBSnapshotArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_lookups", map[string]any{
		"of_instance": len(filtered.DBSnapshots),
		"automated":   len(automated.DBSnapshots),
		"tags":        tags.TagList,
	})
}

// assertRDSTagAdded adds a tag to the resource arn names and reads it back.
func assertRDSTagAdded(t *testing.T, client *rds.Client, arn string) {
	t.Helper()

	if _, err := client.AddTagsToResource(t.Context(), &rds.AddTagsToResourceInput{
		ResourceName: aws.String(arn),
		Tags:         []types.Tag{{Key: aws.String("added"), Value: aws.String("later")}},
	}); err != nil {
		t.Fatalf("failed to tag %s: %v", arn, err)
	}

	out, err := client.ListTagsForResource(t.Context(), &rds.ListTagsForResourceInput{ResourceName: aws.String(arn)})
	if err != nil {
		t.Fatalf("failed to list the tags of %s: %v", arn, err)
	}

	if !slices.ContainsFunc(out.TagList, func(tag types.Tag) bool { return aws.ToString(tag.Key) == "added" }) {
		t.Errorf("tags of %s = %v, want the added one", arn, out.TagList)
	}
}

func TestRDS_FinalDBClusterSnapshot(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID, snapshotID := "test-final-snapshot-cluster", "test-final-snapshot-of-cluster"

	deleteRDSClusterSnapshotOnCleanup(t, client, snapshotID)
	createRDSClusterForDelete(t, client, clusterID)

	cluster, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(clusterID),
		FinalDBSnapshotIdentifier: aws.String(snapshotID),
	}); err != nil {
		t.Fatalf("failed to delete with a final snapshot: %v", err)
	}

	described, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSnapshotIgnore...)).Assert(t.Name()+"_describe", described)

	// The snapshot keeps the resource ID of its cluster.
	ofResource, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{
		DbClusterResourceId: cluster.DBClusters[0].DbClusterResourceId,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(ofResource.DBClusterSnapshots) != 1 {
		t.Errorf("snapshots of the resource ID = %d, want 1", len(ofResource.DBClusterSnapshots))
	}

	byResourceID, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{DbClusterResourceId: aws.String("cluster-UNKNOWN")})
	if err != nil {
		t.Fatal(err)
	}

	if len(byResourceID.DBClusterSnapshots) != 0 {
		t.Errorf("snapshots of an unknown resource ID = %d, want 0", len(byResourceID.DBClusterSnapshots))
	}

	filtered, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{
		Filters: []types.Filter{{Name: aws.String("db-cluster-snapshot-id"), Values: []string{"unknown"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(filtered.DBClusterSnapshots) != 0 {
		t.Errorf("snapshots filtered by an unknown identifier = %d, want 0", len(filtered.DBClusterSnapshots))
	}

	assertRDSTagAdded(t, client, aws.ToString(described.DBClusterSnapshots[0].DBClusterSnapshotArn))

	deleted, err := client.DeleteDBClusterSnapshot(ctx, &rds.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(snapshotID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSnapshotIgnore...)).Assert(t.Name()+"_delete", deleted)
}

// DeleteDBInstances makes no difference to a cluster without instances, of
// whatever engine.
func TestRDS_DeleteEmptyClusterWithInstances(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID := "test-delete-empty-mysql-cluster"

	if _, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("mysql"),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	if _, err := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		SkipFinalSnapshot:   aws.Bool(true),
	}, withRDSFormParam("DeleteDBInstances", "true")); err != nil {
		t.Fatalf("failed to delete the empty cluster: %v", err)
	}
}

// The members of an Aurora cluster need neither parameter, and the cluster takes
// its final snapshot when it deletes them itself.
func TestRDS_FinalSnapshotOfAuroraCluster(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID, snapshotID := "test-final-snapshot-aurora", "test-final-snapshot-of-aurora"
	writerID, readerID := "test-final-snapshot-writer", "test-final-snapshot-reader"

	deleteRDSClusterSnapshotOnCleanup(t, client, snapshotID)
	createRDSClusterForDelete(t, client, clusterID)
	createRDSInstanceForDelete(t, client, writerID, clusterID)
	createRDSInstanceForDelete(t, client, readerID, clusterID)

	_, namedErr := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{
		DBInstanceIdentifier:      aws.String(readerID),
		FinalDBSnapshotIdentifier: aws.String(snapshotID),
	})
	if namedErr == nil {
		t.Fatal("expected a cluster instance with a final snapshot identifier to be refused")
	}

	golden.New(t).Assert(t.Name()+"_member_with_identifier", rdsErrorOf(t, namedErr))

	if _, err := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(readerID)}); err != nil {
		t.Fatalf("failed to delete a cluster instance without parameters: %v", err)
	}

	if _, err := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(clusterID),
		FinalDBSnapshotIdentifier: aws.String(snapshotID),
	}, withRDSFormParam("DeleteDBInstances", "true")); err != nil {
		t.Fatalf("failed to delete the cluster with its instances: %v", err)
	}

	described, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{
		Filters: []types.Filter{{Name: aws.String("db-cluster-id"), Values: []string{clusterID}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSnapshotIgnore...)).Assert(t.Name()+"_describe", described)
}

func TestRDS_FinalSnapshotErrors(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID, clusterID := "test-final-errors-instance", "test-final-errors-cluster"
	takenID, takenClusterID := "test-final-errors-taken", "test-final-errors-taken-cluster"
	unusedID := "test-final-errors-unused"

	deleteRDSSnapshotOnCleanup(t, client, takenID)
	deleteRDSClusterSnapshotOnCleanup(t, client, takenClusterID)
	createRDSInstanceForDelete(t, client, instanceID, "")
	createRDSClusterForDelete(t, client, clusterID)

	if _, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
		DBSnapshotIdentifier: aws.String(takenID),
		DBInstanceIdentifier: aws.String(instanceID),
	}); err != nil {
		t.Fatalf("failed to create snapshot: %v", err)
	}

	createRDSClusterForDelete(t, client, takenClusterID)

	if _, err := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(takenClusterID),
		FinalDBSnapshotIdentifier: aws.String(takenClusterID),
	}); err != nil {
		t.Fatalf("failed to take a cluster snapshot: %v", err)
	}

	deleteInstance := func(skip bool, snapshotID string) error {
		input := &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID), SkipFinalSnapshot: aws.Bool(skip)}
		if snapshotID != "" {
			input.FinalDBSnapshotIdentifier = aws.String(snapshotID)
		}

		_, err := client.DeleteDBInstance(ctx, input)

		return err
	}
	deleteCluster := func(skip bool, snapshotID string, opts ...func(*rds.Options)) error {
		input := &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(skip)}
		if snapshotID != "" {
			input.FinalDBSnapshotIdentifier = aws.String(snapshotID)
		}

		_, err := client.DeleteDBCluster(ctx, input, opts...)

		return err
	}

	_, missingSnapshotErr := client.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{DBSnapshotIdentifier: aws.String(unusedID)})
	_, missingClusterSnapshotErr := client.DeleteDBClusterSnapshot(ctx, &rds.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(unusedID)})

	cases := []struct {
		name string
		err  error
	}{
		{name: "instance_neither", err: deleteInstance(false, "")},
		{name: "instance_both", err: deleteInstance(true, unusedID)},
		{name: "instance_invalid_identifier", err: deleteInstance(false, "ends-with-hyphen-")},
		{name: "instance_identifier_taken", err: deleteInstance(false, takenID)},
		{name: "cluster_neither", err: deleteCluster(false, "")},
		{name: "cluster_both", err: deleteCluster(true, unusedID)},
		{name: "cluster_invalid_identifier", err: deleteCluster(false, "two--hyphens")},
		{name: "cluster_identifier_taken", err: deleteCluster(false, takenClusterID)},
		{name: "cluster_with_instances_neither", err: deleteCluster(false, "", withRDSFormParam("DeleteDBInstances", "true"))},
		{name: "snapshot_missing", err: missingSnapshotErr},
		{name: "cluster_snapshot_missing", err: missingClusterSnapshotErr},
	}

	errs := make(map[string]*rdsError, len(cases))

	for _, tc := range cases {
		if tc.err == nil {
			t.Fatalf("%s: expected an error, got nil", tc.name)
		}

		errs[tc.name] = rdsErrorOf(t, tc.err)
	}

	golden.New(t).Assert(t.Name(), errs)

	// A refused delete leaves what it was asked to delete.
	if _, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)}); err != nil {
		t.Errorf("the instance is gone: %v", err)
	}

	if _, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)}); err != nil {
		t.Errorf("the cluster is gone: %v", err)
	}
}
