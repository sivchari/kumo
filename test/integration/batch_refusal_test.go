//go:build integration

package integration

import (
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/batch"
	"github.com/aws/aws-sdk-go-v2/service/batch/types"
	"github.com/sivchari/golden"
)

// TestBatch_ValueRanges sends values on both sides of the ranges the API
// reference states. What is accepted is recorded as such.
func TestBatch_ValueRanges(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)
	answers := map[string]any{}
	record := func(step string, err error) {
		if err == nil {
			answers[step] = "accepted"

			return
		}

		answers[step] = refusalFrom(t, err)
	}

	const name = "batch-range"

	environment := createBatchEnvironment(t, client, unmanagedBatchEnvironment(name+"-environment"))
	order := []types.ComputeEnvironmentOrder{{ComputeEnvironment: environment.ComputeEnvironmentArn, Order: aws.Int32(1)}}
	queue := createBatchQueue(t, client, &batch.CreateJobQueueInput{
		JobQueueName: aws.String(name + "-queue"), Priority: aws.Int32(1), ComputeEnvironmentOrder: order,
	})

	createEnvironment := func(step string, change func(*batch.CreateComputeEnvironmentInput)) {
		input := unmanagedBatchEnvironment(name + "-" + step)
		change(input)

		_, err := client.CreateComputeEnvironment(ctx, input)
		record(step, err)

		if err == nil {
			_ = deleteBatchEnvironment(ctx, client, input.ComputeEnvironmentName)
		}
	}
	managed := func(input *batch.CreateComputeEnvironmentInput) {
		input.Type = types.CETypeManaged
		input.ComputeResources = &types.ComputeResource{Type: types.CRTypeSpot, MaxvCpus: aws.Int32(1), Subnets: []string{"subnet-1"}}
	}

	createEnvironment("nameLongest", func(in *batch.CreateComputeEnvironmentInput) {
		in.ComputeEnvironmentName = aws.String(strings.Repeat("a", 128))
	})
	createEnvironment("nameTooLong", func(in *batch.CreateComputeEnvironmentInput) {
		in.ComputeEnvironmentName = aws.String(strings.Repeat("a", 129))
	})
	createEnvironment("nameWithSlash", func(in *batch.CreateComputeEnvironmentInput) {
		in.ComputeEnvironmentName = aws.String("bad/name")
	})
	createEnvironment("type", func(in *batch.CreateComputeEnvironmentInput) { in.Type = "NONSENSE" })
	createEnvironment("typeLowerCase", func(in *batch.CreateComputeEnvironmentInput) { in.Type = "unmanaged" })
	createEnvironment("state", func(in *batch.CreateComputeEnvironmentInput) { in.State = "MAYBE" })
	createEnvironment("managed", managed)
	createEnvironment("managedWithoutResources", func(in *batch.CreateComputeEnvironmentInput) { in.Type = types.CETypeManaged })
	createEnvironment("managedWithReservation", func(in *batch.CreateComputeEnvironmentInput) {
		managed(in)
		in.UnmanagedvCpus = aws.Int32(1)
	})
	createEnvironment("resourceType", func(in *batch.CreateComputeEnvironmentInput) {
		managed(in)
		in.ComputeResources.Type = "NONSENSE"
	})
	createEnvironment("unmanagedWithoutRole", func(in *batch.CreateComputeEnvironmentInput) { in.ServiceRole = nil })
	createEnvironment("tagKeyTooLong", func(in *batch.CreateComputeEnvironmentInput) {
		in.Tags = map[string]string{strings.Repeat("k", 129): "v"}
	})
	createEnvironment("tagValueTooLong", func(in *batch.CreateComputeEnvironmentInput) {
		in.Tags = map[string]string{"k": strings.Repeat("v", 257)}
	})
	createEnvironment("tagEmptyKey", func(in *batch.CreateComputeEnvironmentInput) { in.Tags = map[string]string{"": "v"} })
	createEnvironment("tagLongest", func(in *batch.CreateComputeEnvironmentInput) {
		in.Tags = map[string]string{strings.Repeat("k", 128): strings.Repeat("v", 256)}
	})

	updateEnvironment := func(step string, input batch.UpdateComputeEnvironmentInput) {
		input.ComputeEnvironment = environment.ComputeEnvironmentArn
		_, err := client.UpdateComputeEnvironment(ctx, &input)
		record(step, err)
	}
	updatePolicy := func(minutes int64) batch.UpdateComputeEnvironmentInput {
		return batch.UpdateComputeEnvironmentInput{UpdatePolicy: &types.UpdatePolicy{JobExecutionTimeoutMinutes: aws.Int64(minutes)}}
	}

	updateEnvironment("updateState", batch.UpdateComputeEnvironmentInput{State: "MAYBE"})
	updateEnvironment("updateResourceType", batch.UpdateComputeEnvironmentInput{
		ComputeResources: &types.ComputeResourceUpdate{Type: "NONSENSE"},
	})
	updateEnvironment("updateTimeoutShortest", updatePolicy(1))
	updateEnvironment("updateTimeoutTooShort", updatePolicy(0))
	updateEnvironment("updateTimeoutLongest", updatePolicy(7200))
	updateEnvironment("updateTimeoutTooLong", updatePolicy(7201))

	limit := func(seconds int32) []types.JobStateTimeLimitAction {
		return []types.JobStateTimeLimitAction{{
			Action:         types.JobStateTimeLimitActionsActionCancel,
			MaxTimeSeconds: aws.Int32(seconds),
			Reason:         aws.String("stuck"),
			State:          types.JobStateTimeLimitActionsStateRunnable,
		}}
	}
	createQueue := func(step string, change func(*batch.CreateJobQueueInput)) {
		input := &batch.CreateJobQueueInput{
			JobQueueName: aws.String(name + "-" + step), Priority: aws.Int32(1), ComputeEnvironmentOrder: order,
		}
		change(input)

		_, err := client.CreateJobQueue(ctx, input)
		record(step, err)

		if err == nil {
			_ = deleteBatchQueue(ctx, client, input.JobQueueName)
		}
	}

	createQueue("queueName", func(in *batch.CreateJobQueueInput) { in.JobQueueName = aws.String("bad name") })
	createQueue("queueState", func(in *batch.CreateJobQueueInput) { in.State = "MAYBE" })
	createQueue("threeEnvironments", func(in *batch.CreateJobQueueInput) {
		in.ComputeEnvironmentOrder = []types.ComputeEnvironmentOrder{order[0], order[0], order[0]}
	})
	createQueue("fourEnvironments", func(in *batch.CreateJobQueueInput) {
		in.ComputeEnvironmentOrder = []types.ComputeEnvironmentOrder{order[0], order[0], order[0], order[0]}
	})
	createQueue("limitWithoutReason", func(in *batch.CreateJobQueueInput) {
		in.JobStateTimeLimitActions = limit(600)
		// Empty rather than nil, which the SDK refuses on its own.
		in.JobStateTimeLimitActions[0].Reason = aws.String("")
	})
	createQueue("limitTooShort", func(in *batch.CreateJobQueueInput) { in.JobStateTimeLimitActions = limit(599) })
	createQueue("limitTooLong", func(in *batch.CreateJobQueueInput) { in.JobStateTimeLimitActions = limit(86401) })
	createQueue("limitAction", func(in *batch.CreateJobQueueInput) {
		in.JobStateTimeLimitActions = limit(600)
		in.JobStateTimeLimitActions[0].Action = "NONSENSE"
	})
	createQueue("limitState", func(in *batch.CreateJobQueueInput) {
		in.JobStateTimeLimitActions = limit(600)
		in.JobStateTimeLimitActions[0].State = "RUNNING"
	})

	updateQueue := func(step string, input batch.UpdateJobQueueInput) {
		input.JobQueue = queue.JobQueueArn
		_, err := client.UpdateJobQueue(ctx, &input)
		record(step, err)
	}

	updateQueue("updateQueueState", batch.UpdateJobQueueInput{State: "MAYBE"})
	updateQueue("updateLimit", batch.UpdateJobQueueInput{JobStateTimeLimitActions: limit(599)})
	updateQueue("updateFourEnvironments", batch.UpdateJobQueueInput{
		ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{order[0], order[0], order[0], order[0]},
	})

	// Definitions cannot be deleted, so the names differ from run to run and only the answers are recorded.
	definitionName := uniqueName(name + "-definition")
	register := func(step string, change func(*batch.RegisterJobDefinitionInput)) {
		input := batchDefinition(definitionName)
		change(input)

		_, err := client.RegisterJobDefinition(ctx, input)
		record(step, err)
	}
	attempts := func(n int32, conditions int) *types.RetryStrategy {
		retry := &types.RetryStrategy{Attempts: aws.Int32(n)}
		for i := range conditions {
			retry.EvaluateOnExit = append(retry.EvaluateOnExit,
				types.EvaluateOnExit{Action: types.RetryActionExit, OnExitCode: aws.String(strconv.Itoa(i))})
		}

		return retry
	}

	register("definitionName", func(in *batch.RegisterJobDefinitionInput) { in.JobDefinitionName = aws.String("a.b") })
	register("definitionType", func(in *batch.RegisterJobDefinitionInput) { in.Type = "NONSENSE" })
	register("noProperties", func(in *batch.RegisterJobDefinitionInput) { in.ContainerProperties = nil })
	register("multinodeWithoutNodes", func(in *batch.RegisterJobDefinitionInput) { in.Type = types.JobDefinitionTypeMultinode })
	register("platform", func(in *batch.RegisterJobDefinitionInput) {
		in.PlatformCapabilities = []types.PlatformCapability{"NONSENSE"}
	})
	register("priorityHighest", func(in *batch.RegisterJobDefinitionInput) { in.SchedulingPriority = aws.Int32(9999) })
	register("priorityTooHigh", func(in *batch.RegisterJobDefinitionInput) { in.SchedulingPriority = aws.Int32(10000) })
	register("priorityNegative", func(in *batch.RegisterJobDefinitionInput) { in.SchedulingPriority = aws.Int32(-1) })
	register("attemptsLeast", func(in *batch.RegisterJobDefinitionInput) { in.RetryStrategy = attempts(1, 0) })
	register("attemptsMost", func(in *batch.RegisterJobDefinitionInput) { in.RetryStrategy = attempts(10, 10) })
	register("attemptsNone", func(in *batch.RegisterJobDefinitionInput) { in.RetryStrategy = attempts(0, 0) })
	register("attemptsTooMany", func(in *batch.RegisterJobDefinitionInput) { in.RetryStrategy = attempts(11, 0) })
	register("conditionsTooMany", func(in *batch.RegisterJobDefinitionInput) { in.RetryStrategy = attempts(2, 11) })
	register("conditionsWithoutAttempts", func(in *batch.RegisterJobDefinitionInput) {
		in.RetryStrategy = attempts(2, 1)
		in.RetryStrategy.Attempts = nil
	})
	register("timeoutShortest", func(in *batch.RegisterJobDefinitionInput) {
		in.Timeout = &types.JobTimeout{AttemptDurationSeconds: aws.Int32(60)}
	})
	register("timeoutTooShort", func(in *batch.RegisterJobDefinitionInput) {
		in.Timeout = &types.JobTimeout{AttemptDurationSeconds: aws.Int32(59)}
	})
	register("definitionTags", func(in *batch.RegisterJobDefinitionInput) { in.Tags = map[string]string{"": "v"} })

	submit := func(step string, change func(*batch.SubmitJobInput)) {
		input := &batch.SubmitJobInput{JobName: aws.String(name), JobDefinition: aws.String("any"), JobQueue: queue.JobQueueArn}
		change(input)

		_, err := client.SubmitJob(ctx, input)
		record(step, err)
	}
	dependencies := func(n int) []types.JobDependency {
		depends := make([]types.JobDependency, n)
		for i := range depends {
			depends[i].JobId = aws.String(strconv.Itoa(i))
		}

		return depends
	}
	array := func(size int32) func(*batch.SubmitJobInput) {
		return func(in *batch.SubmitJobInput) { in.ArrayProperties = &types.ArrayProperties{Size: aws.Int32(size)} }
	}

	submit("jobNameStartsWithHyphen", func(in *batch.SubmitJobInput) { in.JobName = aws.String("-job") })
	submit("jobNameLongest", func(in *batch.SubmitJobInput) { in.JobName = aws.String(strings.Repeat("j", 128)) })
	submit("jobNameTooLong", func(in *batch.SubmitJobInput) { in.JobName = aws.String(strings.Repeat("j", 129)) })
	submit("dependenciesMost", func(in *batch.SubmitJobInput) { in.DependsOn = dependencies(20) })
	submit("dependenciesTooMany", func(in *batch.SubmitJobInput) { in.DependsOn = dependencies(21) })
	submit("arraySmallest", array(2))
	submit("arrayTooSmall", array(1))
	submit("arrayLargest", array(10000))
	submit("arrayTooLarge", array(10001))
	submit("jobPriority", func(in *batch.SubmitJobInput) { in.SchedulingPriorityOverride = aws.Int32(10000) })
	submit("jobAttempts", func(in *batch.SubmitJobInput) { in.RetryStrategy = attempts(11, 0) })
	submit("jobTimeout", func(in *batch.SubmitJobInput) {
		in.Timeout = &types.JobTimeout{AttemptDurationSeconds: aws.Int32(59)}
	})
	submit("jobTags", func(in *batch.SubmitJobInput) { in.Tags = map[string]string{"": "v"} })

	terminate := func(step string, length int) {
		_, err := client.TerminateJob(ctx, &batch.TerminateJobInput{
			JobId: aws.String("batch-range-missing"), Reason: aws.String(strings.Repeat("r", length)),
		})
		record(step, err)
	}

	terminate("reasonLongest", 1024)
	terminate("reasonTooLong", 1025)

	ids := func(n int) []string {
		listed := make([]string, n)
		for i := range listed {
			listed[i] = strconv.Itoa(i)
		}

		return listed
	}

	for _, n := range []int{100, 101} {
		suffix := strconv.Itoa(n)
		_, err := client.DescribeJobs(ctx, &batch.DescribeJobsInput{Jobs: ids(n)})
		record("jobs"+suffix, err)
		_, err = client.DescribeComputeEnvironments(ctx, &batch.DescribeComputeEnvironmentsInput{ComputeEnvironments: ids(n)})
		record("environments"+suffix, err)
		_, err = client.DescribeJobQueues(ctx, &batch.DescribeJobQueuesInput{JobQueues: ids(n)})
		record("queues"+suffix, err)
		_, err = client.DescribeJobDefinitions(ctx, &batch.DescribeJobDefinitionsInput{JobDefinitions: ids(n)})
		record("definitions"+suffix, err)
		_, err = client.DescribeSchedulingPolicies(ctx, &batch.DescribeSchedulingPoliciesInput{Arns: ids(n)})
		record("policies"+suffix, err)
	}

	_, err := client.DescribeSchedulingPolicies(ctx, &batch.DescribeSchedulingPoliciesInput{Arns: []string{}})
	record("noPolicies", err)
	_, err = client.ListSchedulingPolicies(ctx, &batch.ListSchedulingPoliciesInput{MaxResults: aws.Int32(101)})
	record("listTooMany", err)

	share := func(identifier string, weight float32) *types.FairsharePolicy {
		return &types.FairsharePolicy{ShareDistribution: []types.ShareAttributes{
			{ShareIdentifier: aws.String(identifier), WeightFactor: aws.Float32(weight)},
		}}
	}
	createPolicy := func(step string, fairshare *types.FairsharePolicy) {
		out, err := client.CreateSchedulingPolicy(ctx, &batch.CreateSchedulingPolicyInput{
			Name: aws.String(name + "-" + step), FairsharePolicy: fairshare,
		})
		record(step, err)

		if err == nil {
			_, _ = client.DeleteSchedulingPolicy(ctx, &batch.DeleteSchedulingPolicyInput{Arn: out.Arn})
		}
	}
	reservation := func(value int32) *types.FairsharePolicy {
		return &types.FairsharePolicy{ComputeReservation: aws.Int32(value)}
	}
	decay := func(value int32) *types.FairsharePolicy {
		return &types.FairsharePolicy{ShareDecaySeconds: aws.Int32(value)}
	}

	createPolicy("reservationTooLow", reservation(-1))
	createPolicy("reservationTooHigh", reservation(100))
	createPolicy("decayLongest", decay(604800))
	createPolicy("decayTooLong", decay(604801))
	createPolicy("shareIdentifierLongest", share(strings.Repeat("s", 255)+"*", 1))
	createPolicy("shareIdentifier", share("a-b", 1))
	createPolicy("weightTooLow", share("a", 0.00001))
	createPolicy("weightTooHigh", share("a", 1000))

	_, err = client.UntagResource(ctx, &batch.UntagResourceInput{
		ResourceArn: queue.JobQueueArn, TagKeys: []string{strings.Repeat("k", 129)},
	})
	record("untagKeyTooLong", err)

	golden.New(t).Assert(t.Name(), answers)
}
