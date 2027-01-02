//go:build integration

package integration

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

var ecsEventIDs = regexp.MustCompile(`(task|ecs-svc/)( ?)[0-9a-f-]{8,}`)

// A service reports how its deployments went: the rollout state and events, and
// the history that ListServiceDeployments and DescribeServiceDeployments give,
// which Terraform waits on.
func TestECS_ServiceDeployments(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String(uniqueECSName("deployments"))
	createECSCluster(t, client, *cluster)
	definition := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String("deployments")}).TaskDefinitionArn
	input := &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: definition, DesiredCount: aws.Int32(2),
	}
	got := map[string]any{}

	created, err := client.CreateService(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	state := func(step string, service *types.Service) {
		events := []string{}
		for _, event := range service.Events {
			events = append(events, ecsEventIDs.ReplaceAllString(aws.ToString(event.Message), "$1$2*"))
		}

		got[step] = map[string]any{
			"controller": service.DeploymentController.Type,
			"rollout":    service.Deployments[0].RolloutState,
			"events":     events,
		}
	}
	describe := func(step string) types.Service {
		t.Helper()

		out, err := client.DescribeServices(ctx, &ecs.DescribeServicesInput{Cluster: cluster, Services: []string{"web"}})
		if err != nil {
			t.Fatal(err)
		}

		state(step, &out.Services[0])

		return out.Services[0]
	}
	list := func(in ecs.ListServiceDeploymentsInput) *ecs.ListServiceDeploymentsOutput {
		t.Helper()

		in.Cluster, in.Service = cluster, aws.String("web")

		out, err := client.ListServiceDeployments(ctx, &in)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	update := func(in ecs.UpdateServiceInput) {
		t.Helper()

		in.Cluster, in.Service = cluster, aws.String("web")
		if _, err := client.UpdateService(ctx, &in); err != nil {
			t.Fatal(err)
		}
	}

	state("1 create response", created.Service)
	describe("2 created")
	update(ecs.UpdateServiceInput{DesiredCount: aws.Int32(1)})
	describe("3 scaled in")

	update(ecs.UpdateServiceInput{ForceNewDeployment: true})

	service := describe("4 redeployed")
	history := list(ecs.ListServiceDeploymentsInput{}).ServiceDeployments

	arns := []string{}
	for _, deployment := range history {
		arns = append(arns, aws.ToString(deployment.ServiceDeploymentArn))
	}

	described, err := client.DescribeServiceDeployments(ctx, &ecs.DescribeServiceDeploymentsInput{
		ServiceDeploymentArns: append(arns, arns[0]+"-none"),
	})
	if err != nil {
		t.Fatal(err)
	}

	countCreated := func(between types.CreatedAt) int {
		t.Helper()

		return len(list(ecs.ListServiceDeploymentsInput{CreatedAt: &between}).ServiceDeployments)
	}
	hourAgo, hourAhead := aws.Time(time.Now().Add(-time.Hour)), aws.Time(time.Now().Add(time.Hour))

	newest, oldest := described.ServiceDeployments[0], described.ServiceDeployments[1]
	_, revision, _ := strings.Cut(aws.ToString(service.Deployments[0].Id), "/")
	got["5 history"] = map[string]any{
		"statuses": []types.ServiceDeploymentStatus{history[0].Status, history[1].Status},
		"newest first, targeting the primary deployment": strings.HasSuffix(
			aws.ToString(history[0].TargetServiceRevisionArn), "/web/"+revision),
		"sourced from the one before": len(newest.SourceServiceRevisions) == 1 &&
			aws.ToString(newest.SourceServiceRevisions[0].Arn) == aws.ToString(oldest.TargetServiceRevision.Arn),
		"failures":               len(described.Failures),
		"created within an hour": countCreated(types.CreatedAt{After: hourAgo, Before: hourAhead}),
		"created after an hour":  countCreated(types.CreatedAt{After: hourAhead}),
		"created an hour ago":    countCreated(types.CreatedAt{Before: hourAgo}),
		"stopped ones": len(list(ecs.ListServiceDeploymentsInput{
			Status: []types.ServiceDeploymentStatus{types.ServiceDeploymentStatusStopped},
		}).ServiceDeployments),
	}

	first := list(ecs.ListServiceDeploymentsInput{MaxResults: aws.Int32(1)})
	second := list(ecs.ListServiceDeploymentsInput{MaxResults: aws.Int32(1), NextToken: first.NextToken})
	got["6 pages"] = []bool{
		aws.ToString(first.ServiceDeployments[0].ServiceDeploymentArn) == arns[0],
		aws.ToString(second.ServiceDeployments[0].ServiceDeploymentArn) == arns[1],
		second.NextToken == nil,
	}

	if _, err := client.DeleteService(ctx, &ecs.DeleteServiceInput{
		Cluster: cluster, Service: aws.String("web"), Force: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.CreateService(ctx, input); err != nil {
		t.Fatal(err)
	}

	got["7 history of the next service of the name"] = len(list(ecs.ListServiceDeploymentsInput{}).ServiceDeployments)

	_, err = client.ListServiceDeployments(ctx, &ecs.ListServiceDeploymentsInput{
		Cluster: cluster, Service: aws.String("none"),
	})
	got["8 unknown service"] = ecsCodeOf(t, err)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}
