package elasticache

import (
	"testing"
	"time"
)

// The times of the responses end in Z, so they have to be UTC.
func TestConvertToXML_TimesAreUTC(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 1, 2, 9, 30, 0, 0, time.FixedZone("test", 9*60*60))

	const want = "2026-01-02T00:30:00.000Z"

	if got := convertToXMLCacheCluster(&CacheCluster{CacheClusterCreateTime: created}).CacheClusterCreateTime; got != want {
		t.Errorf("CacheClusterCreateTime = %q, want %q", got, want)
	}

	if got := convertToXMLCacheNode(&CacheNode{CacheNodeCreateTime: created}).CacheNodeCreateTime; got != want {
		t.Errorf("CacheNodeCreateTime = %q, want %q", got, want)
	}

	if got := convertToXMLReplicationGroup(&ReplicationGroup{ReplicationGroupCreateTime: created}).ReplicationGroupCreateTime; got != want {
		t.Errorf("ReplicationGroupCreateTime = %q, want %q", got, want)
	}
}
