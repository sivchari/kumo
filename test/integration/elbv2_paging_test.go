//go:build integration

package integration

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

// elbv2PagingFixture is three load balancers and target groups of a test, the
// first load balancer with listeners, and its first listener with rules.
type elbv2PagingFixture struct {
	loadBalancers map[string]string
	targetGroups  []string
	listeners     []string
}

func newELBv2PagingFixture(t *testing.T, client *elasticloadbalancingv2.Client, prefix string) elbv2PagingFixture {
	t.Helper()

	fixture := elbv2PagingFixture{loadBalancers: map[string]string{}}

	for i := range 3 {
		name := prefix + "-" + strconv.Itoa(i)

		// The target group comes first: cleanups run in reverse, and a group
		// is only deleted once no listener forwards to it.
		tg, err := client.CreateTargetGroup(t.Context(), &elasticloadbalancingv2.CreateTargetGroupInput{
			Name:     aws.String(name),
			Protocol: types.ProtocolEnumHttp,
			Port:     aws.Int32(80),
			VpcId:    aws.String("vpc-paging"),
		})
		if err != nil {
			t.Fatal(err)
		}

		tgArn := tg.TargetGroups[0].TargetGroupArn
		fixture.targetGroups = append(fixture.targetGroups, aws.ToString(tgArn))

		t.Cleanup(func() {
			_, _ = client.DeleteTargetGroup(context.Background(), &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: tgArn})
		})

		lb, err := client.CreateLoadBalancer(t.Context(), &elasticloadbalancingv2.CreateLoadBalancerInput{
			Name:    aws.String(name),
			Subnets: []string{"subnet-aaaa1111", "subnet-bbbb2222"},
		})
		if err != nil {
			t.Fatal(err)
		}

		arn := lb.LoadBalancers[0].LoadBalancerArn
		fixture.loadBalancers[name] = aws.ToString(arn)

		t.Cleanup(func() {
			_, _ = client.DeleteLoadBalancer(context.Background(), &elasticloadbalancingv2.DeleteLoadBalancerInput{LoadBalancerArn: arn})
		})
	}

	forward := []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: aws.String(fixture.targetGroups[0])}}

	for _, port := range []int32{8003, 8001, 8002} {
		listener, err := client.CreateListener(t.Context(), &elasticloadbalancingv2.CreateListenerInput{
			LoadBalancerArn: aws.String(fixture.loadBalancers[prefix+"-0"]),
			Protocol:        types.ProtocolEnumHttp,
			Port:            aws.Int32(port),
			DefaultActions:  forward,
		})
		if err != nil {
			t.Fatal(err)
		}

		fixture.listeners = append(fixture.listeners, aws.ToString(listener.Listeners[0].ListenerArn))
	}

	for _, priority := range []int32{30, 4, 200} {
		if _, err := client.CreateRule(t.Context(), &elasticloadbalancingv2.CreateRuleInput{
			ListenerArn: aws.String(fixture.listeners[0]),
			Priority:    aws.Int32(priority),
			Conditions: []types.RuleCondition{
				{Field: aws.String("path-pattern"), Values: []string{"/" + strconv.Itoa(int(priority))}},
			},
			Actions: forward,
		}); err != nil {
			t.Fatal(err)
		}
	}

	return fixture
}

// ownNames returns the names that have the prefix, in the order given.
func ownNames(names []string, prefix string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return !strings.HasPrefix(name, prefix) })
}

func TestELBv2_DescribePaging(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()

	const prefix = "zz-paging"

	fixture := newELBv2PagingFixture(t, client, prefix)
	largestPage := 0

	loadBalancers := readPages(t, func(t *testing.T, marker *string) ([]string, *string) {
		t.Helper()

		out, err := client.DescribeLoadBalancers(t.Context(), &elasticloadbalancingv2.DescribeLoadBalancersInput{
			PageSize: aws.Int32(1),
			Marker:   marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		largestPage = max(largestPage, len(out.LoadBalancers))

		names := make([]string, 0, len(out.LoadBalancers))
		for _, lb := range out.LoadBalancers {
			names = append(names, aws.ToString(lb.LoadBalancerName))
		}

		return names, out.NextMarker
	}, nil)

	targetGroups := readPages(t, func(t *testing.T, marker *string) ([]string, *string) {
		t.Helper()

		out, err := client.DescribeTargetGroups(t.Context(), &elasticloadbalancingv2.DescribeTargetGroupsInput{
			PageSize: aws.Int32(2),
			Marker:   marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		names := make([]string, 0, len(out.TargetGroups))
		for _, tg := range out.TargetGroups {
			names = append(names, aws.ToString(tg.TargetGroupName))
		}

		return names, out.NextMarker
	}, nil)

	var listenerPages [][]int32

	for marker := (*string)(nil); ; {
		out, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
			LoadBalancerArn: aws.String(fixture.loadBalancers[prefix+"-0"]),
			PageSize:        aws.Int32(2),
			Marker:          marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		ports := make([]int32, 0, len(out.Listeners))
		for _, listener := range out.Listeners {
			ports = append(ports, aws.ToInt32(listener.Port))
		}

		listenerPages = append(listenerPages, ports)

		if marker = out.NextMarker; marker == nil {
			break
		}
	}

	var rulePages [][]string

	for marker := (*string)(nil); ; {
		out, err := client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
			ListenerArn: aws.String(fixture.listeners[0]),
			PageSize:    aws.Int32(2),
			Marker:      marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		priorities := make([]string, 0, len(out.Rules))
		for _, rule := range out.Rules {
			priorities = append(priorities, aws.ToString(rule.Priority))
		}

		rulePages = append(rulePages, priorities)

		if marker = out.NextMarker; marker == nil {
			break
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"largestLoadBalancerPage": largestPage,
		"loadBalancers":           ownNames(loadBalancers, prefix),
		"targetGroups":            ownNames(targetGroups, prefix),
		"listenerPages":           listenerPages,
		"rulePages":               rulePages,
	})
}

func TestELBv2_DescribeMarkerAfterDeletion(t *testing.T) {
	client := newELBv2Client(t)

	fixture := newELBv2PagingFixture(t, client, "zz-marker")

	own := make([]string, 0, len(fixture.loadBalancers))
	for name := range fixture.loadBalancers {
		own = append(own, name)
	}

	outcome := readOnAfterDeletion(t, func(t *testing.T, marker *string) ([]string, *string) {
		t.Helper()

		out, err := client.DescribeLoadBalancers(t.Context(), &elasticloadbalancingv2.DescribeLoadBalancersInput{
			PageSize: aws.Int32(1),
			Marker:   marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		names := make([]string, 0, len(out.LoadBalancers))
		for _, lb := range out.LoadBalancers {
			names = append(names, aws.ToString(lb.LoadBalancerName))
		}

		return names, out.NextMarker
	}, lastOfPage, own, func(name string) error {
		_, err := client.DeleteLoadBalancer(t.Context(), &elasticloadbalancingv2.DeleteLoadBalancerInput{
			LoadBalancerArn: aws.String(fixture.loadBalancers[name]),
		})

		return err
	})

	golden.New(t).Assert(t.Name(), outcome)
}

func TestELBv2_DescribeRefusals(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()

	const (
		prefix  = "zz-refusal"
		missing = "arn:aws:elasticloadbalancing:us-east-1:000000000000:"
	)

	fixture := newELBv2PagingFixture(t, client, prefix)
	loadBalancer := aws.String(fixture.loadBalancers[prefix+"-0"])
	refusals := map[string]any{}

	for label, pageSize := range map[string]int32{"zero": 0, "over": 401} {
		_, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{PageSize: aws.Int32(pageSize)})
		refusals["pageSize_"+label] = pageSizeRefusalOf(t, err)
	}

	first, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
		LoadBalancerArn: loadBalancer,
		PageSize:        aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{Marker: aws.String("junk")})
	refusals["marker_broken"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{Marker: first.NextMarker})
	refusals["marker_of_another_action"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
		LoadBalancerArn: aws.String(fixture.loadBalancers[prefix+"-1"]),
		Marker:          first.NextMarker,
	})
	refusals["marker_of_another_load_balancer"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		Names: []string{prefix + "-0", "zz-missing"},
	})
	refusals["loadBalancer_name"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		LoadBalancerArns: []string{missing + "loadbalancer/app/zz-missing/0"},
	})
	refusals["loadBalancer_arn"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{Names: []string{"zz-missing"}})
	refusals["targetGroup_name"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		LoadBalancerArn: aws.String(missing + "loadbalancer/app/zz-missing/0"),
	})
	refusals["targetGroups_of_missing_loadBalancer"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{})
	refusals["listeners_without_selector"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
		LoadBalancerArn: aws.String(missing + "loadbalancer/app/zz-missing/0"),
	})
	refusals["listeners_of_missing_loadBalancer"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{})
	refusals["rules_without_selector"] = pageSizeRefusalOf(t, err)

	_, err = client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		RuleArns: []string{missing + "listener-rule/app/zz-missing/0/0/0"},
	})
	refusals["rule_arn"] = pageSizeRefusalOf(t, err)

	rules, err := client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{ListenerArn: aws.String(fixture.listeners[0])})
	if err != nil {
		t.Fatal(err)
	}

	defaultRule, err := client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		RuleArns: []string{aws.ToString(rules.Rules[len(rules.Rules)-1].RuleArn)},
	})
	if err != nil {
		t.Fatal(err)
	}

	refusals["defaultRule_by_arn"] = []any{len(defaultRule.Rules), aws.ToBool(defaultRule.Rules[0].IsDefault)}

	golden.New(t).Assert(t.Name(), refusals)
}
