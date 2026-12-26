//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

func TestELBv2_DeleteLoadBalancerReleasesTargetGroup(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	name := uniqueName("zz-release")

	lb, err := client.CreateLoadBalancer(ctx, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name:    aws.String(name),
		Subnets: []string{"subnet-aaaa1111", "subnet-bbbb2222"},
	})
	if err != nil {
		t.Fatal(err)
	}

	lbArn := lb.LoadBalancers[0].LoadBalancerArn

	tg, err := client.CreateTargetGroup(ctx, &elasticloadbalancingv2.CreateTargetGroupInput{
		Name:     aws.String(name),
		Protocol: types.ProtocolEnumHttp,
		Port:     aws.Int32(80),
		VpcId:    aws.String("vpc-release"),
	})
	if err != nil {
		t.Fatal(err)
	}

	tgArn := tg.TargetGroups[0].TargetGroupArn

	t.Cleanup(func() {
		_, _ = client.DeleteTargetGroup(context.Background(), &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: tgArn})
	})

	if _, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lbArn,
		Protocol:        types.ProtocolEnumHttp,
		Port:            aws.Int32(80),
		DefaultActions:  []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: tgArn}},
	}); err != nil {
		t.Fatal(err)
	}

	associated := func() []string {
		out, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
			TargetGroupArns: []string{aws.ToString(tgArn)},
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.TargetGroups[0].LoadBalancerArns
	}

	before := associated()

	if _, err := client.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{LoadBalancerArn: lbArn}); err != nil {
		t.Fatal(err)
	}

	_, ofDeleted := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{LoadBalancerArn: lbArn})

	golden.New(t).Assert(t.Name(), map[string]any{
		"associatedBeforeDelete":      slices.Equal(before, []string{aws.ToString(lbArn)}),
		"loadBalancersAfterDelete":    len(associated()),
		"groupsOfDeletedLoadBalancer": pageSizeRefusalOf(t, ofDeleted).Code,
	})
}
