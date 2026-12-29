package documentdb

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// What a server with a data directory held is there after a restart.
func TestMemoryStorage_KeepsEverythingAcrossRestarts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	storage := NewMemoryStorage(WithDataDir(dir))
	tags := []Tag{{Key: "env", Value: "test"}}

	_, clusterErr := storage.CreateDBCluster(t.Context(), &CreateDBClusterInput{DBClusterIdentifier: "kept", Tags: tags})
	_, instanceErr := storage.CreateDBInstance(t.Context(), &CreateDBInstanceInput{
		DBInstanceIdentifier: "node", DBClusterIdentifier: "kept", Tags: tags,
	})

	// A cluster snapshot is made by deleting a cluster with one.
	_, doomedErr := storage.CreateDBCluster(t.Context(), &CreateDBClusterInput{DBClusterIdentifier: "doomed"})
	_, deleteErr := storage.DeleteDBCluster(t.Context(), "doomed", false, rdsapi.WithFinalSnapshot("last"))

	if err := errors.Join(clusterErr, instanceErr, doomedErr, deleteErr); err != nil {
		t.Fatal(err)
	}

	describe := func(storage *MemoryStorage) string {
		clusters, clusterErr := storage.DescribeDBClusters(t.Context(), "kept")
		instances, instanceErr := storage.DescribeDBInstances(t.Context(), "node")
		snapshots, snapshotErr := storage.DescribeDBClusterSnapshots(t.Context(), "last")

		if err := errors.Join(clusterErr, instanceErr, snapshotErr); err != nil {
			t.Fatal(err)
		}

		data, err := json.MarshalIndent([]any{clusters, instances, snapshots}, "", " ")
		if err != nil {
			t.Fatal(err)
		}

		return string(data)
	}

	want := describe(storage)

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	if got := describe(NewMemoryStorage(WithDataDir(dir))); got != want {
		t.Errorf("after a restart:\n%s\nwant:\n%s", got, want)
	}
}
