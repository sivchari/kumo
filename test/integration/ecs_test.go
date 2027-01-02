//go:build integration

package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

func newECSClient(t *testing.T) *ecs.Client {
	t.Helper()

	return ecs.NewFromConfig(awsConfig(t), func(o *ecs.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// revisionOf returns the ":n" that ends the ARN of a task definition.
func revisionOf(arn *string) string {
	s := aws.ToString(arn)

	return s[strings.LastIndex(s, ":"):]
}

// A cluster is listed and described from its creation until it is deleted,
// which its services prevent.
func TestECS_ClusterLifecycle(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	name := aws.String(uniqueECSName("lifecycle"))
	got := map[string]any{}

	unnamed, err := client.CreateCluster(ctx, &ecs.CreateClusterInput{})
	if err != nil {
		t.Fatal(err)
	}

	got["1 created without a name"] = aws.ToString(unnamed.Cluster.ClusterName)

	createECSCluster(t, client, *name)

	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String("lifecycle")})
	if _, err := client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: name, ServiceName: aws.String("web"), TaskDefinition: task.TaskDefinitionArn,
	}); err != nil {
		t.Fatal(err)
	}

	describe := func(step string) {
		t.Helper()

		out, err := client.DescribeClusters(ctx, &ecs.DescribeClustersInput{Clusters: []string{*name}})
		if err != nil {
			t.Fatal(err)
		}

		listed := false

		paginator := ecs.NewListClustersPaginator(client, &ecs.ListClustersInput{})
		for paginator.HasMorePages() {
			page, err := paginator.NextPage(ctx)
			if err != nil {
				t.Fatal(err)
			}

			listed = listed || slices.ContainsFunc(page.ClusterArns, func(arn string) bool {
				return strings.HasSuffix(arn, "/"+*name)
			})
		}

		state := map[string]any{"listed": listed}
		for _, cluster := range out.Clusters {
			state["status"], state["services"] = aws.ToString(cluster.Status), cluster.ActiveServicesCount
		}

		for _, failure := range out.Failures {
			state["failure"] = aws.ToString(failure.Reason)
		}

		got[step] = state
	}

	describe("2 with a service")

	_, err = client.DeleteCluster(ctx, &ecs.DeleteClusterInput{Cluster: name})
	got["3 delete with a service"] = ecsCodeOf(t, err)

	if _, err := client.DeleteService(ctx, &ecs.DeleteServiceInput{Cluster: name, Service: aws.String("web")}); err != nil {
		t.Fatal(err)
	}

	describe("4 service deleted")

	deleted, err := client.DeleteCluster(ctx, &ecs.DeleteClusterInput{Cluster: name})
	if err != nil {
		t.Fatal(err)
	}

	got["5 deleted"] = aws.ToString(deleted.Cluster.Status)
	describe("6 after deletion")

	golden.New(t).Assert(t.Name(), got)
}

// Registering and deregistering answer with the revision they are about.
func TestECS_RegisterAndDeregisterTaskDefinition(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	family := aws.String(uniqueECSName("registered"))
	got := map[string]any{}
	report := func(step string, definition *types.TaskDefinition, tags []types.Tag) {
		got[step] = map[string]any{
			"revision": definition.Revision, "arn": revisionOf(definition.TaskDefinitionArn), "status": definition.Status,
			"tags": ecsTagStrings(tags), "deregistered": definition.DeregisteredAt != nil,
		}
	}
	register := func(step string, tags []types.Tag) {
		t.Helper()

		out, err := client.RegisterTaskDefinition(ctx, &ecs.RegisterTaskDefinitionInput{
			Family: family, Tags: tags,
			ContainerDefinitions: []types.ContainerDefinition{{
				Name: aws.String("web"), Image: aws.String("nginx"), Memory: aws.Int32(128),
			}},
		})
		if err != nil {
			t.Fatal(err)
		}

		report(step, out.TaskDefinition, out.Tags)
	}

	register("1 first", nil)
	register("2 second, with a tag", []types.Tag{ecsTag("env", "test")})

	out, err := client.DeregisterTaskDefinition(ctx, &ecs.DeregisterTaskDefinitionInput{
		TaskDefinition: aws.String(*family + ":1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	report("3 first deregistered", out.TaskDefinition, nil)

	golden.New(t).Assert(t.Name(), got)
}

// A task runs the containers of its definition until it is stopped, and is
// found by its family.
func TestECS_RunAndStopTask(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String(uniqueECSName("run"))
	createECSCluster(t, client, *cluster)

	run := func(family string) string {
		t.Helper()

		registered, err := client.RegisterTaskDefinition(ctx, &ecs.RegisterTaskDefinitionInput{
			Family: aws.String(family),
			ContainerDefinitions: []types.ContainerDefinition{
				{Name: aws.String("web"), Image: aws.String("nginx"), Memory: aws.Int32(128)},
				{Name: aws.String("log"), Image: aws.String("fluentd"), Memory: aws.Int32(128)},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		out, err := client.RunTask(ctx, &ecs.RunTaskInput{Cluster: cluster, TaskDefinition: registered.TaskDefinition.TaskDefinitionArn})
		if err != nil {
			t.Fatal(err)
		}

		return aws.ToString(out.Tasks[0].TaskArn)
	}
	family := uniqueECSName("run-one")
	one, other := run(family), run(uniqueECSName("run-other"))
	got := map[string]any{}
	state := func(step string, task types.Task) {
		containers := []string{}
		for _, c := range task.Containers {
			containers = append(containers, aws.ToString(c.Name)+" "+aws.ToString(c.Image)+" "+aws.ToString(c.LastStatus))
		}

		got[step] = map[string]any{
			"last": aws.ToString(task.LastStatus), "desired": aws.ToString(task.DesiredStatus),
			"reason": aws.ToString(task.StoppedReason), "stopped": task.StoppedAt != nil, "containers": containers,
		}
	}

	described, err := client.DescribeTasks(ctx, &ecs.DescribeTasksInput{Cluster: cluster, Tasks: []string{one, "none"}})
	if err != nil {
		t.Fatal(err)
	}

	state("1 running", described.Tasks[0])

	failures := []string{}
	for _, f := range described.Failures {
		failures = append(failures, aws.ToString(f.Arn)+" "+aws.ToString(f.Reason))
	}

	got["2 failures"] = failures

	listed := func(step string, in ecs.ListTasksInput) {
		t.Helper()

		in.Cluster = cluster

		out, err := client.ListTasks(ctx, &in)
		if err != nil {
			t.Fatal(err)
		}

		got[step] = map[string]bool{"one": slices.Contains(out.TaskArns, one), "other": slices.Contains(out.TaskArns, other)}
	}

	listed("3 of the family", ecs.ListTasksInput{Family: &family})

	stopped, err := client.StopTask(ctx, &ecs.StopTaskInput{Cluster: cluster, Task: &one, Reason: aws.String("Test stop")})
	if err != nil {
		t.Fatal(err)
	}

	state("4 stopped", *stopped.Task)
	listed("5 running ones", ecs.ListTasksInput{})
	listed("6 stopped ones", ecs.ListTasksInput{DesiredStatus: types.DesiredStatusStopped})

	golden.New(t).Assert(t.Name(), got)
}

// A service updated to another task definition runs that one.
func TestECS_UpdateService(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String(uniqueECSName("update"))
	createECSCluster(t, client, *cluster)

	family := aws.String(uniqueECSName("update"))
	first := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: family})
	second := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: family})
	got := map[string]any{}
	report := func(step string, service *types.Service) {
		t.Helper()

		listed, err := client.ListTasks(ctx, &ecs.ListTasksInput{Cluster: cluster, ServiceName: aws.String("web")})
		if err != nil {
			t.Fatal(err)
		}

		tasks, err := client.DescribeTasks(ctx, &ecs.DescribeTasksInput{Cluster: cluster, Tasks: listed.TaskArns})
		if err != nil {
			t.Fatal(err)
		}

		running := []string{}
		for _, task := range tasks.Tasks {
			running = append(running, revisionOf(task.TaskDefinitionArn))
		}

		got[step] = map[string]any{
			"launch type": service.LaunchType, "task definition": revisionOf(service.TaskDefinition), "tasks": running,
		}
	}

	created, err := client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: first.TaskDefinitionArn,
		DesiredCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	report("1 created", created.Service)

	updated, err := client.UpdateService(ctx, &ecs.UpdateServiceInput{
		Cluster: cluster, Service: aws.String("web"), TaskDefinition: second.TaskDefinitionArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	report("2 updated", updated.Service)

	golden.New(t).Assert(t.Name(), got)
}
