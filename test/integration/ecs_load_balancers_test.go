//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

// createECSTargetGroup creates a target group of the target type.
func createECSTargetGroup(t *testing.T, client *elasticloadbalancingv2.Client, name string, targetType elbv2types.TargetTypeEnum) *string {
	t.Helper()

	in := elbv2HTTPGroup(name)
	in.TargetType = targetType

	return createELBv2TargetGroup(t, client, in)
}

// newECSBalancer creates a load balancer with a listener for each of the target
// groups.
func newECSBalancer(t *testing.T, client *elasticloadbalancingv2.Client, name string, groups ...*string) {
	t.Helper()

	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String(name), Subnets: []string{"subnet-one", "subnet-two"},
	})

	for i, group := range groups {
		if _, err := client.CreateListener(t.Context(), &elasticloadbalancingv2.CreateListenerInput{
			LoadBalancerArn: lb, Protocol: elbv2types.ProtocolEnumHttp, Port: aws.Int32(int32(80 + i)),
			DefaultActions: elbv2Forward(group),
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// ecsTargets returns the targets of a target group with their health.
func ecsTargets(t *testing.T, client *elasticloadbalancingv2.Client, group *string) []string {
	t.Helper()

	out, err := client.DescribeTargetHealth(t.Context(), &elasticloadbalancingv2.DescribeTargetHealthInput{
		TargetGroupArn: group,
	})
	if err != nil {
		t.Fatal(err)
	}

	targets := []string{}
	for _, d := range out.TargetHealthDescriptions {
		targets = append(targets, fmt.Sprintf("%s:%d %s",
			aws.ToString(d.Target.Id), aws.ToInt32(d.Target.Port), d.TargetHealth.State))
	}

	slices.Sort(targets)

	return targets
}

// ecsTaskAddress returns the private address of the network interface of a task.
func ecsTaskAddress(task types.Task) string {
	return aws.ToString(task.Containers[0].NetworkInterfaces[0].PrivateIpv4Address)
}

// ecsWebBalancer is the load balancer entry of the container that
// registerECSTask defines.
func ecsWebBalancer(group *string) types.LoadBalancer {
	return types.LoadBalancer{TargetGroupArn: group, ContainerName: aws.String("web"), ContainerPort: aws.Int32(80)}
}

// The running tasks of a service, and no others, are the targets of its target
// groups.
func TestECS_ServiceLoadBalancer(t *testing.T) {
	client := newECSClient(t)
	elb := newELBv2Client(t)
	ctx := t.Context()
	blue := createECSTargetGroup(t, elb, "ecs-blue", elbv2types.TargetTypeEnumIp)
	green := createECSTargetGroup(t, elb, "ecs-green", elbv2types.TargetTypeEnumIp)
	newECSBalancer(t, elb, "ecs-lb", blue, green)

	cluster := aws.String("balanced")
	createECSCluster(t, client, *cluster)
	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String("balanced"), NetworkMode: types.NetworkModeAwsvpc,
	})
	network, _ := newECSNetwork(t, "10.63.0.0/16", "10.63.1.0/24")
	got := map[string]any{}

	snapshot := func(state string) {
		t.Helper()

		got[state] = map[string][]string{"blue": ecsTargets(t, elb, blue), "green": ecsTargets(t, elb, green)}
	}
	update := func(state string, in ecs.UpdateServiceInput) {
		t.Helper()

		in.Cluster, in.Service = cluster, aws.String("web")

		if _, err := client.UpdateService(ctx, &in); err != nil {
			t.Fatal(err)
		}

		snapshot(state)
	}

	if _, err := client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: task.TaskDefinitionArn,
		LaunchType: types.LaunchTypeFargate, DesiredCount: aws.Int32(2), NetworkConfiguration: network,
		LoadBalancers: []types.LoadBalancer{ecsWebBalancer(blue)},
	}); err != nil {
		t.Fatal(err)
	}

	snapshot("1 created")
	update("2 scaled out", ecs.UpdateServiceInput{DesiredCount: aws.Int32(3)})

	// The task of a known address, as which one stops says which ones a scale-in
	// keeps.
	running := ecsServiceTasks(t, client, *cluster, "web", types.DesiredStatusRunning)
	if len(running) == 0 {
		t.Fatal("the service runs no task")
	}

	first := slices.MinFunc(running, func(a, b types.Task) int {
		return strings.Compare(ecsTaskAddress(a), ecsTaskAddress(b))
	})

	if _, err := client.StopTask(ctx, &ecs.StopTaskInput{Cluster: cluster, Task: first.TaskArn}); err != nil {
		t.Fatal(err)
	}

	snapshot("3 after stopping a task")
	update("4 scaled in", ecs.UpdateServiceInput{DesiredCount: aws.Int32(1)})
	update("5 moved to green", ecs.UpdateServiceInput{LoadBalancers: []types.LoadBalancer{ecsWebBalancer(green)}})
	update("6 without load balancers", ecs.UpdateServiceInput{LoadBalancers: []types.LoadBalancer{}})
	update("7 back to blue", ecs.UpdateServiceInput{LoadBalancers: []types.LoadBalancer{ecsWebBalancer(blue)}})

	if _, err := client.DeleteService(ctx, &ecs.DeleteServiceInput{
		Cluster: cluster, Service: aws.String("web"), Force: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	snapshot("8 deleted")

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A service is refused load balancers that its tasks could not serve.
func TestECS_ServiceLoadBalancerRefusals(t *testing.T) {
	client := newECSClient(t)
	elb := newELBv2Client(t)
	ctx := t.Context()
	ip := createECSTargetGroup(t, elb, "ecs-ip", elbv2types.TargetTypeEnumIp)
	instance := createECSTargetGroup(t, elb, "ecs-instance", elbv2types.TargetTypeEnumInstance)
	unused := createECSTargetGroup(t, elb, "ecs-unused", elbv2types.TargetTypeEnumIp)
	newECSBalancer(t, elb, "ecs-refuse-lb", ip, instance)

	cluster := aws.String("unbalanced")
	createECSCluster(t, client, *cluster)
	awsvpc := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String("unbalanced-awsvpc"), NetworkMode: types.NetworkModeAwsvpc,
	}).TaskDefinitionArn
	bridge := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String("unbalanced-bridge"),
	}).TaskDefinitionArn
	network, _ := newECSNetwork(t, "10.64.0.0/16", "10.64.1.0/24")

	verdict := func(err error) string {
		t.Helper()

		if err == nil {
			return "accepted"
		}

		return ecsCodeOf(t, err)
	}
	create := func(name string, definition *string, network *types.NetworkConfiguration, lbs ...types.LoadBalancer) string {
		t.Helper()

		_, err := client.CreateService(ctx, &ecs.CreateServiceInput{
			Cluster: cluster, ServiceName: aws.String(strings.ReplaceAll(name, " ", "-")),
			TaskDefinition: definition, NetworkConfiguration: network, LoadBalancers: lbs, DesiredCount: aws.Int32(1),
		})

		return verdict(err)
	}
	with := func(group *string, change func(*types.LoadBalancer)) types.LoadBalancer {
		lb := ecsWebBalancer(group)
		change(&lb)

		return lb
	}
	missing := aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/none/0123456789abcdef")

	got := map[string]string{
		"awsvpc without network": create("awsvpc without network", awsvpc, nil),
		"group and name": create("group and name", awsvpc, network,
			with(ip, func(lb *types.LoadBalancer) { lb.LoadBalancerName = aws.String("classic") })),
		"neither group nor name": create("neither", awsvpc, network, ecsWebBalancer(nil)),
		"unknown container": create("unknown container", awsvpc, network,
			with(ip, func(lb *types.LoadBalancer) { lb.ContainerName = aws.String("db") })),
		"unknown port": create("unknown port", awsvpc, network,
			with(ip, func(lb *types.LoadBalancer) { lb.ContainerPort = aws.Int32(81) })),
		"missing group":             create("missing group", awsvpc, network, ecsWebBalancer(missing)),
		"group of no load balancer": create("unused group", awsvpc, network, ecsWebBalancer(unused)),
		"instance group for awsvpc": create("instance for awsvpc", awsvpc, network, ecsWebBalancer(instance)),
		"ip group for bridge":       create("ip for bridge", bridge, nil, ecsWebBalancer(ip)),
		"instance group for bridge": create("instance for bridge", bridge, nil, ecsWebBalancer(instance)),
		"accepted":                  create("web", awsvpc, network, ecsWebBalancer(ip)),
	}

	for name, in := range map[string]ecs.UpdateServiceInput{
		"update to a group of no load balancer": {LoadBalancers: []types.LoadBalancer{ecsWebBalancer(unused)}},
		"update to a task definition of bridge": {TaskDefinition: bridge, LoadBalancers: []types.LoadBalancer{ecsWebBalancer(ip)}},
	} {
		in.Cluster, in.Service = cluster, aws.String("web")

		_, err := client.UpdateService(ctx, &in)
		got[name] = verdict(err)
	}

	golden.New(t).Assert(t.Name(), got)
}
