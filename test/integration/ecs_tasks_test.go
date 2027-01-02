//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

// newECSNetwork creates a VPC with a subnet of each of the blocks, and returns
// the configuration of tasks in them and the subnets labelled by their block.
func newECSNetwork(t *testing.T, vpcBlock string, subnetBlocks ...string) (*types.NetworkConfiguration, map[string]string) {
	t.Helper()

	client := newEC2Client(t)
	ctx := t.Context()

	vpc, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{CidrBlock: aws.String(vpcBlock)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: vpc.Vpc.VpcId})
	})

	var ids []string

	labels := map[string]string{}

	for _, block := range subnetBlocks {
		subnet, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{VpcId: vpc.Vpc.VpcId, CidrBlock: aws.String(block)})
		if err != nil {
			t.Fatal(err)
		}

		id := aws.ToString(subnet.Subnet.SubnetId)
		ids = append(ids, id)
		labels[id] = block

		t.Cleanup(func() {
			_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(id)})
		})
	}

	return &types.NetworkConfiguration{AwsvpcConfiguration: &types.AwsVpcConfiguration{Subnets: ids}}, labels
}

// ecsServiceTasks returns the tasks of a service that are to have the status.
func ecsServiceTasks(t *testing.T, client *ecs.Client, cluster, service string, status types.DesiredStatus) []types.Task {
	t.Helper()

	listed, err := client.ListTasks(t.Context(), &ecs.ListTasksInput{
		Cluster: aws.String(cluster), ServiceName: aws.String(service), DesiredStatus: status,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.TaskArns) == 0 {
		return nil
	}

	described, err := client.DescribeTasks(t.Context(), &ecs.DescribeTasksInput{
		Cluster: aws.String(cluster), Tasks: listed.TaskArns,
	})
	if err != nil {
		t.Fatal(err)
	}

	return described.Tasks
}

// A service runs as many tasks as it wants, in its subnets, and replaces those
// that stop.
func TestECS_ServiceTasks(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String("scheduled")
	createECSCluster(t, client, *cluster)
	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String("scheduled"), NetworkMode: types.NetworkModeAwsvpc,
	})
	network, subnets := newECSNetwork(t, "10.62.0.0/16", "10.62.1.0/24", "10.62.2.0/24")
	got := map[string]any{}
	known := map[string]bool{}

	// snapshot records the running tasks, marking those that the last one did
	// not have.
	snapshot := func(state string) {
		t.Helper()

		var lines []string

		for _, running := range ecsServiceTasks(t, client, *cluster, "web", types.DesiredStatusRunning) {
			details := map[string]string{}
			for _, d := range running.Attachments[0].Details {
				details[aws.ToString(d.Name)] = aws.ToString(d.Value)
			}

			arn := aws.ToString(running.TaskArn)
			lines = append(lines, fmt.Sprintf("%s in %s %s group=%s new=%t container=%s",
				details["privateIPv4Address"], subnets[details["subnetId"]], aws.ToString(running.LastStatus),
				aws.ToString(running.Group), !known[arn],
				aws.ToString(running.Containers[0].NetworkInterfaces[0].PrivateIpv4Address)))
			known[arn] = true
		}

		slices.Sort(lines)

		services, err := client.DescribeServices(ctx, &ecs.DescribeServicesInput{Cluster: cluster, Services: []string{"web"}})
		if err != nil {
			t.Fatal(err)
		}

		clusters, err := client.DescribeClusters(ctx, &ecs.DescribeClustersInput{Clusters: []string{*cluster}})
		if err != nil {
			t.Fatal(err)
		}

		s := services.Services[0]
		got[state] = map[string]any{
			"tasks": lines, "cluster": clusters.Clusters[0].RunningTasksCount,
			"service": fmt.Sprintf("desired=%d running=%d pending=%d deployments=%d running=%d",
				s.DesiredCount, s.RunningCount, s.PendingCount, len(s.Deployments), s.Deployments[0].RunningCount),
		}
	}
	update := func(state string, in ecs.UpdateServiceInput) string {
		t.Helper()

		in.Cluster, in.Service = cluster, aws.String("web")

		out, err := client.UpdateService(ctx, &in)
		if err != nil {
			t.Fatal(err)
		}

		snapshot(state)

		return aws.ToString(out.Service.Deployments[0].Id)
	}

	created, err := client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: task.TaskDefinitionArn,
		LaunchType: types.LaunchTypeFargate, DesiredCount: aws.Int32(2), NetworkConfiguration: network,
	})
	if err != nil {
		t.Fatal(err)
	}

	snapshot("1 created")

	scaled := update("2 scaled out", ecs.UpdateServiceInput{DesiredCount: aws.Int32(3)})
	update("3 scaled in", ecs.UpdateServiceInput{DesiredCount: aws.Int32(1)})

	running := ecsServiceTasks(t, client, *cluster, "web", types.DesiredStatusRunning)
	if _, err := client.StopTask(ctx, &ecs.StopTaskInput{Cluster: cluster, Task: running[0].TaskArn}); err != nil {
		t.Fatal(err)
	}

	snapshot("4 after stopping the task")

	forced := update("5 forced", ecs.UpdateServiceInput{ForceNewDeployment: true})
	got["deployments"] = map[string]bool{
		"scaling keeps it":   scaled == aws.ToString(created.Service.Deployments[0].Id),
		"forcing changes it": forced != scaled,
		"an ECS one":         strings.HasPrefix(forced, "ecs-svc/"),
	}

	_, err = client.DeleteService(ctx, &ecs.DeleteServiceInput{Cluster: cluster, Service: aws.String("web")})
	got["6 delete while scaled up"] = ecsCodeOf(t, err)

	update("7 scaled to zero", ecs.UpdateServiceInput{DesiredCount: aws.Int32(0)})
	got["8 stopped tasks"] = len(ecsServiceTasks(t, client, *cluster, "web", types.DesiredStatusStopped))

	if _, err := client.DeleteService(ctx, &ecs.DeleteServiceInput{Cluster: cluster, Service: aws.String("web")}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A task that is run by itself takes an address of its subnets, and only a task
// definition that is active can be run.
func TestECS_RunTaskNetwork(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String("standalone")
	createECSCluster(t, client, *cluster)
	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String(uniqueECSName("standalone")), NetworkMode: types.NetworkModeAwsvpc,
	})
	network, subnets := newECSNetwork(t, "10.65.0.0/16", "10.65.1.0/24", "10.65.2.0/24")
	got := map[string]any{}
	input := &ecs.RunTaskInput{
		Cluster: cluster, TaskDefinition: task.Family, Count: aws.Int32(3), LaunchType: types.LaunchTypeFargate,
		NetworkConfiguration: network,
	}

	out, err := client.RunTask(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	var addresses []string

	for _, running := range out.Tasks {
		subnet := aws.ToString(running.Attachments[0].Details[0].Value)
		addresses = append(addresses, ecsTaskAddress(running)+" in "+subnets[subnet])

		t.Cleanup(func() {
			_, _ = client.StopTask(context.Background(), &ecs.StopTaskInput{Cluster: cluster, Task: running.TaskArn})
		})
	}

	slices.Sort(addresses)
	got["tasks"] = addresses

	input.NetworkConfiguration = nil
	_, err = client.RunTask(ctx, input)
	got["without network"] = ecsCodeOf(t, err)

	if _, err := client.DeregisterTaskDefinition(ctx, &ecs.DeregisterTaskDefinitionInput{
		TaskDefinition: task.TaskDefinitionArn,
	}); err != nil {
		t.Fatal(err)
	}

	input.NetworkConfiguration, input.TaskDefinition = network, task.TaskDefinitionArn
	_, err = client.RunTask(ctx, input)
	got["inactive task definition"] = ecsCodeOf(t, err)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A service cannot be created to run what ECS cannot run.
func TestECS_CreateServiceRefusals(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String("refused")
	createECSCluster(t, client, *cluster)
	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String("refused")})
	inactive := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String("refused-inactive")})

	if _, err := client.DeregisterTaskDefinition(ctx, &ecs.DeregisterTaskDefinitionInput{
		TaskDefinition: inactive.TaskDefinitionArn,
	}); err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}

	for name, in := range map[string]*ecs.CreateServiceInput{
		"fargate launch of a bridge task definition": {
			TaskDefinition: task.TaskDefinitionArn, LaunchType: types.LaunchTypeFargate,
		},
		"fargate strategy of a bridge task definition": {
			TaskDefinition:           task.TaskDefinitionArn,
			CapacityProviderStrategy: []types.CapacityProviderStrategyItem{{CapacityProvider: aws.String("FARGATE_SPOT")}},
		},
		"unknown task definition":  {TaskDefinition: aws.String("refused-none")},
		"inactive task definition": {TaskDefinition: inactive.TaskDefinitionArn},
		"negative desired count":   {TaskDefinition: task.TaskDefinitionArn, DesiredCount: aws.Int32(-1)},
	} {
		in.Cluster, in.ServiceName = cluster, aws.String("web")

		_, err := client.CreateService(ctx, in)
		got[name] = ecsCodeOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}

// A count beyond the quotas of ECS is a mistake, not that many tasks.
func TestECS_TaskQuotas(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String(uniqueECSName("quotas"))
	createECSCluster(t, client, *cluster)
	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String("quotas")}).TaskDefinitionArn

	run := func(count int32) (*ecs.RunTaskOutput, error) {
		return client.RunTask(ctx, &ecs.RunTaskInput{Cluster: cluster, TaskDefinition: task, Count: aws.Int32(count)})
	}

	ran, err := run(10)
	if err != nil {
		t.Fatal(err)
	}

	if len(ran.Tasks) != 10 {
		t.Errorf("run of 10 tasks started %d", len(ran.Tasks))
	}

	got := map[string]string{}

	for name, count := range map[string]int32{"run of 11 tasks": 11, "run of -1 tasks": -1} {
		_, err := run(count)
		got[name] = ecsCodeOf(t, err)
	}

	_, err = client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("huge"), TaskDefinition: task, DesiredCount: aws.Int32(5001),
	})
	got["create of 5001 tasks"] = ecsCodeOf(t, err)

	if _, err := client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: task, DesiredCount: aws.Int32(1),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.UpdateService(ctx, &ecs.UpdateServiceInput{
		Cluster: cluster, Service: aws.String("web"), DesiredCount: aws.Int32(5001),
	})
	got["update to 5001 tasks"] = ecsCodeOf(t, err)

	golden.New(t).Assert(t.Name(), got)
}
