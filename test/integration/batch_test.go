//go:build integration

package integration

import (
	"context"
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

// createBatchEnvironment creates a compute environment that is deleted after the test.
func createBatchEnvironment(t *testing.T, client *batch.Client, input *batch.CreateComputeEnvironmentInput) *batch.CreateComputeEnvironmentOutput {
	t.Helper()

	out, err := client.CreateComputeEnvironment(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteComputeEnvironment(context.Background(), &batch.DeleteComputeEnvironmentInput{
			ComputeEnvironment: input.ComputeEnvironmentName,
		})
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
		_, _ = client.DeleteJobQueue(context.Background(), &batch.DeleteJobQueueInput{JobQueue: input.JobQueueName})
	})

	return out
}

func TestBatch_ComputeEnvironmentLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)

	const full, plain, other = "batch-ce-full", "batch-ce-plain", "batch-ce-other"

	created := createBatchEnvironment(t, client, &batch.CreateComputeEnvironmentInput{
		ComputeEnvironmentName: aws.String(full),
		Type:                   types.CETypeManaged,
		State:                  types.CEStateEnabled,
		ComputeResources: &types.ComputeResource{
			Type:             types.CRTypeEc2,
			MinvCpus:         aws.Int32(2),
			MaxvCpus:         aws.Int32(16),
			InstanceTypes:    []string{"optimal"},
			InstanceRole:     aws.String("ecsInstanceRole"),
			Subnets:          []string{"subnet-1", "subnet-2"},
			SecurityGroupIds: []string{"sg-1"},
			Tags:             map[string]string{"instance": "batch"},
		},
		EksConfiguration: &types.EksConfiguration{
			EksClusterArn:       aws.String("arn:aws:eks:us-east-1:000000000000:cluster/batch"),
			KubernetesNamespace: aws.String("jobs"),
		},
		ServiceRole: aws.String(batchServiceRole),
		Tags:        map[string]string{"team": "data"},
	})
	defaults := unmanagedBatchEnvironment(plain)
	createBatchEnvironment(t, client, defaults)
	createBatchEnvironment(t, client, unmanagedBatchEnvironment(other))

	describe := func(names ...string) []types.ComputeEnvironmentDetail {
		out, err := client.DescribeComputeEnvironments(ctx, &batch.DescribeComputeEnvironmentsInput{ComputeEnvironments: names})
		if err != nil {
			t.Fatal(err)
		}

		return out.ComputeEnvironments
	}

	described := describe(aws.ToString(created.ComputeEnvironmentArn), plain, "batch-ce-missing")
	for _, environment := range described {
		if aws.ToString(environment.Uuid) == "" {
			t.Errorf("%s has no uuid", aws.ToString(environment.ComputeEnvironmentName))
		}
	}

	_, duplicate := client.CreateComputeEnvironment(ctx, defaults)
	_, unnamed := client.CreateComputeEnvironment(ctx, unmanagedBatchEnvironment(""))

	if _, err := client.DeleteComputeEnvironment(ctx, &batch.DeleteComputeEnvironmentInput{
		ComputeEnvironment: created.ComputeEnvironmentArn,
	}); err != nil {
		t.Fatal(err)
	}

	_, missing := client.DeleteComputeEnvironment(ctx, &batch.DeleteComputeEnvironmentInput{
		ComputeEnvironment: aws.String(full),
	})

	golden.New(t, golden.WithIgnoreFields("Uuid", "ResultMetadata")).Assert(t.Name(), map[string]any{
		"created":     created,
		"described":   described,
		"afterDelete": describe(full),
		"duplicate":   refusalFrom(t, duplicate),
		"unnamed":     refusalFrom(t, unnamed),
		"missing":     refusalFrom(t, missing),
	})
}

func TestBatch_JobQueueLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)

	const full, plain, environment = "batch-jq-full", "batch-jq-plain", "batch-jq-environment"

	environmentARN := createBatchEnvironment(t, client, unmanagedBatchEnvironment(environment)).ComputeEnvironmentArn
	order := []types.ComputeEnvironmentOrder{{ComputeEnvironment: environmentARN, Order: aws.Int32(2)}}

	created := createBatchQueue(t, client, &batch.CreateJobQueueInput{
		JobQueueName:            aws.String(full),
		Priority:                aws.Int32(5),
		State:                   types.JQStateDisabled,
		ComputeEnvironmentOrder: order,
		SchedulingPolicyArn:     aws.String("arn:aws:batch:us-east-1:000000000000:scheduling-policy/fair"),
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
		Priority:                aws.Int32(1),
		ComputeEnvironmentOrder: order,
	}
	createBatchQueue(t, client, defaults)

	describe := func(names ...string) []types.JobQueueDetail {
		out, err := client.DescribeJobQueues(ctx, &batch.DescribeJobQueuesInput{JobQueues: names})
		if err != nil {
			t.Fatal(err)
		}

		return out.JobQueues
	}

	described := describe(aws.ToString(created.JobQueueArn), plain, "batch-jq-missing")
	filtered := describe(plain)

	_, duplicate := client.CreateJobQueue(ctx, defaults)
	_, unnamed := client.CreateJobQueue(ctx, &batch.CreateJobQueueInput{
		JobQueueName:            aws.String(""),
		Priority:                aws.Int32(1),
		ComputeEnvironmentOrder: order,
	})
	_, noEnvironment := client.CreateJobQueue(ctx, &batch.CreateJobQueueInput{
		JobQueueName: aws.String("batch-jq-empty"),
		Priority:     aws.Int32(1),
	})

	if _, err := client.DeleteJobQueue(ctx, &batch.DeleteJobQueueInput{JobQueue: created.JobQueueArn}); err != nil {
		t.Fatal(err)
	}

	_, missing := client.DeleteJobQueue(ctx, &batch.DeleteJobQueueInput{JobQueue: aws.String(full)})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"created":       created,
		"described":     described,
		"filtered":      filtered,
		"afterDelete":   describe(full),
		"duplicate":     refusalFrom(t, duplicate),
		"unnamed":       refusalFrom(t, unnamed),
		"noEnvironment": refusalFrom(t, noEnvironment),
		"missing":       refusalFrom(t, missing),
	})
}

// There is no way to read job definitions back, so the answers to
// RegisterJobDefinition are all that shows their revisions.
func TestBatch_JobDefinitionRevisions(t *testing.T) {
	t.Parallel()

	client := createBatchClient(t)
	// Definitions cannot be deregistered, so a fixed name would not start at revision 1 again.
	first, second := uniqueName("batch-jd"), uniqueName("batch-jd")
	names := strings.NewReplacer(first, "first", second, "second")

	register := func(name string) (*batch.RegisterJobDefinitionOutput, error) {
		return client.RegisterJobDefinition(t.Context(), batchDefinition(name))
	}

	var registered []any

	for _, name := range []string{first, first, second} {
		out, err := register(name)
		if err != nil {
			t.Fatal(err)
		}

		registered = append(registered, []any{
			names.Replace(aws.ToString(out.JobDefinitionName)),
			names.Replace(aws.ToString(out.JobDefinitionArn)),
			aws.ToInt32(out.Revision),
		})
	}

	_, unnamed := register("")

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"registered": registered,
		"unnamed":    refusalFrom(t, unnamed),
	})
}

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
