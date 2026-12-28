package rdsapi

import (
	"testing"
	"time"
)

// The times of the responses end in Z, so they have to be UTC.
func TestToXMLClusterSnapshot_TimesAreUTC(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 1, 2, 9, 30, 0, 0, time.FixedZone("test", 9*60*60))

	const want = "2026-01-02T00:30:00.000Z"

	got := toXMLClusterSnapshot(&ClusterSnapshot{SnapshotCreateTime: created, ClusterCreateTime: created})
	if got.SnapshotCreateTime != want || got.ClusterCreateTime != want {
		t.Errorf("times = %q, %q, want %q", got.SnapshotCreateTime, got.ClusterCreateTime, want)
	}
}
