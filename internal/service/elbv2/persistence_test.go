package elbv2

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

// readState returns everything the storage reports of the resources.
func readState(t *testing.T, s *MemoryStorage, made copyResources) []byte {
	t.Helper()

	ctx := t.Context()
	lbs, lbErr := s.DescribeLoadBalancers(ctx, nil, nil)
	tgs, tgErr := s.DescribeTargetGroups(ctx, nil, nil, "")
	listeners, listenerErr := s.DescribeListeners(ctx, nil, made.lb.LoadBalancerArn)
	rules, ruleErr := s.DescribeRules(ctx, made.listener.ListenerArn, nil)
	health, healthErr := s.DescribeTargetHealth(ctx, made.tg.TargetGroupArn, nil)
	lbAttributes, lbAttributeErr := s.DescribeLoadBalancerAttributes(ctx, made.lb.LoadBalancerArn)
	tgAttributes, tgAttributeErr := s.DescribeTargetGroupAttributes(ctx, made.tg.TargetGroupArn)
	tags, tagErr := s.DescribeTags(ctx, made.arns())

	err := errors.Join(lbErr, tgErr, listenerErr, ruleErr, healthErr, lbAttributeErr, tgAttributeErr, tagErr)
	if err != nil {
		t.Fatal(err)
	}

	state, err := json.Marshal([]any{lbs, tgs, listeners, rules, health, lbAttributes, tgAttributes, tags})
	if err != nil {
		t.Fatal(err)
	}

	return state
}

func TestMemoryStorage_SurvivesRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))
	made := newCopyResources(t, s)

	if err := s.RegisterTargets(t.Context(), made.tg.TargetGroupArn, []Target{{ID: "i-kept", Port: 8080}}); err != nil {
		t.Fatal(err)
	}

	before := readState(t, s, made)

	if err := New(s).Close(); err != nil {
		t.Fatal(err)
	}

	after := readState(t, NewMemoryStorage(WithDataDir(dir)), made)
	if !bytes.Equal(after, before) {
		t.Errorf("state changed over a restart:\nbefore %s\nafter  %s", before, after)
	}
}
