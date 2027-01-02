package elbv2

import (
	"errors"
	"os"
	"slices"
	"testing"
)

// loadEarlierState returns a storage started on a copy of testdata/state-v1,
// which was saved by a version that kept neither target ports that were left
// out nor protocol versions, and saved whole attribute lists.
func loadEarlierState(t *testing.T) *MemoryStorage {
	t.Helper()

	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/state-v1")); err != nil {
		t.Fatal(err)
	}

	return NewMemoryStorage(WithDataDir(dir))
}

// targetIDs returns the IDs of the targets that health is reported for.
func targetIDs(health []TargetDescription) []string {
	ids := make([]string, 0, len(health))
	for i := range health {
		ids = append(ids, health[i].Target.ID)
	}

	return ids
}

func TestMemoryStorage_LoadsEarlierState(t *testing.T) {
	t.Parallel()

	const (
		alb      = "arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/old-alb/1e8c0e6b-e150-495"
		group    = "arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/old-tg/02fa77f0-967a-4c5"
		listener = "arn:aws:elasticloadbalancing:us-east-1:000000000000:listener/app/old-alb/1e8c0e6b-e150-495/4d1dd182-bbdc-4a4"
	)

	s := loadEarlierState(t)
	ctx := t.Context()

	loadBalancers, err := s.DescribeLoadBalancers(ctx, nil, nil)
	if err != nil || len(loadBalancers) != 2 {
		t.Fatalf("DescribeLoadBalancers = %d load balancers, %v; want 2", len(loadBalancers), err)
	}

	// A value that was set is kept, and a key that did not exist is reported.
	attributes, err := s.DescribeLoadBalancerAttributes(ctx, alb)
	if got := attributes["idle_timeout.timeout_seconds"] + " " + attributes["client_keep_alive.seconds"]; got != "99 3600" {
		t.Errorf("idle timeout and keep alive = %q, %v; want %q", got, err, "99 3600")
	}

	groups, err := s.DescribeTargetGroups(ctx, []string{group}, nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if got := groups[0].ProtocolVersion + " " + groups[0].IPAddressType; got != "HTTP1 ipv4" {
		t.Errorf("protocol version and address type = %q, want %q", got, "HTTP1 ipv4")
	}

	// The target saved without a port is the one on the port of its group.
	if err := s.DeregisterTargets(ctx, group, []Target{{ID: "i-noport", Port: 80}}); err != nil {
		t.Fatal(err)
	}

	health, err := s.DescribeTargetHealth(ctx, group, nil)
	if got := targetIDs(health); !slices.Equal(got, []string{"i-port"}) {
		t.Errorf("targets left = %v, %v; want [i-port]", got, err)
	}

	_, err = s.CreateRule(ctx, listener, "10", nil, nil)

	var taken *Error
	if !errors.As(err, &taken) || taken.Code != errPriorityInUse {
		t.Errorf("CreateRule at a saved priority = %v, want %s", err, errPriorityInUse)
	}
}
