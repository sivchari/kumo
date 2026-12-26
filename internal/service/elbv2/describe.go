package elbv2

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
)

// requireDescribed returns a code error for the first of wanted that names none
// of items, calling it a kind.
func requireDescribed[T any](wanted []string, items []T, name func(T) string, code, kind string) error {
	for _, want := range wanted {
		if !slices.ContainsFunc(items, func(item T) bool { return name(item) == want }) {
			return &Error{Code: code, Message: fmt.Sprintf("%s '%s' not found", kind, want)}
		}
	}

	return nil
}

// requireLoadBalancer returns LoadBalancerNotFound unless arn is empty or names
// a load balancer.
func (s *Service) requireLoadBalancer(ctx context.Context, arn string) error {
	if arn == "" {
		return nil
	}

	lbs, err := s.storage.DescribeLoadBalancers(ctx, []string{arn}, nil)
	if err != nil {
		return fmt.Errorf("failed to describe load balancers: %w", err)
	}

	return requireDescribed([]string{arn}, lbs, func(lb *LoadBalancer) string { return lb.LoadBalancerArn },
		errLoadBalancerNotFound, "Load balancer")
}

// loadBalancerPage returns the page of load balancers that a
// DescribeLoadBalancers request asks for, and its NextMarker.
func (s *Service) loadBalancerPage(ctx context.Context, form url.Values, req *DescribeLoadBalancersRequest) ([]*LoadBalancer, string, error) {
	lbs, err := s.storage.DescribeLoadBalancers(ctx, req.LoadBalancerArns, req.Names)
	if err != nil {
		return nil, "", fmt.Errorf("failed to describe load balancers: %w", err)
	}

	const kind = "Load balancer"

	arn := func(lb *LoadBalancer) string { return lb.LoadBalancerArn }
	if err := requireDescribed(req.LoadBalancerArns, lbs, arn, errLoadBalancerNotFound, kind); err != nil {
		return nil, "", err
	}

	name := func(lb *LoadBalancer) string { return lb.LoadBalancerName }
	if err := requireDescribed(req.Names, lbs, name, errLoadBalancerNotFound, kind); err != nil {
		return nil, "", err
	}

	return pageOf(form, lbs, name)
}

// targetGroupPage returns the page of target groups that a DescribeTargetGroups
// request asks for, and its NextMarker.
func (s *Service) targetGroupPage(ctx context.Context, form url.Values, req *DescribeTargetGroupsRequest) ([]*TargetGroup, string, error) {
	if err := s.requireLoadBalancer(ctx, req.LoadBalancerArn); err != nil {
		return nil, "", err
	}

	tgs, err := s.storage.DescribeTargetGroups(ctx, req.TargetGroupArns, req.Names, req.LoadBalancerArn)
	if err != nil {
		return nil, "", fmt.Errorf("failed to describe target groups: %w", err)
	}

	const kind = "Target group"

	arn := func(tg *TargetGroup) string { return tg.TargetGroupArn }
	if err := requireDescribed(req.TargetGroupArns, tgs, arn, errTargetGroupNotFound, kind); err != nil {
		return nil, "", err
	}

	name := func(tg *TargetGroup) string { return tg.TargetGroupName }
	if err := requireDescribed(req.Names, tgs, name, errTargetGroupNotFound, kind); err != nil {
		return nil, "", err
	}

	return pageOf(form, tgs, name)
}

// listenerPage returns the page of listeners that a DescribeListeners request
// asks for, and its NextMarker. The listeners of a load balancer are in the
// order of their ports.
func (s *Service) listenerPage(ctx context.Context, form url.Values) ([]*Listener, string, error) {
	listenerArns := parseELBMemberListFromForm(form, "ListenerArns")
	lbArn := form.Get("LoadBalancerArn")

	if len(listenerArns) == 0 && lbArn == "" {
		return nil, "", &Error{Code: errValidation, Message: "You must specify either a load balancer or one or more listeners"}
	}

	if err := s.requireLoadBalancer(ctx, lbArn); err != nil {
		return nil, "", err
	}

	listeners, err := s.storage.DescribeListeners(ctx, listenerArns, lbArn)
	if err != nil {
		return nil, "", fmt.Errorf("failed to describe listeners: %w", err)
	}

	return pageOf(form, listeners, func(l *Listener) string {
		return fmt.Sprintf("%s/%05d/%s", l.LoadBalancerArn, l.Port, l.ListenerArn)
	})
}

// rulePage returns the page of rules that a DescribeRules request asks for, and
// its NextMarker.
func (s *Service) rulePage(ctx context.Context, form url.Values) ([]Rule, string, error) {
	listenerArn := form.Get("ListenerArn")
	ruleArns := parseMemberListFromForm(form, "RuleArns")

	if listenerArn == "" && len(ruleArns) == 0 {
		return nil, "", &Error{Code: errValidation, Message: "You must specify either a listener or rules"}
	}

	rules, err := s.storage.DescribeRules(ctx, listenerArn, ruleArns)
	if err != nil {
		return nil, "", fmt.Errorf("failed to describe rules: %w", err)
	}

	// With a listener, the storage lists its rules whatever RuleArns say.
	if listenerArn == "" {
		err := requireDescribed(ruleArns, rules, func(r Rule) string { return r.RuleArn }, errRuleNotFound, "Rule")
		if err != nil {
			return nil, "", err
		}
	}

	return pageOf(form, rules, func(r Rule) string { return ruleKey(&r) })
}

// ruleKey orders rules as they are evaluated: by priority, the default rule
// last.
func ruleKey(rule *Rule) string {
	priority, err := strconv.Atoi(rule.Priority)
	if err != nil {
		// Letters sort after digits.
		return rule.Priority + "/" + rule.RuleArn
	}

	return fmt.Sprintf("%010d/%s", priority, rule.RuleArn)
}
