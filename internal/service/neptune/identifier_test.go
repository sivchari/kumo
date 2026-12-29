package neptune

import (
	"encoding/json"
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// Resources that earlier versions saved keep their spelling, are found in any
// case, and an exact match wins between two that differ in case only.
func TestMemoryStorage_SavedIdentifiers_AnyCase(t *testing.T) {
	t.Parallel()

	const saved = `{
		"clusters": {
			"Old-Graph": {"DBClusterIdentifier": "Old-Graph", "DBClusterArn": "arn:aws:rds:us-east-1:000000000000:cluster:Old-Graph",
				"DBClusterMembers": [{"DBInstanceIdentifier": "Old-Node", "IsClusterWriter": true}]},
			"Twin": {"DBClusterIdentifier": "Twin"},
			"twin": {"DBClusterIdentifier": "twin"}
		},
		"instances": {"Old-Node": {"DBInstanceIdentifier": "Old-Node", "DBClusterIdentifier": "Old-Graph"}},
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

	if got, err := storage.DescribeDBClusters(ctx, "old-graph"); err != nil || got[0].DBClusterIdentifier != "Old-Graph" {
		t.Errorf("DescribeDBClusters = %+v, %v", got, err)
	}

	if _, err := storage.ListTagsForResource(ctx, "arn:aws:rds:us-east-1:000000000000:cluster:old-graph"); err != nil {
		t.Errorf("ListTagsForResource: %v", err)
	}

	if got, err := storage.DescribeDBClusterSnapshots(ctx, "old-snap"); err != nil || got[0].DBClusterSnapshotIdentifier != "Old-Snap" {
		t.Errorf("DescribeDBClusterSnapshots = %+v, %v", got, err)
	}

	if _, err := storage.DeleteDBInstance(ctx, "OLD-NODE", true); err != nil {
		t.Fatalf("DeleteDBInstance: %v", err)
	}

	if _, err := storage.DeleteDBCluster(ctx, "OLD-GRAPH", false, rdsapi.WithFinalSnapshot("OLD-SNAP")); err == nil {
		t.Error("the final snapshot took an identifier that differs in case only")
	}

	deleted, err := storage.DeleteDBCluster(ctx, "OLD-GRAPH", true)
	if err != nil || len(deleted.DBClusterMembers) != 0 {
		t.Errorf("DeleteDBCluster = %+v, %v", deleted, err)
	}
}
