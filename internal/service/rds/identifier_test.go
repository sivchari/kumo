package rds

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// savedUpperCase is state as versions that kept the case of identifiers saved
// it.
const savedUpperCase = `{
	"instances": {"Old-DB": {"DBInstanceIdentifier": "Old-DB", "Engine": "mysql",
		"DBInstanceArn": "arn:aws:rds:us-east-1:000000000000:db:Old-DB", "Tags": [{"Key": "env", "Value": "test"}]}},
	"clusters": {"Old-Cluster": {"DBClusterIdentifier": "Old-Cluster", "Engine": "aurora-mysql"}},
	"snapshots": {
		"Old-Snap": {"DBSnapshotIdentifier": "Old-Snap"},
		"Twin": {"DBSnapshotIdentifier": "Twin"},
		"twin": {"DBSnapshotIdentifier": "twin"}
	},
	"clusterSnapshots": {"Old-Cluster-Snap": {"DBClusterSnapshotIdentifier": "Old-Cluster-Snap", "DBClusterIdentifier": "Old-Cluster",
		"DBClusterSnapshotArn": "arn:aws:rds:us-east-1:000000000000:cluster-snapshot:Old-Cluster-Snap"}}
}`

// Resources that earlier versions saved keep their spelling, are found in any
// case, and an exact match wins between two that differ in case only.
func TestMemoryStorage_SavedIdentifiers_AnyCase(t *testing.T) {
	t.Parallel()

	storage, ctx := NewMemoryStorage(), t.Context()
	if err := json.Unmarshal([]byte(savedUpperCase), storage); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"Twin", "twin"} {
		if got, err := storage.DescribeDBSnapshots(ctx, id); err != nil || got[0].DBSnapshotIdentifier != id {
			t.Errorf("DescribeDBSnapshots(%q) = %v, %v", id, got, err)
		}
	}

	if got, err := storage.DescribeDBInstances(ctx, "old-db"); err != nil || got[0].DBInstanceIdentifier != "Old-DB" {
		t.Errorf("DescribeDBInstances = %v, %v", got, err)
	}

	if got, err := storage.DescribeDBClusters(ctx, "OLD-CLUSTER"); err != nil || got[0].DBClusterIdentifier != "Old-Cluster" {
		t.Errorf("DescribeDBClusters = %v, %v", got, err)
	}

	if got, err := storage.DescribeDBSnapshots(ctx, "old-snap"); err != nil || got[0].DBSnapshotIdentifier != "Old-Snap" {
		t.Errorf("DescribeDBSnapshots = %v, %v", got, err)
	}

	tags, err := storage.ListTagsForResource(ctx, "arn:aws:rds:us-east-1:000000000000:db:old-db")
	if err != nil || len(tags) != 1 {
		t.Errorf("ListTagsForResource = %v, %v", tags, err)
	}

	if _, err := storage.CreateDBSnapshot(ctx, &CreateDBSnapshotInput{DBSnapshotIdentifier: "OLD-SNAP", DBInstanceIdentifier: "old-db"}); err == nil {
		t.Error("CreateDBSnapshot took an identifier that differs in case only")
	}

	if _, err := storage.DeleteDBSnapshot(ctx, "OLD-SNAP"); err != nil {
		t.Errorf("DeleteDBSnapshot: %v", err)
	}

	checkSavedClusterSnapshot(t, storage)
}

// checkSavedClusterSnapshot reaches the saved cluster snapshot through the
// name of its cluster, its ARN and its own identifier.
func checkSavedClusterSnapshot(t *testing.T, storage *MemoryStorage) {
	t.Helper()

	ctx := t.Context()

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(`{"DBClusterIdentifier": "OLD-cluster"}`))
	rec := httptest.NewRecorder()
	New(storage).DescribeDBClusterSnapshots(rec, req)

	if !strings.Contains(rec.Body.String(), ">Old-Cluster-Snap<") {
		t.Errorf("DescribeDBClusterSnapshots by cluster = %s", rec.Body)
	}

	tags, err := storage.ListTagsForResource(ctx, "arn:aws:rds:us-east-1:000000000000:cluster-snapshot:old-cluster-snap")
	if err != nil {
		t.Errorf("ListTagsForResource = %v, %v", tags, err)
	}

	final := rdsapi.WithFinalSnapshot("OLD-CLUSTER-SNAP")
	if _, err := storage.DeleteDBCluster(ctx, "old-cluster", false, final); err == nil {
		t.Error("the final snapshot took an identifier that differs in case only")
	}

	if _, err := storage.DeleteDBClusterSnapshot(ctx, "old-cluster-snap"); err != nil {
		t.Errorf("DeleteDBClusterSnapshot: %v", err)
	}
}
