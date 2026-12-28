package rds

import (
	"testing"
	"time"
)

// The times of the responses end in Z, so they have to be UTC.
func TestConvertToXML_TimesAreUTC(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 1, 2, 9, 30, 0, 0, time.FixedZone("test", 9*60*60))

	const want = "2026-01-02T00:30:00.000Z"

	if got := convertToXMLDBInstance(&DBInstance{InstanceCreateTime: created}).InstanceCreateTime; got != want {
		t.Errorf("InstanceCreateTime = %q, want %q", got, want)
	}

	if got := convertToXMLDBCluster(&DBCluster{ClusterCreateTime: created}).ClusterCreateTime; got != want {
		t.Errorf("ClusterCreateTime = %q, want %q", got, want)
	}

	if got := convertToXMLDBSnapshot(&DBSnapshot{SnapshotCreateTime: created}).SnapshotCreateTime; got != want {
		t.Errorf("SnapshotCreateTime = %q, want %q", got, want)
	}
}
