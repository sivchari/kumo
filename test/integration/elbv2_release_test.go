//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

// elbv2Use is a load balancer and two target groups, blue and green, that its
// listeners can forward to.
type elbv2Use struct {
	loadBalancer *string
	blue, green  *string
}

// newELBv2Use creates them. A test forwards to the groups as it goes.
func newELBv2Use(t *testing.T, client *elasticloadbalancingv2.Client) elbv2Use {
	t.Helper()

	name := uniqueName("zz-use")
	group := func(suffix string) *string {
		out, err := client.CreateTargetGroup(t.Context(), &elasticloadbalancingv2.CreateTargetGroupInput{
			Name:     aws.String(name + suffix),
			Protocol: types.ProtocolEnumHttp,
			Port:     aws.Int32(80),
			VpcId:    aws.String("vpc-use"),
		})
		if err != nil {
			t.Fatal(err)
		}

		arn := out.TargetGroups[0].TargetGroupArn

		t.Cleanup(func() {
			_, _ = client.DeleteTargetGroup(context.Background(), &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: arn})
		})

		return arn
	}

	use := elbv2Use{blue: group("-b"), green: group("-g")}

	lb, err := client.CreateLoadBalancer(t.Context(), &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name:    aws.String(name),
		Subnets: []string{"subnet-aaaa1111", "subnet-bbbb2222"},
	})
	if err != nil {
		t.Fatal(err)
	}

	use.loadBalancer = lb.LoadBalancers[0].LoadBalancerArn

	// Cleanups run in reverse, so this frees the groups for their deletion.
	t.Cleanup(func() {
		_, _ = client.DeleteLoadBalancer(context.Background(), &elasticloadbalancingv2.DeleteLoadBalancerInput{
			LoadBalancerArn: use.loadBalancer,
		})
	})

	return use
}

// listen creates a listener that forwards to the group.
func (u elbv2Use) listen(t *testing.T, client *elasticloadbalancingv2.Client, group *string) *string {
	t.Helper()

	out, err := client.CreateListener(t.Context(), &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: u.loadBalancer,
		Protocol:        types.ProtocolEnumHttp,
		Port:            aws.Int32(80),
		DefaultActions:  []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: group}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.Listeners[0].ListenerArn
}

// state says which groups name the load balancer, and which groups are listed
// for it.
func (u elbv2Use) state(t *testing.T, client *elasticloadbalancingv2.Client) string {
	t.Helper()

	out, err := client.DescribeTargetGroups(t.Context(), &elasticloadbalancingv2.DescribeTargetGroupsInput{
		TargetGroupArns: []string{aws.ToString(u.blue), aws.ToString(u.green)},
	})
	if err != nil {
		t.Fatal(err)
	}

	label := func(arn *string) string {
		if aws.ToString(arn) == aws.ToString(u.blue) {
			return "blue"
		}

		return "green"
	}

	var naming, listed []string

	for _, group := range out.TargetGroups {
		switch {
		case len(group.LoadBalancerArns) == 0:
		case slices.Equal(group.LoadBalancerArns, []string{aws.ToString(u.loadBalancer)}):
			naming = append(naming, label(group.TargetGroupArn))
		default:
			t.Fatalf("target group names %v", group.LoadBalancerArns)
		}
	}

	ofLoadBalancer, err := client.DescribeTargetGroups(t.Context(), &elasticloadbalancingv2.DescribeTargetGroupsInput{
		LoadBalancerArn: u.loadBalancer,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, group := range ofLoadBalancer.TargetGroups {
		listed = append(listed, label(group.TargetGroupArn))
	}

	slices.Sort(naming)
	slices.Sort(listed)

	return fmt.Sprintf("naming=%s listed=%s", strings.Join(naming, ","), strings.Join(listed, ","))
}

// A target group is in use while a listener or a rule forwards to it, and
// deleting the load balancer frees it.
func TestELBv2_TargetGroupUse(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	use := newELBv2Use(t, client)
	listener := use.listen(t, client, use.blue)
	states := map[string]string{"1 listener forwards to blue": use.state(t, client)}

	rule, err := client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
		ListenerArn: listener,
		Priority:    aws.Int32(10),
		Conditions:  []types.RuleCondition{{Field: aws.String("path-pattern"), Values: []string{"/green"}}},
		Actions:     []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: use.green}},
	})
	if err != nil {
		t.Fatal(err)
	}

	states["2 rule forwards to green"] = use.state(t, client)

	_, inUse := client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: use.green})
	states["3 delete of the rule group"] = pageSizeRefusalOf(t, inUse).Code

	if _, err := client.ModifyListener(ctx, &elasticloadbalancingv2.ModifyListenerInput{
		ListenerArn: listener,
		DefaultActions: []types.Action{{
			Type: types.ActionTypeEnumForward,
			ForwardConfig: &types.ForwardActionConfig{TargetGroups: []types.TargetGroupTuple{
				{TargetGroupArn: use.green, Weight: aws.Int32(1)},
			}},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{
		RuleArn: rule.Rules[0].RuleArn,
		Actions: []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: use.blue}},
	}); err != nil {
		t.Fatal(err)
	}

	states["4 default weighted to green, rule to blue"] = use.state(t, client)

	// A group that a default action and a rule forward to names the load
	// balancer once.
	if _, err := client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{
		RuleArn: rule.Rules[0].RuleArn,
		Actions: []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: use.green}},
	}); err != nil {
		t.Fatal(err)
	}

	states["5 both to green"] = use.state(t, client)

	_, inUse = client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: use.green})
	states["6 delete of the default group"] = pageSizeRefusalOf(t, inUse).Code

	if _, err := client.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{
		LoadBalancerArn: use.loadBalancer,
	}); err != nil {
		t.Fatal(err)
	}

	for _, group := range []*string{use.blue, use.green} {
		if _, err := client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: group}); err != nil {
			t.Fatal(err)
		}
	}

	golden.New(t).Assert(t.Name(), states)
}
