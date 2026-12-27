package documentdb

import (
	"encoding/json"
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// shoutedCluster is how the tests spell the cluster "my-docs" to name it.
const shoutedCluster = "MY-DOCS"

// createMixedCase creates the cluster "my-docs" with the instance "my-node",
// spelling their identifiers otherwise.
func createMixedCase(t *testing.T, storage *MemoryStorage) {
	t.Helper()

	ctx := t.Context()

	cluster, err := storage.CreateDBCluster(ctx, &CreateDBClusterInput{DBClusterIdentifier: "My-Docs"})
	if err != nil || cluster.DBClusterIdentifier != "my-docs" {
		t.Fatalf("CreateDBCluster = %+v, %v", cluster, err)
	}

	instance, err := storage.CreateDBInstance(ctx, &CreateDBInstanceInput{DBInstanceIdentifier: "My-Node", DBClusterIdentifier: shoutedCluster})
	if err != nil || instance.DBInstanceIdentifier != "my-node" || instance.DBClusterIdentifier != "my-docs" {
		t.Fatalf("CreateDBInstance = %+v, %v", instance, err)
	}
}

// Identifiers are stored in lowercase, and each is taken in any case.
func TestMemoryStorage_Identifiers_AnyCase(t *testing.T) {
	t.Parallel()

	ctx, storage := t.Context(), NewMemoryStorage()
	createMixedCase(t, storage)

	if _, err := storage.CreateDBCluster(ctx, &CreateDBClusterInput{DBClusterIdentifier: shoutedCluster}); err == nil {
		t.Error("CreateDBCluster took an identifier that differs in case only")
	}

	if _, err := storage.CreateDBInstance(ctx, &CreateDBInstanceInput{DBInstanceIdentifier: "MY-NODE"}); err == nil {
		t.Error("CreateDBInstance took an identifier that differs in case only")
	}

	if _, err := storage.ListTagsForResource(ctx, "arn:aws:rds:us-east-1:000000000000:db:MY-NODE"); err != nil {
		t.Errorf("ListTagsForResource: %v", err)
	}
}

// Renames, deletes and final snapshots take and keep lowercase identifiers.
func TestMemoryStorage_RenameAndDelete_AnyCase(t *testing.T) {
	t.Parallel()

	ctx, storage := t.Context(), NewMemoryStorage()
	createMixedCase(t, storage)

	renamed, err := storage.ModifyDBInstance(ctx, &ModifyDBInstanceInput{DBInstanceIdentifier: "MY-NODE", NewDBInstanceIdentifier: "New-Node"})
	if err != nil || renamed.DBInstanceIdentifier != "new-node" {
		t.Fatalf("ModifyDBInstance = %+v, %v", renamed, err)
	}

	moved, err := storage.ModifyDBCluster(ctx, &ModifyDBClusterInput{DBClusterIdentifier: shoutedCluster, NewDBClusterIdentifier: "New-Docs"})
	if err != nil || moved.DBClusterIdentifier != "new-docs" {
		t.Fatalf("ModifyDBCluster = %+v, %v", moved, err)
	}

	if _, err := storage.DescribeDBClusters(ctx, "NEW-DOCS"); err != nil {
		t.Errorf("DescribeDBClusters: %v", err)
	}

	if _, err := storage.DescribeDBInstances(ctx, "NEW-NODE"); err != nil {
		t.Errorf("DescribeDBInstances: %v", err)
	}

	if _, err := storage.DeleteDBInstance(ctx, "NEW-NODE", true); err != nil {
		t.Fatalf("DeleteDBInstance: %v", err)
	}

	if _, err := storage.DeleteDBCluster(ctx, "NEW-DOCS", false, rdsapi.WithFinalSnapshot("Last-Snap")); err != nil {
		t.Fatalf("DeleteDBCluster: %v", err)
	}

	snapshots, err := storage.DescribeDBClusterSnapshots(ctx, "LAST-SNAP")
	if err != nil || snapshots[0].DBClusterSnapshotIdentifier != "last-snap" || snapshots[0].DBClusterIdentifier != "new-docs" {
		t.Fatalf("DescribeDBClusterSnapshots = %+v, %v", snapshots, err)
	}

	if _, err := storage.DeleteDBClusterSnapshot(ctx, "Last-SNAP"); err != nil {
		t.Errorf("DeleteDBClusterSnapshot: %v", err)
	}
}

// Resources that earlier versions saved keep their spelling, are found in any
// case, and an exact match wins between two that differ in case only.
func TestMemoryStorage_SavedIdentifiers_AnyCase(t *testing.T) {
	t.Parallel()

	const saved = `{
		"clusters": {
			"Old-Docs": {"DBClusterIdentifier": "Old-Docs", "DBClusterArn": "arn:aws:rds:us-east-1:000000000000:cluster:Old-Docs",
				"DBClusterMembers": [{"DBInstanceIdentifier": "Old-Node", "IsClusterWriter": true}]},
			"Twin": {"DBClusterIdentifier": "Twin"},
			"twin": {"DBClusterIdentifier": "twin"}
		},
		"instances": {"Old-Node": {"DBInstanceIdentifier": "Old-Node", "DBClusterIdentifier": "Old-Docs"}},
		"clusterSnapshots": {"Old-Snap": {"DBClusterSnapshotIdentifier": "Old-Snap"}}
	}`

	ctx, storage := t.Context(), NewMemoryStorage()
	if err := json.Unmarshal([]byte(saved), storage); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"Twin", "twin"} {
		if got, err := storage.DescribeDBClusters(ctx, id); err != nil || got[0].DBClusterIdentifier != id {
			t.Errorf("DescribeDBClusters(%q) = %+v, %v", id, got, err)
		}
	}

	if got, err := storage.DescribeDBClusters(ctx, "old-docs"); err != nil || got[0].DBClusterIdentifier != "Old-Docs" {
		t.Errorf("DescribeDBClusters = %+v, %v", got, err)
	}

	if _, err := storage.ListTagsForResource(ctx, "arn:aws:rds:us-east-1:000000000000:cluster:old-docs"); err != nil {
		t.Errorf("ListTagsForResource: %v", err)
	}

	if got, err := storage.DescribeDBClusterSnapshots(ctx, "old-snap"); err != nil || got[0].DBClusterSnapshotIdentifier != "Old-Snap" {
		t.Errorf("DescribeDBClusterSnapshots = %+v, %v", got, err)
	}

	if _, err := storage.DeleteDBInstance(ctx, "OLD-NODE", true); err != nil {
		t.Fatalf("DeleteDBInstance: %v", err)
	}

	if _, err := storage.DeleteDBCluster(ctx, "OLD-DOCS", false, rdsapi.WithFinalSnapshot("OLD-SNAP")); err == nil {
		t.Error("the final snapshot took an identifier that differs in case only")
	}

	deleted, err := storage.DeleteDBCluster(ctx, "OLD-DOCS", true)
	if err != nil || len(deleted.DBClusterMembers) != 0 {
		t.Errorf("DeleteDBCluster = %+v, %v", deleted, err)
	}
}
