package rds

import (
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// An option overrides the skipFinalSnapshot argument of a delete.
func TestMemoryStorage_Delete_SkipFinalSnapshotOption(t *testing.T) {
	t.Parallel()

	const instanceID, clusterID = "skip-instance", "skip-cluster"

	storage := NewMemoryStorage()
	ctx := t.Context()

	if _, err := storage.CreateDBCluster(ctx, &CreateDBClusterInput{DBClusterIdentifier: clusterID, Engine: "aurora-postgresql"}); err != nil {
		t.Fatal(err)
	}

	if _, err := storage.CreateDBInstance(ctx, &CreateDBInstanceInput{DBInstanceIdentifier: instanceID, Engine: "postgres"}); err != nil {
		t.Fatal(err)
	}

	if _, err := storage.DeleteDBInstance(ctx, instanceID, false, rdsapi.WithSkipFinalSnapshot(true)); err != nil {
		t.Errorf("DeleteDBInstance: %v", err)
	}

	if _, err := storage.DeleteDBCluster(ctx, clusterID, false, rdsapi.WithSkipFinalSnapshot(true)); err != nil {
		t.Errorf("DeleteDBCluster: %v", err)
	}
}
