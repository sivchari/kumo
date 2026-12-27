//go:build integration

package integration

import (
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

func TestELBv2_UnknownTargetGroup(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	use := newELBv2Use(t, client)
	listener := use.listen(t, client, use.blue)

	missing := aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/zz-missing/0000000000000000")
	forward := []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: missing}}
	weighted := []types.Action{{
		Type: types.ActionTypeEnumForward,
		ForwardConfig: &types.ForwardActionConfig{TargetGroups: []types.TargetGroupTuple{
			{TargetGroupArn: use.green, Weight: aws.Int32(1)},
			{TargetGroupArn: missing, Weight: aws.Int32(1)},
		}},
	}}
	path := func(value string) []types.RuleCondition {
		return []types.RuleCondition{{Field: aws.String("path-pattern"), Values: []string{value}}}
	}

	rule, err := client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
		ListenerArn: listener,
		Priority:    aws.Int32(10),
		Conditions:  path("/kept"),
		Actions:     []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: use.blue}},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	refusal := func(err error) string {
		refused := pageSizeRefusalOf(t, err)

		return fmt.Sprintf("%s: %s", refused.Code, refused.Message)
	}

	_, err = client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: use.loadBalancer,
		Protocol:        types.ProtocolEnumHttp,
		Port:            aws.Int32(81),
		DefaultActions:  forward,
	})
	got["1 create listener"] = refusal(err)

	_, err = client.ModifyListener(ctx, &elasticloadbalancingv2.ModifyListenerInput{
		ListenerArn:    listener,
		Port:           aws.Int32(82),
		DefaultActions: weighted,
	})
	got["2 modify listener, weighted"] = refusal(err)

	_, err = client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
		ListenerArn: listener,
		Priority:    aws.Int32(20),
		Conditions:  path("/refused"),
		Actions:     weighted,
	})
	got["3 create rule, weighted"] = refusal(err)

	_, err = client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{
		RuleArn:    rule.Rules[0].RuleArn,
		Conditions: path("/refused"),
		Actions:    forward,
	})
	got["4 modify rule"] = refusal(err)

	listeners, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
		LoadBalancerArn: use.loadBalancer,
	})
	if err != nil {
		t.Fatal(err)
	}

	rules, err := client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{ListenerArn: listener})
	if err != nil {
		t.Fatal(err)
	}

	got["5 listeners"] = fmt.Sprintf("%d on port %d", len(listeners.Listeners), aws.ToInt32(listeners.Listeners[0].Port))
	// The default rule, which has no condition, comes last.
	got["6 rules"] = fmt.Sprintf("%d, the first for %s", len(rules.Rules), rules.Rules[0].Conditions[0].Values[0])
	got["7 groups in use"] = use.state(t, client)

	golden.New(t).Assert(t.Name(), got)
}
