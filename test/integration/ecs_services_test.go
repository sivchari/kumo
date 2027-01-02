//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

// ecsCodeOf returns the error code of err.
func ecsCodeOf(t *testing.T, err error) string {
	t.Helper()

	return pageSizeRefusalOf(t, err).Code
}

// createECSCluster creates a cluster whose services the test deletes with it.
func createECSCluster(t *testing.T, client *ecs.Client, name string) {
	t.Helper()

	if _, err := client.CreateCluster(t.Context(), &ecs.CreateClusterInput{ClusterName: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		services, err := client.ListServices(ctx, &ecs.ListServicesInput{
			Cluster: aws.String(name), MaxResults: aws.Int32(100),
		})
		if err == nil {
			for _, arn := range services.ServiceArns {
				_, _ = client.DeleteService(ctx, &ecs.DeleteServiceInput{
					Cluster: aws.String(name), Service: aws.String(arn), Force: aws.Bool(true),
				})
			}
		}

		_, _ = client.DeleteCluster(ctx, &ecs.DeleteClusterInput{Cluster: aws.String(name)})
	})
}

// registerECSTask registers a task definition of one container, web, which
// listens on port 80. One of the awsvpc mode has a size that Fargate takes.
func registerECSTask(t *testing.T, client *ecs.Client, in *ecs.RegisterTaskDefinitionInput) *types.TaskDefinition {
	t.Helper()

	if in.NetworkMode == types.NetworkModeAwsvpc {
		in.Cpu, in.Memory = aws.String("256"), aws.String("512")
	}

	in.ContainerDefinitions = []types.ContainerDefinition{{
		Name: aws.String("web"), Image: aws.String("nginx:latest"), Essential: aws.Bool(true), Memory: aws.Int32(128),
		PortMappings: []types.PortMapping{{ContainerPort: aws.Int32(80)}},
	}}

	out, err := client.RegisterTaskDefinition(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	return out.TaskDefinition
}

// What a service is created and updated with is what it is described with, and
// a deleted one is described as INACTIVE. Terraform reads both.
func TestECS_DescribeServices(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String("described")
	createECSCluster(t, client, *cluster)
	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String(uniqueECSName("described")), NetworkMode: types.NetworkModeAwsvpc,
	})
	got := map[string]any{}
	input := &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: task.TaskDefinitionArn,
		LaunchType: types.LaunchTypeFargate, DesiredCount: aws.Int32(0),
		LoadBalancers: []types.LoadBalancer{{
			LoadBalancerName: aws.String("classic"), ContainerName: aws.String("web"), ContainerPort: aws.Int32(80),
		}},
		NetworkConfiguration: &types.NetworkConfiguration{AwsvpcConfiguration: &types.AwsVpcConfiguration{
			Subnets: []string{"subnet-one"}, SecurityGroups: []string{"sg-one"},
		}},
		DeploymentConfiguration: &types.DeploymentConfiguration{
			DeploymentCircuitBreaker: &types.DeploymentCircuitBreaker{Enable: true, Rollback: true},
		},
		HealthCheckGracePeriodSeconds: aws.Int32(30),
		EnableECSManagedTags:          true,
		PlacementStrategy: []types.PlacementStrategy{{
			Type: types.PlacementStrategyTypeSpread, Field: aws.String("attribute:ecs.availability-zone"),
		}},
		Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}

	if _, err := client.CreateService(ctx, input); err != nil {
		t.Fatal(err)
	}

	describe := func(state string, services []string, include ...types.ServiceField) {
		t.Helper()

		out, err := client.DescribeServices(ctx, &ecs.DescribeServicesInput{
			Cluster: cluster, Services: services, Include: include,
		})
		if err != nil {
			got[state] = ecsCodeOf(t, err)

			return
		}

		var failures []string
		for _, f := range out.Failures {
			arn := aws.ToString(f.Arn)
			failures = append(failures, arn[strings.LastIndex(arn, "/")+1:]+" "+aws.ToString(f.Reason))
		}

		got[state] = map[string]any{"services": out.Services, "failures": failures}
	}

	describe("1 created", []string{"web", "none"}, types.ServiceFieldTags)

	updated, err := client.UpdateService(ctx, &ecs.UpdateServiceInput{
		Cluster: cluster, Service: aws.String("web"), LoadBalancers: []types.LoadBalancer{},
		HealthCheckGracePeriodSeconds: aws.Int32(60), EnableExecuteCommand: aws.Bool(true),
		EnableECSManagedTags: aws.Bool(false),
	})
	if err != nil {
		t.Fatal(err)
	}

	describe("2 updated", []string{aws.ToString(updated.Service.ServiceArn)})

	_, err = client.CreateService(ctx, input)
	got["3 create again"] = ecsCodeOf(t, err)

	if _, err := client.DeleteService(ctx, &ecs.DeleteServiceInput{Cluster: cluster, Service: aws.String("web")}); err != nil {
		t.Fatal(err)
	}

	describe("4 deleted", []string{"web"})

	listed, err := client.ListServices(ctx, &ecs.ListServicesInput{Cluster: cluster})
	if err != nil {
		t.Fatal(err)
	}

	got["5 listed"] = len(listed.ServiceArns)

	_, err = client.UpdateService(ctx, &ecs.UpdateServiceInput{
		Cluster: cluster, Service: aws.String("web"), DesiredCount: aws.Int32(1),
	})
	got["6 update the deleted"] = ecsCodeOf(t, err)

	_, err = client.DeleteService(ctx, &ecs.DeleteServiceInput{Cluster: cluster, Service: aws.String("web")})
	got["7 delete again"] = ecsCodeOf(t, err)

	if _, err := client.CreateService(ctx, input); err != nil {
		t.Fatalf("create under the name of a deleted service: %v", err)
	}

	cluster = aws.String("no-such-cluster")
	describe("8 unknown cluster", []string{"web"})

	golden.New(t, golden.WithIgnoreFields(
		"ClusterArn", "ServiceArn", "TaskDefinition", "CreatedAt", "UpdatedAt", "Id", "ResultMetadata",
		// Events and rollouts are checked with the deployments.
		"Events", "RolloutStateReason",
	)).Assert(t.Name(), got)
}

// The services of a cluster come page by page.
func TestECS_ListServices(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String("listed")
	createECSCluster(t, client, *cluster)
	task := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String("listed")})

	for _, name := range []string{"c", "a", "b"} {
		if _, err := client.CreateService(ctx, &ecs.CreateServiceInput{
			Cluster: cluster, ServiceName: aws.String(name), TaskDefinition: task.TaskDefinitionArn,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var pages [][]string

	paginator := ecs.NewListServicesPaginator(client, &ecs.ListServicesInput{Cluster: cluster, MaxResults: aws.Int32(2)})
	for paginator.HasMorePages() {
		out, err := paginator.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}

		var names []string
		for _, arn := range out.ServiceArns {
			names = append(names, arn[strings.LastIndex(arn, "/")+1:])
		}

		pages = append(pages, names)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), pages)
}

// A task definition is read by its ARN, by family and revision, and by family,
// which means the newest revision that is not deregistered.
func TestECS_DescribeTaskDefinition(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	family := aws.String("read-back")
	first := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: family, Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	})
	second := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: family})
	got := map[string]any{}
	describe := func(state string, ref *string, include ...types.TaskDefinitionField) {
		t.Helper()

		out, err := client.DescribeTaskDefinition(ctx, &ecs.DescribeTaskDefinitionInput{
			TaskDefinition: ref, Include: include,
		})
		if err != nil {
			got[state] = ecsCodeOf(t, err)

			return
		}

		which := "another"

		switch out.TaskDefinition.Revision {
		case first.Revision:
			which = "first"
		case second.Revision:
			which = "second"
		}

		got[state] = map[string]any{
			"revision": which, "status": out.TaskDefinition.Status, "tags": out.Tags,
			"containers": out.TaskDefinition.ContainerDefinitions,
		}
	}

	describe("1 by family", family)
	describe("2 by ARN with tags", first.TaskDefinitionArn, types.TaskDefinitionFieldTags)

	if _, err := client.DeregisterTaskDefinition(ctx, &ecs.DeregisterTaskDefinitionInput{
		TaskDefinition: second.TaskDefinitionArn,
	}); err != nil {
		t.Fatal(err)
	}

	describe("3 by family after deregistering", family)
	describe("4 unknown", aws.String("no-such-family"))

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), got)
}
