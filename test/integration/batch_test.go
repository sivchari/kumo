//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/batch"
	"github.com/aws/aws-sdk-go-v2/service/batch/types"
	"github.com/sivchari/golden"
)

func createBatchClient(t *testing.T) *batch.Client {
	t.Helper()

	return batch.NewFromConfig(awsConfig(t), func(o *batch.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

const batchServiceRole = "arn:aws:iam::000000000000:role/batch"

// unmanagedBatchEnvironment returns the smallest request for a compute environment.
func unmanagedBatchEnvironment(name string) *batch.CreateComputeEnvironmentInput {
	return &batch.CreateComputeEnvironmentInput{
		ComputeEnvironmentName: aws.String(name),
		Type:                   types.CETypeUnmanaged,
		ServiceRole:            aws.String(batchServiceRole),
	}
}

// batchDefinition returns a container job definition named name.
func batchDefinition(name string) *batch.RegisterJobDefinitionInput {
	return &batch.RegisterJobDefinitionInput{
		JobDefinitionName: aws.String(name),
		Type:              types.JobDefinitionTypeContainer,
		ContainerProperties: &types.ContainerProperties{
			Image: aws.String("busybox"),
			ResourceRequirements: []types.ResourceRequirement{
				{Type: types.ResourceTypeVcpu, Value: aws.String("1")},
				{Type: types.ResourceTypeMemory, Value: aws.String("512")},
			},
		},
	}
}

// deleteBatchEnvironment disables a compute environment and deletes it, as AWS requires.
func deleteBatchEnvironment(ctx context.Context, client *batch.Client, name *string) error {
	if _, err := client.UpdateComputeEnvironment(ctx, &batch.UpdateComputeEnvironmentInput{
		ComputeEnvironment: name, State: types.CEStateDisabled,
	}); err != nil {
		return err
	}

	_, err := client.DeleteComputeEnvironment(ctx, &batch.DeleteComputeEnvironmentInput{ComputeEnvironment: name})

	return err
}

// deleteBatchQueue disables a job queue and deletes it, as AWS requires.
func deleteBatchQueue(ctx context.Context, client *batch.Client, name *string) error {
	if _, err := client.UpdateJobQueue(ctx, &batch.UpdateJobQueueInput{JobQueue: name, State: types.JQStateDisabled}); err != nil {
		return err
	}

	_, err := client.DeleteJobQueue(ctx, &batch.DeleteJobQueueInput{JobQueue: name})

	return err
}

// createBatchEnvironment creates a compute environment that is deleted after the test.
func createBatchEnvironment(t *testing.T, client *batch.Client, input *batch.CreateComputeEnvironmentInput) *batch.CreateComputeEnvironmentOutput {
	t.Helper()

	out, err := client.CreateComputeEnvironment(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = deleteBatchEnvironment(context.Background(), client, input.ComputeEnvironmentName)
	})

	return out
}

// createBatchQueue creates a job queue that is deleted after the test.
func createBatchQueue(t *testing.T, client *batch.Client, input *batch.CreateJobQueueInput) *batch.CreateJobQueueOutput {
	t.Helper()

	out, err := client.CreateJobQueue(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = deleteBatchQueue(context.Background(), client, input.JobQueueName)
	})

	return out
}

// describeBatchEnvironments returns the environments named, after checking their
// generated members and replacing them with a fixed value.
func describeBatchEnvironments(t *testing.T, client *batch.Client, names ...string) []types.ComputeEnvironmentDetail {
	t.Helper()

	out, err := client.DescribeComputeEnvironments(t.Context(), &batch.DescribeComputeEnvironmentsInput{ComputeEnvironments: names})
	if err != nil {
		t.Fatal(err)
	}

	for i := range out.ComputeEnvironments {
		environment := &out.ComputeEnvironments[i]
		name, id := aws.ToString(environment.ComputeEnvironmentName), aws.ToString(environment.Uuid)

		if id == "" {
			t.Errorf("%s has no uuid", name)
		}

		environment.Uuid = aws.String("generated")

		if environment.EcsClusterArn != nil {
			if want := "arn:aws:ecs:us-east-1:000000000000:cluster/" + name + "_Batch_" + id; *environment.EcsClusterArn != want {
				t.Errorf("ecsClusterArn = %s, want %s", *environment.EcsClusterArn, want)
			}

			environment.EcsClusterArn = aws.String("generated")
		}
	}

	return out.ComputeEnvironments
}

func describeBatchQueues(t *testing.T, client *batch.Client, names ...string) []types.JobQueueDetail {
	t.Helper()

	out, err := client.DescribeJobQueues(t.Context(), &batch.DescribeJobQueuesInput{JobQueues: names})
	if err != nil {
		t.Fatal(err)
	}

	return out.JobQueues
}

// TestBatch_ComputeEnvironmentLifecycle creates, describes, updates and deletes compute environments.
func TestBatch_ComputeEnvironmentLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)

	const full, plain, fargate = "batch-ce-full", "batch-ce-plain", "batch-ce-fargate"

	created := createBatchEnvironment(t, client, &batch.CreateComputeEnvironmentInput{
		ComputeEnvironmentName: aws.String(full),
		Type:                   types.CETypeManaged,
		State:                  types.CEStateEnabled,
		ComputeResources: &types.ComputeResource{
			Type:             types.CRTypeEc2,
			MinvCpus:         aws.Int32(0),
			MaxvCpus:         aws.Int32(16),
			DesiredvCpus:     aws.Int32(0),
			InstanceTypes:    []string{"optimal"},
			InstanceRole:     aws.String("ecsInstanceRole"),
			Ec2KeyPair:       aws.String("key"),
			ImageId:          aws.String("ami-1"),
			Subnets:          []string{"subnet-1", "subnet-2"},
			SecurityGroupIds: []string{"sg-1"},
			Tags:             map[string]string{"instance": "batch"},
			LaunchTemplate: &types.LaunchTemplateSpecification{
				LaunchTemplateName: aws.String("template"),
				UserdataType:       types.UserdataTypeEksNodeadm,
				Overrides: []types.LaunchTemplateSpecificationOverride{{
					LaunchTemplateName:  aws.String("override"),
					TargetInstanceTypes: []string{"m6i"},
				}},
			},
		},
		Context:     aws.String("context"),
		ServiceRole: aws.String(batchServiceRole),
		Tags:        map[string]string{"team": "data"},
	})
	unmanaged := unmanagedBatchEnvironment(plain)
	unmanaged.UnmanagedvCpus = aws.Int32(0)
	createBatchEnvironment(t, client, unmanaged)
	createBatchEnvironment(t, client, &batch.CreateComputeEnvironmentInput{
		ComputeEnvironmentName: aws.String(fargate),
		Type:                   types.CETypeManaged,
		State:                  types.CEStateDisabled,
		ComputeResources:       &types.ComputeResource{Type: types.CRTypeFargate, MaxvCpus: aws.Int32(4), Subnets: []string{"subnet-1"}},
		EksConfiguration: &types.EksConfiguration{
			EksClusterArn:       aws.String("arn:aws:eks:us-east-1:000000000000:cluster/batch"),
			KubernetesNamespace: aws.String("jobs"),
		},
	})

	// An ARN is told apart by its account and kind, not by its region.
	otherRegion := strings.Replace(aws.ToString(created.ComputeEnvironmentArn), "us-east-1", "eu-west-1", 1)
	described := describeBatchEnvironments(t, client, otherRegion, plain, fargate, "batch-ce-missing")

	_, duplicate := client.CreateComputeEnvironment(ctx, unmanaged)
	_, unnamed := client.CreateComputeEnvironment(ctx, unmanagedBatchEnvironment(""))

	update := func(input *batch.UpdateComputeEnvironmentInput) []types.ComputeEnvironmentDetail {
		if _, err := client.UpdateComputeEnvironment(ctx, input); err != nil {
			t.Fatal(err)
		}

		return describeBatchEnvironments(t, client, aws.ToString(input.ComputeEnvironment))
	}

	updated, err := client.UpdateComputeEnvironment(ctx, &batch.UpdateComputeEnvironmentInput{
		ComputeEnvironment: created.ComputeEnvironmentArn,
		State:              types.CEStateDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}

	disabled := describeBatchEnvironments(t, client, full)
	resources := update(&batch.UpdateComputeEnvironmentInput{
		ComputeEnvironment: aws.String(full),
		ServiceRole:        aws.String("arn:aws:iam::000000000000:role/other"),
		ComputeResources: &types.ComputeResourceUpdate{
			MaxvCpus:         aws.Int32(32),
			MinvCpus:         aws.Int32(2),
			Ec2KeyPair:       aws.String(""),
			SecurityGroupIds: []string{"sg-2"},
			LaunchTemplate:   &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("next"), Version: aws.String("2")},
		},
		UpdatePolicy: &types.UpdatePolicy{JobExecutionTimeoutMinutes: aws.Int64(60), TerminateJobsOnUpdate: aws.Bool(false)},
	})
	untemplated := update(&batch.UpdateComputeEnvironmentInput{
		ComputeEnvironment: aws.String(full),
		ComputeResources: &types.ComputeResourceUpdate{
			ImageId:        aws.String(""),
			LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("")},
		},
	})
	reserved := update(&batch.UpdateComputeEnvironmentInput{
		ComputeEnvironment: aws.String(plain),
		UnmanagedvCpus:     aws.Int32(8),
		Context:            aws.String("new"),
	})

	remove := func(name string) error {
		_, err := client.DeleteComputeEnvironment(ctx, &batch.DeleteComputeEnvironmentInput{ComputeEnvironment: aws.String(name)})

		return err
	}

	enabled := remove(plain)

	createBatchQueue(t, client, &batch.CreateJobQueueInput{
		JobQueueName:            aws.String("batch-ce-queue"),
		Priority:                aws.Int32(1),
		ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{{ComputeEnvironment: created.ComputeEnvironmentArn, Order: aws.Int32(1)}},
	})

	inQueue := remove(full)

	if err := deleteBatchQueue(ctx, client, aws.String("batch-ce-queue")); err != nil {
		t.Fatal(err)
	}

	if err := remove(aws.ToString(created.ComputeEnvironmentArn)); err != nil {
		t.Fatal(err)
	}

	_, missingUpdate := client.UpdateComputeEnvironment(ctx, &batch.UpdateComputeEnvironmentInput{
		ComputeEnvironment: aws.String(full), State: types.CEStateDisabled,
	})
	_, reservedManaged := client.UpdateComputeEnvironment(ctx, &batch.UpdateComputeEnvironmentInput{
		ComputeEnvironment: aws.String(fargate), UnmanagedvCpus: aws.Int32(8),
	})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"created":         created,
		"described":       described,
		"updated":         updated,
		"disabled":        disabled,
		"resources":       resources,
		"untemplated":     untemplated,
		"reserved":        reserved,
		"afterDelete":     describeBatchEnvironments(t, client, full),
		"duplicate":       refusalFrom(t, duplicate),
		"unnamed":         refusalFrom(t, unnamed),
		"deleteEnabled":   refusalFrom(t, enabled),
		"deleteInQueue":   refusalFrom(t, inQueue),
		"deleteMissing":   refusalFrom(t, remove(full)),
		"updateMissing":   refusalFrom(t, missingUpdate),
		"reservedManaged": refusalFrom(t, reservedManaged),
	})
}

// TestBatch_JobQueueLifecycle creates, describes, updates and deletes job queues.
func TestBatch_JobQueueLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)

	const full, plain = "batch-jq-full", "batch-jq-plain"

	const environment, fargate = "batch-jq-environment", "batch-jq-fargate"

	environmentARN := createBatchEnvironment(t, client, unmanagedBatchEnvironment(environment)).ComputeEnvironmentArn
	createBatchEnvironment(t, client, &batch.CreateComputeEnvironmentInput{
		ComputeEnvironmentName: aws.String(fargate),
		Type:                   types.CETypeManaged,
		ComputeResources:       &types.ComputeResource{Type: types.CRTypeFargateSpot, MaxvCpus: aws.Int32(4), Subnets: []string{"subnet-1"}},
	})

	order := []types.ComputeEnvironmentOrder{{ComputeEnvironment: environmentARN, Order: aws.Int32(2)}}
	fairPolicy := "arn:aws:batch:us-east-1:000000000000:scheduling-policy/fair"

	created := createBatchQueue(t, client, &batch.CreateJobQueueInput{
		JobQueueName:            aws.String(full),
		JobQueueType:            types.JobQueueTypeEks,
		Priority:                aws.Int32(5),
		State:                   types.JQStateDisabled,
		ComputeEnvironmentOrder: order,
		SchedulingPolicyArn:     aws.String(fairPolicy),
		JobStateTimeLimitActions: []types.JobStateTimeLimitAction{{
			Action:         types.JobStateTimeLimitActionsActionCancel,
			MaxTimeSeconds: aws.Int32(600),
			Reason:         aws.String("MISCONFIGURATION:JOB_RESOURCE_REQUIREMENT"),
			State:          types.JobStateTimeLimitActionsStateRunnable,
		}},
		Tags: map[string]string{"team": "data"},
	})
	defaults := &batch.CreateJobQueueInput{
		JobQueueName:            aws.String(plain),
		Priority:                aws.Int32(0),
		ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{{ComputeEnvironment: aws.String(environment), Order: aws.Int32(0)}},
	}
	createBatchQueue(t, client, defaults)

	described := describeBatchQueues(t, client, aws.ToString(created.JobQueueArn), plain, "batch-jq-missing")
	filtered := describeBatchQueues(t, client, plain)

	_, duplicate := client.CreateJobQueue(ctx, defaults)
	create := func(name string, order []types.ComputeEnvironmentOrder) error {
		_, err := client.CreateJobQueue(ctx, &batch.CreateJobQueueInput{
			JobQueueName: aws.String(name), Priority: aws.Int32(1), ComputeEnvironmentOrder: order,
		})

		return err
	}
	update := func(input batch.UpdateJobQueueInput) error {
		_, err := client.UpdateJobQueue(ctx, &input)

		return err
	}
	missingEnvironment := []types.ComputeEnvironmentOrder{{ComputeEnvironment: aws.String("batch-jq-nowhere"), Order: aws.Int32(1)}}

	updated, err := client.UpdateJobQueue(ctx, &batch.UpdateJobQueueInput{
		JobQueue: created.JobQueueArn,
		Priority: aws.Int32(0),
		State:    types.JQStateEnabled,
		ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{
			{ComputeEnvironment: environmentARN, Order: aws.Int32(2)},
			{ComputeEnvironment: aws.String(fargate), Order: aws.Int32(1)},
		},
		SchedulingPolicyArn: aws.String("arn:aws:batch:us-east-1:000000000000:scheduling-policy/other"),
		JobStateTimeLimitActions: []types.JobStateTimeLimitAction{{
			Action:         types.JobStateTimeLimitActionsActionTerminate,
			MaxTimeSeconds: aws.Int32(86400),
			Reason:         aws.String("stuck"),
			State:          types.JobStateTimeLimitActionsStateRunnable,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	afterUpdate := describeBatchQueues(t, client, full)

	addPolicy := update(batch.UpdateJobQueueInput{JobQueue: aws.String(plain), SchedulingPolicyArn: aws.String(fairPolicy)})
	removePolicy := update(batch.UpdateJobQueueInput{JobQueue: aws.String(full), SchedulingPolicyArn: aws.String("")})
	nowhere := update(batch.UpdateJobQueueInput{JobQueue: aws.String(full), ComputeEnvironmentOrder: missingEnvironment})
	// A refused update changes nothing.
	afterRefusals := describeBatchQueues(t, client, full)

	if err := update(batch.UpdateJobQueueInput{JobQueue: aws.String(full), ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{}}); err != nil {
		t.Fatal(err)
	}

	disassociated := describeBatchQueues(t, client, full)

	remove := func(id *string) error {
		_, err := client.DeleteJobQueue(ctx, &batch.DeleteJobQueueInput{JobQueue: id})

		return err
	}
	submit := func(queue *string) *string {
		out, err := client.SubmitJob(ctx, &batch.SubmitJobInput{JobName: aws.String("queued"), JobDefinition: aws.String("any"), JobQueue: queue})
		if err != nil {
			t.Fatal(err)
		}

		return out.JobId
	}

	enabled := remove(created.JobQueueArn)
	// One job names the queue and one its ARN; one has ended already and one is in the other queue.
	jobs := []*string{submit(aws.String(full)), submit(created.JobQueueArn), submit(aws.String(full)), submit(aws.String(plain))}

	if _, err := client.TerminateJob(ctx, &batch.TerminateJobInput{JobId: jobs[2], Reason: aws.String("ended before")}); err != nil {
		t.Fatal(err)
	}

	if err := deleteBatchQueue(ctx, client, created.JobQueueArn); err != nil {
		t.Fatal(err)
	}

	var orphans []any

	for _, id := range jobs {
		out, err := client.DescribeJobs(ctx, &batch.DescribeJobsInput{Jobs: []string{aws.ToString(id)}})
		if err != nil {
			t.Fatal(err)
		}

		job := out.Jobs[0]
		orphans = append(orphans, []any{job.Status, aws.ToString(job.StatusReason), aws.ToBool(job.IsTerminated), job.StoppedAt != nil})
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"created":       created,
		"described":     described,
		"filtered":      filtered,
		"updated":       updated,
		"afterUpdate":   afterUpdate,
		"afterRefusals": afterRefusals,
		"disassociated": disassociated,
		"afterDelete":   describeBatchQueues(t, client, full),
		"jobs":          orphans,
		"duplicate":     refusalFrom(t, duplicate),
		"unnamed":       refusalFrom(t, create("", order)),
		"noEnvironment": refusalFrom(t, create("batch-jq-empty", nil)),
		"createNowhere": refusalFrom(t, create("batch-jq-empty", missingEnvironment)),
		"addPolicy":     refusalFrom(t, addPolicy),
		"removePolicy":  refusalFrom(t, removePolicy),
		"updateNowhere": refusalFrom(t, nowhere),
		"updateMissing": refusalFrom(t, update(batch.UpdateJobQueueInput{JobQueue: aws.String(full), State: types.JQStateDisabled})),
		"deleteEnabled": refusalFrom(t, enabled),
		"deleteMissing": refusalFrom(t, remove(aws.String(full))),
		// The name is that of the queue, so that only the kind keeps it apart.
		"deleteOtherKind":  refusalFrom(t, remove(aws.String("arn:aws:batch:us-east-1:000000000000:compute-environment/"+plain))),
		"deleteOtherOwner": refusalFrom(t, remove(aws.String("arn:aws:batch:us-east-1:111111111111:job-queue/"+plain))),
		"deleteOtherSvc":   refusalFrom(t, remove(aws.String("arn:aws:ecs:us-east-1:000000000000:job-queue/"+plain))),
	})
}

// TestBatch_JobDefinitionLifecycle registers, describes and deregisters job definitions.
func TestBatch_JobDefinitionLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)
	// Definitions cannot be deleted, so a fixed name would not start at revision 1 again.
	first, other := uniqueName("batch-jd-first"), uniqueName("batch-jd-other")
	names := strings.NewReplacer(first, "first", other, "other")

	register := func(input *batch.RegisterJobDefinitionInput) []any {
		out, err := client.RegisterJobDefinition(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		return []any{
			names.Replace(aws.ToString(out.JobDefinitionName)),
			names.Replace(aws.ToString(out.JobDefinitionArn)),
			aws.ToInt32(out.Revision),
		}
	}
	describe := func(input batch.DescribeJobDefinitionsInput) ([]types.JobDefinition, *string) {
		out, err := client.DescribeJobDefinitions(ctx, &input)
		if err != nil {
			t.Fatal(err)
		}

		for i := range out.JobDefinitions {
			definition := &out.JobDefinitions[i]
			definition.JobDefinitionName = aws.String(names.Replace(aws.ToString(definition.JobDefinitionName)))
			definition.JobDefinitionArn = aws.String(names.Replace(aws.ToString(definition.JobDefinitionArn)))
		}

		return out.JobDefinitions, out.NextToken
	}

	full := batchDefinition(first)
	full.ContainerProperties.Command = []string{"echo", "Ref::input"}
	full.ContainerProperties.Environment = []types.KeyValuePair{{Name: aws.String("STAGE"), Value: aws.String("")}}
	full.ContainerProperties.LinuxParameters = &types.LinuxParameters{Swappiness: aws.Int32(0), MaxSwap: aws.Int32(0)}
	full.ContainerProperties.Privileged = aws.Bool(false)
	full.ContainerProperties.EphemeralStorage = &types.EphemeralStorage{SizeInGiB: aws.Int32(30)}
	full.ContainerProperties.EnableExecuteCommand = aws.Bool(true)
	full.ConsumableResourceProperties = &types.ConsumableResourceProperties{
		ConsumableResourceList: []types.ConsumableResourceRequirement{{ConsumableResource: aws.String("licence"), Quantity: aws.Int64(2)}},
	}
	full.Parameters = map[string]string{"input": "default"}
	full.PlatformCapabilities = []types.PlatformCapability{types.PlatformCapabilityFargate}
	full.PropagateTags = aws.Bool(true)
	full.RetryStrategy = &types.RetryStrategy{Attempts: aws.Int32(3)}
	full.Timeout = &types.JobTimeout{AttemptDurationSeconds: aws.Int32(120)}
	full.SchedulingPriority = aws.Int32(0)
	full.Tags = map[string]string{"team": "data"}

	var registered []any

	registered = append(registered, register(full))

	for range 10 {
		registered = append(registered, register(batchDefinition(first)))
	}

	registered = append(registered,
		register(&batch.RegisterJobDefinitionInput{
			JobDefinitionName: aws.String(other),
			Type:              types.JobDefinitionTypeMultinode,
			NodeProperties: &types.NodeProperties{
				MainNode:            aws.Int32(0),
				NumNodes:            aws.Int32(2),
				NodeRangeProperties: []types.NodeRangeProperty{{TargetNodes: aws.String("0:1")}},
			},
		}),
		register(&batch.RegisterJobDefinitionInput{
			JobDefinitionName: aws.String(other),
			Type:              types.JobDefinitionTypeContainer,
			EksProperties: &types.EksProperties{PodProperties: &types.EksPodProperties{
				HostNetwork: aws.Bool(false),
				Containers:  []types.EksContainer{{Image: aws.String("busybox")}},
			}},
		}),
		register(&batch.RegisterJobDefinitionInput{
			JobDefinitionName: aws.String(other),
			Type:              types.JobDefinitionTypeContainer,
			EcsProperties: &types.EcsProperties{TaskProperties: []types.EcsTaskProperties{{
				Containers: []types.TaskContainerProperties{{Image: aws.String("busybox"), Name: aws.String("main")}},
			}}},
		}),
	)

	byID, _ := describe(batch.DescribeJobDefinitionsInput{JobDefinitions: []string{first + ":1", first + ":99", first}})
	others, _ := describe(batch.DescribeJobDefinitionsInput{JobDefinitionName: aws.String(other)})

	deregister := func(id string) error {
		_, err := client.DeregisterJobDefinition(ctx, &batch.DeregisterJobDefinitionInput{JobDefinition: aws.String(id)})

		return err
	}

	arn := aws.ToString(byID[0].JobDefinitionArn)
	arn = strings.Replace(arn, "job-definition/first", "job-definition/"+first, 1)

	for _, id := range []string{arn, first + ":10", first + ":10"} {
		if err := deregister(id); err != nil {
			t.Fatalf("deregister %s: %v", id, err)
		}
	}

	revisions := func(definitions []types.JobDefinition) []string {
		listed := []string{}
		for i := range definitions {
			listed = append(listed, fmt.Sprintf("%s:%d %s", aws.ToString(definitions[i].JobDefinitionName),
				aws.ToInt32(definitions[i].Revision), aws.ToString(definitions[i].Status)))
		}

		return listed
	}

	active, _ := describe(batch.DescribeJobDefinitionsInput{JobDefinitionName: aws.String(first), Status: aws.String("ACTIVE")})
	inactive, _ := describe(batch.DescribeJobDefinitionsInput{JobDefinitionName: aws.String(first), Status: aws.String("INACTIVE")})

	// The latest revision comes first, by number rather than as text.
	page, token := describe(batch.DescribeJobDefinitionsInput{JobDefinitionName: aws.String(first), MaxResults: aws.Int32(2)})
	rest, _ := describe(batch.DescribeJobDefinitionsInput{JobDefinitionName: aws.String(first), MaxResults: aws.Int32(100), NextToken: token})

	_, otherFilter := client.DescribeJobDefinitions(ctx, &batch.DescribeJobDefinitionsInput{
		JobDefinitionName: aws.String(first), Status: aws.String("ACTIVE"), NextToken: token,
	})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"registered":         registered,
		"byID":               byID,
		"others":             others,
		"active":             revisions(active),
		"inactive":           revisions(inactive),
		"firstPage":          revisions(page),
		"restPages":          revisions(rest),
		"otherFilter":        refusalFrom(t, otherFilter),
		"deregisterMissing":  refusalFrom(t, deregister("batch-jd-nowhere:1")),
		"deregisterNameOnly": refusalFrom(t, deregister("batch-jd-nowhere")),
	})
}

// TestBatch_JobLifecycle submits, describes and terminates jobs.
func TestBatch_JobLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)

	environmentARN := createBatchEnvironment(t, client, unmanagedBatchEnvironment("batch-job-environment")).ComputeEnvironmentArn
	queueARN := createBatchQueue(t, client, &batch.CreateJobQueueInput{
		JobQueueName:            aws.String("batch-job-queue"),
		Priority:                aws.Int32(1),
		ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{{ComputeEnvironment: environmentARN, Order: aws.Int32(1)}},
		SchedulingPolicyArn:     aws.String("arn:aws:batch:us-east-1:000000000000:scheduling-policy/fair"),
	}).JobQueueArn

	definitionName := uniqueName("batch-job-definition")

	definition, err := client.RegisterJobDefinition(ctx, batchDefinition(definitionName))
	if err != nil {
		t.Fatal(err)
	}

	// normalized holds what changes from run to run.
	normalized := []string{definitionName, "definition"}
	submit := func(input batch.SubmitJobInput) *batch.SubmitJobOutput {
		input.JobDefinition, input.JobQueue = definition.JobDefinitionArn, queueARN

		out, err := client.SubmitJob(ctx, &input)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	before := time.Now().UnixMilli()
	first := submit(batch.SubmitJobInput{JobName: aws.String("ingest")})
	second := submit(batch.SubmitJobInput{
		JobName:                    aws.String("ingest"),
		DependsOn:                  []types.JobDependency{{JobId: first.JobId}},
		Parameters:                 map[string]string{"input": "s3://bucket/key"},
		PropagateTags:              aws.Bool(true),
		SchedulingPriorityOverride: aws.Int32(7),
		ShareIdentifier:            aws.String("share"),
		Tags:                       map[string]string{"team": "data"},
		Timeout:                    &types.JobTimeout{AttemptDurationSeconds: aws.Int32(120)},
		RetryStrategy: &types.RetryStrategy{
			Attempts:       aws.Int32(3),
			EvaluateOnExit: []types.EvaluateOnExit{{Action: types.RetryActionRetry, OnExitCode: aws.String("1*")}},
		},
	})
	// A job that is submitted but never asked for.
	submit(batch.SubmitJobInput{JobName: aws.String("unrelated")})

	normalized = append(normalized, aws.ToString(first.JobId), "job-1", aws.ToString(second.JobId), "job-2")
	replacer := strings.NewReplacer(normalized...)
	within := func(name string, millis *int64) {
		if at := aws.ToInt64(millis); at < before || at > time.Now().UnixMilli() {
			t.Errorf("%s = %d, want a time in milliseconds since %d", name, at, before)
		}
	}

	// describe returns the two jobs in the order they were submitted, without what changes from run to run.
	describe := func() []types.JobDetail {
		out, err := client.DescribeJobs(ctx, &batch.DescribeJobsInput{
			Jobs: []string{aws.ToString(second.JobId), "missing", aws.ToString(first.JobId)},
		})
		if err != nil {
			t.Fatal(err)
		}

		for i := range out.Jobs {
			job := &out.Jobs[i]
			// A time in range is recorded as 1, which keeps whether there is one.
			within("createdAt", job.CreatedAt)
			job.CreatedAt = aws.Int64(1)

			if job.StoppedAt != nil {
				within("stoppedAt", job.StoppedAt)
				job.StoppedAt = aws.Int64(1)
			}

			for _, field := range []*string{job.JobId, job.JobArn, job.JobDefinition} {
				if field != nil {
					*field = replacer.Replace(*field)
				}
			}

			for j := range job.DependsOn {
				job.DependsOn[j].JobId = aws.String(replacer.Replace(aws.ToString(job.DependsOn[j].JobId)))
			}
		}

		slices.SortFunc(out.Jobs, func(a, b types.JobDetail) int {
			return strings.Compare(aws.ToString(a.JobId), aws.ToString(b.JobId))
		})

		return out.Jobs
	}

	submitted := describe()

	terminate := func(id, reason string) error {
		_, err := client.TerminateJob(ctx, &batch.TerminateJobInput{JobId: aws.String(id), Reason: aws.String(reason)})

		return err
	}

	// The job that depends on the other one, so that the other one is not affected.
	if err := terminate(aws.ToString(second.JobId), "no longer needed"); err != nil {
		t.Fatal(err)
	}

	terminated := describe()

	_, emptyName := client.SubmitJob(ctx, &batch.SubmitJobInput{
		JobName: aws.String(""), JobDefinition: definition.JobDefinitionArn, JobQueue: queueARN,
	})
	_, emptyDefinition := client.SubmitJob(ctx, &batch.SubmitJobInput{
		JobName: aws.String("refused"), JobDefinition: aws.String(""), JobQueue: queueARN,
	})
	_, emptyQueue := client.SubmitJob(ctx, &batch.SubmitJobInput{
		JobName: aws.String("refused"), JobDefinition: definition.JobDefinitionArn, JobQueue: aws.String(""),
	})
	_, noJobs := client.DescribeJobs(ctx, &batch.DescribeJobsInput{Jobs: []string{}})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"answer": []any{
			aws.ToString(second.JobName),
			replacer.Replace(aws.ToString(second.JobArn)),
		},
		"submitted":        submitted,
		"terminated":       terminated,
		"emptyName":        refusalFrom(t, emptyName),
		"emptyDefinition":  refusalFrom(t, emptyDefinition),
		"emptyQueue":       refusalFrom(t, emptyQueue),
		"noJobs":           refusalFrom(t, noJobs),
		"missingTerminate": refusalFrom(t, terminate("missing", "test")),
		"noReason":         refusalFrom(t, terminate(aws.ToString(first.JobId), "")),
	})
}
