//go:build integration

package integration

import (
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/sivchari/golden"
)

// String members that look like numbers or booleans stay strings.
func TestELBv2_StringsThatLookLikeNumbers(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()

	probed := elbv2HTTPGroup("12345")
	probed.HealthCheckPort = aws.String("8081")
	first := createELBv2TargetGroup(t, client, probed)
	second := createELBv2TargetGroup(t, client, elbv2HTTPGroup("true"))
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("54321"), Subnets: []string{"subnet-one", "subnet-two"},
	})

	groups, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		TargetGroupArns: []string{aws.ToString(first), aws.ToString(second)},
	})
	if err != nil {
		t.Fatal(err)
	}

	balancers, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		LoadBalancerArns: []string{aws.ToString(lb)},
	})
	if err != nil {
		t.Fatal(err)
	}

	lines := []string{"load balancer " + aws.ToString(balancers.LoadBalancers[0].LoadBalancerName)}
	for _, group := range groups.TargetGroups {
		lines = append(lines, fmt.Sprintf("target group %s health check port %s",
			aws.ToString(group.TargetGroupName), aws.ToString(group.HealthCheckPort)))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), lines)
}
