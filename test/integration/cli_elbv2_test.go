//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/sivchari/golden"
)

// The values of the command line reach the members of the request, including
// those of the structures in a list.
func TestCLI_ELBv2_LoadBalancerListener(t *testing.T) {
	client := newELBv2Client(t)
	ignore := golden.WithIgnoreFields(
		"LoadBalancerArn", "TargetGroupArn", "ListenerArn", "DNSName", "CanonicalHostedZoneId", "CreatedTime",
		"VpcId", "ResultMetadata",
	)
	create := func(key, arnField string, args ...string) (string, []byte) {
		t.Helper()

		out := runCLI(t, append([]string{"elbv2"}, args...)...)
		resources, _ := decodeCLIJSON(t, out)[key].([]any)

		if len(resources) != 1 {
			t.Fatalf("%v: %s", args, out)
		}

		resource, _ := resources[0].(map[string]any)
		arn, _ := resource[arnField].(string)

		return arn, out
	}

	// The load balancer is deleted first, since its listener uses the group.
	group, _ := create("TargetGroups", "TargetGroupArn", "create-target-group",
		"--name", "cli-elbv2", "--protocol", "HTTP", "--port", "80", "--vpc-id", "vpc-12345678", "--target-type", "ip")

	t.Cleanup(func() {
		_, _ = client.DeleteTargetGroup(context.Background(), &elasticloadbalancingv2.DeleteTargetGroupInput{
			TargetGroupArn: aws.String(group),
		})
	})

	lb, lbOut := create("LoadBalancers", "LoadBalancerArn", "create-load-balancer",
		"--name", "cli-elbv2", "--subnet-mappings", "SubnetId=subnet-one", "--subnet-mappings", "SubnetId=subnet-two")

	t.Cleanup(func() {
		_, _ = client.DeleteLoadBalancer(context.Background(), &elasticloadbalancingv2.DeleteLoadBalancerInput{
			LoadBalancerArn: aws.String(lb),
		})
	})

	golden.New(t, ignore).Assert(t.Name()+"_load_balancer", lbOut)

	runCLI(t, "elbv2", "register-targets", "--target-group-arn", group,
		"--targets", "Id=10.0.0.1,Port=8080", "--targets", "Id=10.0.0.2")
	runCLI(t, "elbv2", "create-listener", "--load-balancer-arn", lb, "--port", "8000", "--protocol", "HTTP",
		"--default-actions", `[{"Type":"forward","TargetGroupArn":"`+group+`"}]`)

	golden.New(t, ignore).Assert(t.Name()+"_listeners",
		runCLI(t, "elbv2", "describe-listeners", "--load-balancer-arn", lb))
	golden.New(t, ignore).Assert(t.Name()+"_target_health",
		runCLI(t, "elbv2", "describe-target-health", "--target-group-arn", group))
}
