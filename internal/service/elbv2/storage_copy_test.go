package elbv2

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const (
	// copyKey is the key of every tag and attribute of newCopyStorage.
	copyKey = "made"
	// forwardAction is the action type of its listener and rule.
	forwardAction = "forward"
	// changedValue and againValue are what the tests change values to.
	changedValue = "changed"
	againValue   = "again"
)

// copyResources are one resource of each kind, as the storage returned them.
type copyResources struct {
	LoadBalancers []*LoadBalancer
	TargetGroups  []*TargetGroup
	Listeners     []*Listener
	Rules         []Rule
	Rule          *Rule
}

// newCopyStorage returns a storage holding a load balancer with a target group,
// a listener and a rule, every map of which exists.
func newCopyStorage(t *testing.T) (*MemoryStorage, *copyResources) {
	t.Helper()

	ctx := t.Context()
	s := NewMemoryStorage()

	lb, err := s.CreateLoadBalancer(ctx, &CreateLoadBalancerRequest{
		Name:           testResourceName,
		Subnets:        []string{"subnet-copy"},
		SecurityGroups: []string{"sg-copy"},
		Tags:           map[string]string{copyKey: "lb"},
	})
	if err != nil {
		t.Fatalf("CreateLoadBalancer: %v", err)
	}

	tg, err := s.CreateTargetGroup(ctx, &CreateTargetGroupRequest{Name: testResourceName, Tags: map[string]string{copyKey: "tg"}})
	if err != nil {
		t.Fatalf("CreateTargetGroup: %v", err)
	}

	listener, err := s.CreateListener(ctx, &CreateListenerRequest{
		LoadBalancerArn: lb.LoadBalancerArn,
		Port:            80,
		Protocol:        protocolHTTP,
		DefaultActions:  []Action{{Type: forwardAction, TargetGroupArn: tg.TargetGroupArn}},
		Tags:            map[string]string{copyKey: "listener"},
	})
	if err != nil {
		t.Fatalf("CreateListener: %v", err)
	}

	rule, err := s.CreateRule(ctx, listener.ListenerArn, "10",
		[]RuleCondition{{Field: "path-pattern", Values: []string{"/a"}}}, []Action{{Type: forwardAction}})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	if _, err := s.ModifyLoadBalancerAttributes(ctx, lb.LoadBalancerArn, map[string]string{copyKey: "lb"}); err != nil {
		t.Fatalf("ModifyLoadBalancerAttributes: %v", err)
	}

	if _, err := s.ModifyTargetGroupAttributes(ctx, tg.TargetGroupArn, map[string]string{copyKey: "tg"}); err != nil {
		t.Fatalf("ModifyTargetGroupAttributes: %v", err)
	}

	if err := s.AddTags(ctx, []string{rule.RuleArn}, map[string]string{copyKey: "rule"}); err != nil {
		t.Fatalf("AddTags: %v", err)
	}

	return s, describeCopies(t, s, lb.LoadBalancerArn, tg.TargetGroupArn, listener.ListenerArn, rule.RuleArn)
}

// describeCopies reads the resources of the ARNs.
func describeCopies(t *testing.T, s *MemoryStorage, lbArn, tgArn, listenerArn, ruleArn string) *copyResources {
	t.Helper()

	ctx := t.Context()

	var (
		got  copyResources
		errs [5]error
	)

	got.LoadBalancers, errs[0] = s.DescribeLoadBalancers(ctx, []string{lbArn}, nil)
	got.TargetGroups, errs[1] = s.DescribeTargetGroups(ctx, []string{tgArn}, nil, "")
	got.Listeners, errs[2] = s.DescribeListeners(ctx, []string{listenerArn}, "")
	got.Rules, errs[3] = s.DescribeRules(ctx, listenerArn, nil)
	got.Rule, errs[4] = s.ModifyRule(ctx, ruleArn, nil, nil)

	for _, err := range errs {
		if err != nil {
			t.Fatalf("describe: %v", err)
		}
	}

	return &got
}

func snapshot(t *testing.T, v any) string {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	return string(data)
}

func TestMemoryStorageDescribe_UnaffectedByLaterUpdates(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, got := newCopyStorage(t)
	before := snapshot(t, got)

	lbArn := got.LoadBalancers[0].LoadBalancerArn
	tgArn := got.TargetGroups[0].TargetGroupArn
	listenerArn := got.Listeners[0].ListenerArn
	ruleArn := got.Rule.RuleArn

	other, err := s.CreateLoadBalancer(ctx, &CreateLoadBalancerRequest{Name: "kumo-other"})
	if err != nil {
		t.Fatalf("CreateLoadBalancer: %v", err)
	}

	_, errs0 := s.CreateListener(ctx, &CreateListenerRequest{
		LoadBalancerArn: other.LoadBalancerArn,
		DefaultActions:  []Action{{Type: forwardAction, TargetGroupArn: tgArn}},
	})
	_, errs1 := s.ModifyListener(ctx, listenerArn, 8080, protocolHTTPS, []Action{{Type: "redirect"}})
	_, errs2 := s.ModifyRule(ctx, ruleArn, []RuleCondition{{Field: "host-header"}}, []Action{{Type: "redirect"}})
	_, errs3 := s.SetRulePriorities(ctx, map[string]string{ruleArn: "20"})
	_, errs4 := s.ModifyLoadBalancerAttributes(ctx, lbArn, map[string]string{copyKey: againValue})
	_, errs5 := s.ModifyTargetGroupAttributes(ctx, tgArn, map[string]string{copyKey: againValue})
	errs6 := s.AddTags(ctx, []string{lbArn, tgArn, listenerArn, ruleArn}, map[string]string{copyKey: againValue})
	errs7 := s.DeleteRule(ctx, ruleArn)
	errs8 := s.DeleteLoadBalancer(ctx, lbArn)

	for i, err := range []error{errs0, errs1, errs2, errs3, errs4, errs5, errs6, errs7, errs8} {
		if err != nil {
			t.Fatalf("update %d: %v", i, err)
		}
	}

	if after := snapshot(t, got); after != before {
		t.Errorf("earlier results changed:\nbefore %s\nafter  %s", before, after)
	}
}

func TestMemoryStorageDescribe_CallerChangesStayOutside(t *testing.T) {
	t.Parallel()

	s, got := newCopyStorage(t)
	before := snapshot(t, got)

	lbArn := got.LoadBalancers[0].LoadBalancerArn
	tgArn := got.TargetGroups[0].TargetGroupArn
	listenerArn := got.Listeners[0].ListenerArn
	ruleArn := got.Rule.RuleArn

	lb, tg, listener := got.LoadBalancers[0], got.TargetGroups[0], got.Listeners[0]
	lb.SecurityGroups[0], lb.AvailabilityZones[0].SubnetID = changedValue, changedValue
	lb.Tags[copyKey], lb.Attributes[copyKey] = changedValue, changedValue
	tg.LoadBalancerArns[0], tg.Tags[copyKey], tg.Attributes[copyKey] = changedValue, changedValue, changedValue
	listener.Port, listener.DefaultActions[0].Type, listener.Tags[copyKey] = 1, changedValue, changedValue
	listener.Rules[0].Priority, listener.Rules[0].Actions[0].Type = changedValue, changedValue

	for _, rule := range []*Rule{&got.Rules[1], got.Rule} {
		rule.Priority, rule.Actions[0].Type, rule.Conditions[0].Field = changedValue, changedValue, changedValue
		rule.Tags[copyKey] = changedValue
	}

	if after := snapshot(t, describeCopies(t, s, lbArn, tgArn, listenerArn, ruleArn)); after != before {
		t.Errorf("stored resources changed:\nbefore %s\nafter  %s", before, after)
	}
}

// writeRepeatedly updates the resources over and over, and moves the target
// group in and out of further load balancers.
func writeRepeatedly(t *testing.T, s *MemoryStorage, got *copyResources, rounds int) {
	t.Helper()

	ctx := t.Context()
	forward := []Action{{Type: forwardAction, TargetGroupArn: got.TargetGroups[0].TargetGroupArn}}

	for i := range rounds {
		value := strconv.Itoa(i + 1)
		_, _ = s.ModifyListener(ctx, got.Listeners[0].ListenerArn, i+1, protocolHTTP, forward)
		_, _ = s.ModifyRule(ctx, got.Rule.RuleArn, nil, forward)
		_, _ = s.SetRulePriorities(ctx, map[string]string{got.Rule.RuleArn: value})

		other, err := s.CreateLoadBalancer(ctx, &CreateLoadBalancerRequest{Name: "kumo-" + value})
		if err != nil {
			t.Errorf("CreateLoadBalancer: %v", err)

			return
		}

		_, _ = s.CreateListener(ctx, &CreateListenerRequest{LoadBalancerArn: other.LoadBalancerArn, DefaultActions: forward})
		_ = s.DeleteLoadBalancer(ctx, other.LoadBalancerArn)
	}
}

// Reads must not race with writes of what they return; the race detector
// reports it.
func TestHandlers_ReadsDoNotRaceWithWrites(t *testing.T) {
	t.Parallel()

	const rounds = 100

	s, got := newCopyStorage(t)
	svc := New(s)

	done := make(chan struct{})

	go func() {
		defer close(done)

		writeRepeatedly(t, s, got, rounds)
	}()

	reads := []struct {
		handler http.HandlerFunc
		form    url.Values
	}{
		{svc.DescribeLoadBalancers, url.Values{}},
		{svc.DescribeTargetGroups, url.Values{}},
		{svc.DescribeListeners, url.Values{"LoadBalancerArn": {got.LoadBalancers[0].LoadBalancerArn}}},
		{svc.DescribeRules, url.Values{"ListenerArn": {got.Listeners[0].ListenerArn}}},
	}

	for range rounds {
		for _, read := range reads {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(read.form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			rec := httptest.NewRecorder()
			read.handler(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("describe %v = %d: %s", read.form, rec.Code, rec.Body)
			}
		}
	}

	<-done
}
