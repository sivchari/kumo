package elbv2

import (
	"testing"
	"time"
)

// The times of the responses end in Z, so they have to be UTC.
func TestConvertToXMLLoadBalancer_TimeIsUTC(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 1, 2, 9, 30, 0, 0, time.FixedZone("test", 9*60*60))

	const want = "2026-01-02T00:30:00.000Z"

	if got := convertToXMLLoadBalancer(&LoadBalancer{CreatedTime: created}).CreatedTime; got != want {
		t.Errorf("CreatedTime = %q, want %q", got, want)
	}
}
