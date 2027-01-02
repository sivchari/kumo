package elbv2

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

const (
	// testResourceName names the load balancer and the target group.
	testResourceName = "kumo-local"
	// copyKey is the key of every tag and attribute of the test.
	copyKey = "made"
	// forwardAction is the action type of its listener and rule.
	forwardAction = "forward"
	// changedValue is what the updates change values to.
	changedValue = "changed"
)

// copyResources are a resource of each kind, as its creation returned it.
type copyResources struct {
	lb       *LoadBalancer
	tg       *TargetGroup
	listener *Listener
	rule     *Rule
}

func (r copyResources) arns() []string {
	return []string{r.lb.LoadBalancerArn, r.tg.TargetGroupArn, r.listener.ListenerArn, r.rule.RuleArn}
}

// newCopyResources creates the resources, with tags and attributes on them.
func newCopyResources(t *testing.T, s *MemoryStorage) copyResources {
	t.Helper()

	ctx := t.Context()
	tags := map[string]string{copyKey: "tag"}

	lb, lbErr := s.CreateLoadBalancer(ctx, &CreateLoadBalancerRequest{Name: testResourceName, Tags: tags})
	tg, tgErr := s.CreateTargetGroup(ctx, &CreateTargetGroupRequest{Name: testResourceName, Tags: tags})

	if err := errors.Join(lbErr, tgErr); err != nil {
		t.Fatal(err)
	}

	forward := []Action{{Type: forwardAction, TargetGroupArn: tg.TargetGroupArn}}

	listener, err := s.CreateListener(ctx, &CreateListenerRequest{
		LoadBalancerArn: lb.LoadBalancerArn, Port: 80, Protocol: protocolHTTP, DefaultActions: forward, Tags: tags,
	})
	if err != nil {
		t.Fatal(err)
	}

	rule, err := s.CreateRule(ctx, listener.ListenerArn, "10",
		[]RuleCondition{{Field: "path-pattern", Values: []string{"/a"}}}, forward)
	if err != nil {
		t.Fatal(err)
	}

	made := copyResources{lb: lb, tg: tg, listener: listener, rule: rule}

	_, lbErr = s.ModifyLoadBalancerAttributes(ctx, lb.LoadBalancerArn, tags)
	_, tgErr = s.ModifyTargetGroupAttributes(ctx, tg.TargetGroupArn, tags)

	if err := errors.Join(lbErr, tgErr, s.AddTags(ctx, made.arns(), tags)); err != nil {
		t.Fatal(err)
	}

	return made
}

// readCopies returns the resources as made and one result of every method and
// filter that returns one.
func readCopies(t *testing.T, s *MemoryStorage, made copyResources) []any {
	t.Helper()

	ctx := t.Context()
	listenerArn, ruleArn := made.listener.ListenerArn, made.rule.RuleArn

	var errs [14]error

	var results [18]any

	results[14], results[15], results[16], results[17] = made.lb, made.tg, made.listener, made.rule
	results[11], errs[11] = s.DescribeTags(ctx, made.arns())
	results[12], errs[12] = s.DescribeLoadBalancerAttributes(ctx, made.lb.LoadBalancerArn)
	results[13], errs[13] = s.DescribeTargetGroupAttributes(ctx, made.tg.TargetGroupArn)
	results[0], errs[0] = s.DescribeLoadBalancers(ctx, nil, nil)
	results[1], errs[1] = s.DescribeLoadBalancers(ctx, []string{made.lb.LoadBalancerArn}, nil)
	results[2], errs[2] = s.DescribeTargetGroups(ctx, nil, nil, "")
	results[3], errs[3] = s.DescribeTargetGroups(ctx, []string{made.tg.TargetGroupArn}, nil, "")
	results[4], errs[4] = s.DescribeListeners(ctx, nil, made.lb.LoadBalancerArn)
	results[5], errs[5] = s.DescribeListeners(ctx, []string{listenerArn}, "")
	results[6], errs[6] = s.DescribeRules(ctx, listenerArn, nil)
	results[7], errs[7] = s.DescribeRules(ctx, "", []string{ruleArn})
	results[8], errs[8] = s.ModifyRule(ctx, ruleArn, nil, nil)
	results[9], errs[9] = s.ModifyListener(ctx, listenerArn, 0, "", nil)
	results[10], errs[10] = s.SetRulePriorities(ctx, map[string]string{ruleArn: "10"})

	if err := errors.Join(errs[:]...); err != nil {
		t.Fatal(err)
	}

	return results[:]
}

// updateCopies changes everything of the resources that an update can.
func updateCopies(t *testing.T, s *MemoryStorage, made copyResources) {
	t.Helper()

	ctx := t.Context()
	changed := map[string]string{copyKey: changedValue}
	actions := []Action{{Type: changedValue}}

	_, lbErr := s.ModifyLoadBalancerAttributes(ctx, made.lb.LoadBalancerArn, changed)
	_, tgErr := s.ModifyTargetGroupAttributes(ctx, made.tg.TargetGroupArn, changed)
	tagErr := s.AddTags(ctx, made.arns(), changed)
	_, listenerErr := s.ModifyListener(ctx, made.listener.ListenerArn, 8080, protocolHTTPS, actions)
	_, ruleErr := s.ModifyRule(ctx, made.rule.RuleArn, []RuleCondition{{Field: changedValue}}, actions)
	_, priorityErr := s.SetRulePriorities(ctx, map[string]string{made.rule.RuleArn: "20"})
	deleteErr := s.DeleteRule(ctx, made.rule.RuleArn)

	if err := errors.Join(lbErr, tgErr, tagErr, listenerErr, ruleErr, priorityErr, deleteErr); err != nil {
		t.Fatal(err)
	}
}

// The handlers build responses from what the storage returns without holding
// its lock, so no later update may write to it.
func TestMemoryStorage_ResultsUnaffectedByLaterUpdates(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	made := newCopyResources(t, s)
	results := readCopies(t, s, made)

	before, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}

	updateCopies(t, s, made)

	after, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(after, before) {
		t.Errorf("earlier results changed:\nbefore %s\nafter  %s", before, after)
	}
}
