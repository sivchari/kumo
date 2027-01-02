package elbv2

import (
	"testing"
	"time"
)

// One request names a member by its number, which must not size an allocation.
func TestApplyTargetGroupTupleField_HugeMemberIndex(t *testing.T) {
	t.Parallel()

	cfg := &ForwardActionConfig{}
	applyTargetGroupTupleField(cfg, "1000000.TargetGroupArn", "arn")

	if n := len(cfg.TargetGroups); n != 0 {
		t.Errorf("member 1000000 made a list of %d target groups", n)
	}
}

// The wire format ends in Z, so a server outside UTC has to convert. CI runs in
// UTC, where the integration tests cannot tell.
func TestConvertToXMLLoadBalancer_CreatedTimeInUTC(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, time.March, 1, 9, 30, 0, 0, time.FixedZone("JST", 9*60*60))

	got := convertToXMLLoadBalancer(&LoadBalancer{CreatedTime: created}).CreatedTime
	if want := "2026-03-01T00:30:00.000Z"; got != want {
		t.Errorf("CreatedTime = %s, want %s", got, want)
	}
}
