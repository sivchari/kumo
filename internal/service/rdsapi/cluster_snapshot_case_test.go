package rdsapi

import "testing"

// A DB cluster snapshot is stored under its identifier in lowercase and named in
// any case.
func TestClusterSnapshots_AnyCase(t *testing.T) {
	t.Parallel()

	snapshots := ClusterSnapshots{}
	if err := snapshots.Add("us-east-1", &ClusterSnapshot{DBClusterSnapshotIdentifier: "My-Snap"}); err != nil {
		t.Fatal(err)
	}

	if err := snapshots.Add("us-east-1", &ClusterSnapshot{DBClusterSnapshotIdentifier: "MY-SNAP"}); err == nil {
		t.Error("Add took an identifier that differs in case only")
	}

	got, err := snapshots.Describe("MY-SNAP")
	if err != nil || got[0].DBClusterSnapshotIdentifier != "my-snap" {
		t.Fatalf("Describe = %+v, %v", got, err)
	}

	if arn, tags := snapshots.Tags("My-Snap"); tags == nil || arn != "arn:aws:rds:us-east-1:000000000000:cluster-snapshot:my-snap" {
		t.Errorf("Tags = %q, %v", arn, tags)
	}

	if _, err := snapshots.Delete("My-SNAP"); err != nil {
		t.Errorf("Delete: %v", err)
	}
}
