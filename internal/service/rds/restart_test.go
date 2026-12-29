package rds

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// The names of the resources createOneOfEach makes.
const (
	restartCluster      = "aurora"
	restartInstance     = "node"
	restartSnapshot     = "snap"
	restartLastSnapshot = "last"
	restartSubnetGroup  = "subnets"
	restartParameters   = "params"
	restartClusterGroup = "cluster-params"
)

// What a server with a data directory held is there after a restart.
func TestMemoryStorage_KeepsEverythingAcrossRestarts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	storage := NewMemoryStorage(WithDataDir(dir))
	createOneOfEach(t, storage)

	want := describeOneOfEach(t, storage)

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	if got := describeOneOfEach(t, NewMemoryStorage(WithDataDir(dir))); got != want {
		t.Errorf("after a restart:\n%s\nwant:\n%s", got, want)
	}
}

// createOneOfEach puts one resource of every kind into storage.
func createOneOfEach(t *testing.T, storage *MemoryStorage) {
	t.Helper()

	ctx := t.Context()
	tags := []Tag{{Key: "env", Value: "test"}}

	_, subnetErr := storage.CreateDBSubnetGroup(ctx, &DBSubnetGroup{DBSubnetGroupName: restartSubnetGroup, Tags: tags})
	_, groupErr := storage.CreateDBParameterGroup(ctx, &DBParameterGroup{DBParameterGroupName: restartParameters, Tags: tags})
	_, clusterGroupErr := storage.CreateDBClusterParameterGroup(ctx, &DBClusterParameterGroup{DBClusterParameterGroupName: restartClusterGroup})
	parameters := []Parameter{{ParameterName: "time_zone", ParameterValue: "UTC", ApplyMethod: applyMethodImmediate}}
	modifyErr := errors.Join(
		storage.ModifyDBParameterGroup(ctx, restartParameters, parameters),
		storage.ModifyDBClusterParameterGroup(ctx, restartClusterGroup, parameters),
	)

	_, clusterErr := storage.CreateDBCluster(ctx, &CreateDBClusterInput{
		DBClusterIdentifier: restartCluster, Engine: testAuroraEngine, DBSubnetGroupName: restartSubnetGroup,
		DBClusterParameterGroupName: restartClusterGroup, Tags: tags,
	})
	_, instanceErr := storage.CreateDBInstance(ctx, &CreateDBInstanceInput{
		DBInstanceIdentifier: restartInstance, Engine: testAuroraEngine, DBClusterIdentifier: restartCluster,
		DBParameterGroupName: restartParameters, Tags: tags,
	})
	_, snapshotErr := storage.CreateDBSnapshot(ctx, &CreateDBSnapshotInput{
		DBSnapshotIdentifier: restartSnapshot, DBInstanceIdentifier: restartInstance, Tags: tags,
	})
	_, attributeErr := storage.ModifyDBSnapshotAttribute(ctx, &ModifyDBSnapshotAttributeInput{
		DBSnapshotIdentifier: restartSnapshot, AttributeName: "restore", ValuesToAdd: []string{"123456789012"},
	})

	// A cluster snapshot is made by deleting a cluster with one.
	_, doomedErr := storage.CreateDBCluster(ctx, &CreateDBClusterInput{DBClusterIdentifier: "doomed", Engine: testAuroraEngine})
	_, deleteErr := storage.DeleteDBCluster(ctx, "doomed", false, rdsapi.WithFinalSnapshot(restartLastSnapshot))

	if err := errors.Join(subnetErr, groupErr, clusterGroupErr, modifyErr, clusterErr, instanceErr,
		snapshotErr, attributeErr, doomedErr, deleteErr); err != nil {
		t.Fatal(err)
	}
}

// describeOneOfEach returns everything storage says about what createOneOfEach
// made.
func describeOneOfEach(t *testing.T, storage *MemoryStorage) string {
	t.Helper()

	ctx := t.Context()

	clusters, clusterErr := storage.DescribeDBClusters(ctx, restartCluster)
	instances, instanceErr := storage.DescribeDBInstances(ctx, restartInstance)
	snapshots, snapshotErr := storage.DescribeDBSnapshots(ctx, restartSnapshot)
	lastSnapshots, lastErr := storage.DescribeDBClusterSnapshots(ctx, restartLastSnapshot)
	subnetGroups, subnetErr := storage.DescribeDBSubnetGroups(ctx, restartSubnetGroup)
	groups, groupErr := storage.DescribeDBParameterGroups(ctx, restartParameters)
	parameters, parameterErr := storage.DescribeDBParameters(ctx, restartParameters)
	clusterGroups, clusterGroupErr := storage.DescribeDBClusterParameterGroups(ctx, restartClusterGroup)
	clusterParameters, clusterParameterErr := storage.DescribeDBClusterParameters(ctx, restartClusterGroup)

	if err := errors.Join(clusterErr, instanceErr, snapshotErr, lastErr, subnetErr, groupErr,
		parameterErr, clusterGroupErr, clusterParameterErr); err != nil {
		t.Fatal(err)
	}

	data, err := json.MarshalIndent([]any{
		clusters, instances, snapshots, lastSnapshots, subnetGroups, groups, parameters, clusterGroups, clusterParameters,
	}, "", " ")
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}
