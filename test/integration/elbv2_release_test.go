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

func TestELBv2_TargetGroupUse(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	use := newELBv2Use(t, client)
	states := map[string]string{"1 no listener": use.state(t, client)}

	deletion := func(group *string) string {
		_, err := client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: group})

		return pageSizeRefusalOf(t, err).Code
	}

	listener := use.listen(t, client, use.blue)
	states["2 listener forwards to blue"] = use.state(t, client)

	rule, err := client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
		ListenerArn: listener,
		Priority:    aws.Int32(10),
		Conditions:  []types.RuleCondition{{Field: aws.String("path-pattern"), Values: []string{"/green"}}},
		Actions:     []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: use.green}},
	})
	if err != nil {
		t.Fatal(err)
	}

	states["3 rule forwards to green"] = use.state(t, client)
	states["4 delete of the default group"] = deletion(use.blue)
	states["5 delete of the rule group"] = deletion(use.green)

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

	states["6 default weighted to green"] = use.state(t, client)
	states["7 delete of the weighted group"] = deletion(use.green)

	if _, err := client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{
		RuleArn: rule.Rules[0].RuleArn,
		Actions: []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: use.blue}},
	}); err != nil {
		t.Fatal(err)
	}

	states["8 rule moved to blue"] = use.state(t, client)

	if _, err := client.DeleteRule(ctx, &elasticloadbalancingv2.DeleteRuleInput{RuleArn: rule.Rules[0].RuleArn}); err != nil {
		t.Fatal(err)
	}

	states["9 rule deleted"] = use.state(t, client)

	if _, err := client.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{ListenerArn: listener}); err != nil {
		t.Fatal(err)
	}

	states["a listener deleted"] = use.state(t, client)

	for _, group := range []*string{use.blue, use.green} {
		if _, err := client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: group}); err != nil {
			t.Fatal(err)
		}
	}

	golden.New(t).Assert(t.Name(), states)
}

func TestELBv2_DeleteLoadBalancerReleasesTargetGroup(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	use := newELBv2Use(t, client)
	use.listen(t, client, use.blue)

	states := map[string]string{"1 before": use.state(t, client)}

	if _, err := client.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{
		LoadBalancerArn: use.loadBalancer,
	}); err != nil {
		t.Fatal(err)
	}

	out, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		TargetGroupArns: []string{aws.ToString(use.blue)},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, ofDeleted := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		LoadBalancerArn: use.loadBalancer,
	})
	_, deletion := client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: use.blue})

	states["2 load balancers of the group after"] = fmt.Sprint(len(out.TargetGroups[0].LoadBalancerArns))
	states["3 groups of the deleted load balancer"] = pageSizeRefusalOf(t, ofDeleted).Code
	states["4 delete of the group"] = fmt.Sprint(deletion == nil)

	golden.New(t).Assert(t.Name(), states)
}
