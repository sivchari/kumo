//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/docdb"
	"github.com/aws/aws-sdk-go-v2/service/docdb/types"
	"github.com/sivchari/golden"
)

var docDBSnapshotIgnore = []string{"DBClusterSnapshotArn", "SnapshotCreateTime", "ClusterCreateTime", "ResultMetadata"}

// createDocDBClusterForDelete creates a DB cluster and deletes it without a
// final snapshot when the test ends.
func createDocDBClusterForDelete(t *testing.T, client *docdb.Client, id string) {
	t.Helper()

	if _, err := client.CreateDBCluster(t.Context(), &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(id),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("demo"),
		MasterUserPassword:  aws.String("demo-password"),
		Tags:                []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}); err != nil {
		t.Fatalf("failed to create cluster %s: %v", id, err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
	})
}

func deleteDocDBClusterSnapshotOnCleanup(t *testing.T, client *docdb.Client, id string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteDBClusterSnapshot(context.Background(), &docdb.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(id)})
	})
}

func TestDocDB_FinalDBClusterSnapshot(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID, snapshotID := "test-docdb-final-cluster", "test-docdb-final-snapshot"

	deleteDocDBClusterSnapshotOnCleanup(t, client, snapshotID)
	createDocDBClusterForDelete(t, client, clusterID)

	if _, err := client.DeleteDBCluster(ctx, &docdb.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(clusterID),
		FinalDBSnapshotIdentifier: aws.String(snapshotID),
	}); err != nil {
		t.Fatalf("failed to delete with a final snapshot: %v", err)
	}

	// The cluster is gone, its snapshot is not.
	described, err := client.DescribeDBClusterSnapshots(ctx, &docdb.DescribeDBClusterSnapshotsInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(docDBSnapshotIgnore...)).Assert(t.Name()+"_describe", described)

	arn := described.DBClusterSnapshots[0].DBClusterSnapshotArn
	if _, err := client.AddTagsToResource(ctx, &docdb.AddTagsToResourceInput{
		ResourceName: arn, Tags: []types.Tag{{Key: aws.String("added"), Value: aws.String("later")}},
	}); err != nil {
		t.Fatalf("failed to tag the snapshot: %v", err)
	}

	tags, err := client.ListTagsForResource(ctx, &docdb.ListTagsForResourceInput{ResourceName: arn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags", tags)

	deleted, err := client.DeleteDBClusterSnapshot(ctx, &docdb.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(snapshotID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(docDBSnapshotIgnore...)).Assert(t.Name()+"_delete", deleted)

	_, goneErr := client.DescribeDBClusterSnapshots(ctx, &docdb.DescribeDBClusterSnapshotsInput{DBClusterSnapshotIdentifier: aws.String(snapshotID)})
	if goneErr == nil {
		t.Fatal("expected the deleted snapshot to be gone")
	}

	golden.New(t).Assert(t.Name()+"_gone", rdsErrorOf(t, goneErr))
}

func TestDocDB_FinalSnapshotErrors(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID, takenID := "test-docdb-final-errors", "test-docdb-final-errors-taken"
	unusedID := "test-docdb-final-errors-unused"

	deleteDocDBClusterSnapshotOnCleanup(t, client, takenID)
	createDocDBClusterForDelete(t, client, takenID)

	if _, err := client.DeleteDBCluster(ctx, &docdb.DeleteDBClusterInput{
		DBClusterIdentifier:       aws.String(takenID),
		FinalDBSnapshotIdentifier: aws.String(takenID),
	}); err != nil {
		t.Fatalf("failed to take a cluster snapshot: %v", err)
	}

	createDocDBClusterForDelete(t, client, clusterID)

	deleteCluster := func(skip bool, snapshotID string) error {
		input := &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(skip)}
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
	record("invalid_identifier", deleteCluster(false, "ends-with-hyphen-"))
	record("identifier_taken", deleteCluster(false, takenID))

	_, err := client.DeleteDBClusterSnapshot(ctx, &docdb.DeleteDBClusterSnapshotInput{DBClusterSnapshotIdentifier: aws.String(unusedID)})
	record("snapshot_missing", err)

	golden.New(t).Assert(t.Name(), errs)

	// A refused delete leaves what it was asked to delete.
	if err := deleteCluster(true, ""); err != nil {
		t.Errorf("failed to delete the cluster: %v", err)
	}
}
