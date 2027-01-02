//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/batch"
	"github.com/aws/aws-sdk-go-v2/service/batch/types"
	"github.com/sivchari/golden"
)

// createBatchPolicy creates a scheduling policy that is deleted after the test.
func createBatchPolicy(t *testing.T, client *batch.Client, input *batch.CreateSchedulingPolicyInput) *batch.CreateSchedulingPolicyOutput {
	t.Helper()

	out, err := client.CreateSchedulingPolicy(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedulingPolicy(context.Background(), &batch.DeleteSchedulingPolicyInput{Arn: out.Arn})
	})

	return out
}

// TestBatch_SchedulingPolicyLifecycle creates, describes, lists, updates and deletes scheduling policies.
func TestBatch_SchedulingPolicyLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)

	const fair, plain = "batch-policy-fair", "batch-policy-plain"

	input := &batch.CreateSchedulingPolicyInput{
		Name: aws.String(fair),
		FairsharePolicy: &types.FairsharePolicy{
			ComputeReservation: aws.Int32(0),
			ShareDecaySeconds:  aws.Int32(3600),
			ShareDistribution: []types.ShareAttributes{
				{ShareIdentifier: aws.String("A1*"), WeightFactor: aws.Float32(0.0001)},
				{ShareIdentifier: aws.String("B"), WeightFactor: aws.Float32(999.9999)},
			},
		},
		Tags: map[string]string{"team": "data"},
	}
	created := createBatchPolicy(t, client, input)
	plainCreated := createBatchPolicy(t, client, &batch.CreateSchedulingPolicyInput{Name: aws.String(plain)})
	_, duplicate := client.CreateSchedulingPolicy(ctx, input)

	describe := func(arns ...string) []types.SchedulingPolicyDetail {
		out, err := client.DescribeSchedulingPolicies(ctx, &batch.DescribeSchedulingPoliciesInput{Arns: arns})
		if err != nil {
			t.Fatal(err)
		}

		return out.SchedulingPolicies
	}

	missing := "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-missing"
	// A name is not an ARN.
	described := describe(aws.ToString(created.Arn), aws.ToString(plainCreated.Arn), missing, fair)

	// listed pages through every policy of the server and returns those of this test.
	listed := func() []string {
		var (
			own   = []string{}
			token *string
		)

		for {
			out, err := client.ListSchedulingPolicies(ctx, &batch.ListSchedulingPoliciesInput{MaxResults: aws.Int32(1), NextToken: token})
			if err != nil {
				t.Fatal(err)
			}

			if len(out.SchedulingPolicies) != 1 {
				t.Fatalf("a page of 1 has %d policies", len(out.SchedulingPolicies))
			}

			if arn := aws.ToString(out.SchedulingPolicies[0].Arn); strings.Contains(arn, "/batch-policy-") {
				own = append(own, arn)
			}

			if out.NextToken == nil || aws.ToString(out.NextToken) == aws.ToString(token) {
				return own
			}

			token = out.NextToken
		}
	}
	listedBoth := listed()

	update := func(arn *string, fairshare *types.FairsharePolicy) error {
		_, err := client.UpdateSchedulingPolicy(ctx, &batch.UpdateSchedulingPolicyInput{Arn: arn, FairsharePolicy: fairshare})

		return err
	}

	if err := update(created.Arn, &types.FairsharePolicy{ComputeReservation: aws.Int32(99), ShareDecaySeconds: aws.Int32(0)}); err != nil {
		t.Fatal(err)
	}

	// An update without details changes nothing.
	if err := update(created.Arn, nil); err != nil {
		t.Fatal(err)
	}

	updated := describe(aws.ToString(created.Arn), aws.ToString(plainCreated.Arn))

	environment := createBatchEnvironment(t, client, unmanagedBatchEnvironment("batch-policy-environment"))
	createBatchQueue(t, client, &batch.CreateJobQueueInput{
		JobQueueName:            aws.String("batch-policy-queue"),
		Priority:                aws.Int32(1),
		SchedulingPolicyArn:     created.Arn,
		ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{{ComputeEnvironment: environment.ComputeEnvironmentArn, Order: aws.Int32(1)}},
	})

	remove := func(arn *string) error {
		_, err := client.DeleteSchedulingPolicy(ctx, &batch.DeleteSchedulingPolicyInput{Arn: arn})

		return err
	}

	used := remove(created.Arn)

	if err := remove(plainCreated.Arn); err != nil {
		t.Fatal(err)
	}

	if err := deleteBatchQueue(ctx, client, aws.String("batch-policy-queue")); err != nil {
		t.Fatal(err)
	}

	if err := remove(created.Arn); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false), golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"created":      created,
		"described":    described,
		"listed":       listedBoth,
		"updated":      updated,
		"afterDelete":  describe(aws.ToString(created.Arn), aws.ToString(plainCreated.Arn)),
		"duplicate":    refusalFrom(t, duplicate),
		"used":         refusalFrom(t, used),
		"deleteAgain":  refusalFrom(t, remove(created.Arn)),
		"deleteByName": refusalFrom(t, remove(aws.String(fair))),
		"updateGone":   refusalFrom(t, update(created.Arn, &types.FairsharePolicy{})),
	})
}

// TestBatch_Tags tags, lists and untags every kind of resource that takes tags.
func TestBatch_Tags(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createBatchClient(t)

	environment := createBatchEnvironment(t, client, unmanagedBatchEnvironment("batch-tag-environment"))
	queue := createBatchQueue(t, client, &batch.CreateJobQueueInput{
		JobQueueName:            aws.String("batch-tag-queue"),
		Priority:                aws.Int32(1),
		ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{{ComputeEnvironment: environment.ComputeEnvironmentArn, Order: aws.Int32(1)}},
	})
	policy := createBatchPolicy(t, client, &batch.CreateSchedulingPolicyInput{Name: aws.String("batch-tag-policy")})
	name := uniqueName("batch-tag-definition")

	definition, err := client.RegisterJobDefinition(ctx, batchDefinition(name))
	if err != nil {
		t.Fatal(err)
	}

	job, err := client.SubmitJob(ctx, &batch.SubmitJobInput{
		JobName: aws.String("tagged"), JobDefinition: definition.JobDefinitionArn, JobQueue: queue.JobQueueArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	// described returns the tags the Describe operation of each resource answers.
	described := func() []map[string]string {
		environments := describeBatchEnvironments(t, client, aws.ToString(environment.ComputeEnvironmentArn))
		queues := describeBatchQueues(t, client, aws.ToString(queue.JobQueueArn))

		definitions, err := client.DescribeJobDefinitions(ctx, &batch.DescribeJobDefinitionsInput{
			JobDefinitions: []string{aws.ToString(definition.JobDefinitionArn)},
		})
		if err != nil {
			t.Fatal(err)
		}

		jobs, err := client.DescribeJobs(ctx, &batch.DescribeJobsInput{Jobs: []string{aws.ToString(job.JobId)}})
		if err != nil {
			t.Fatal(err)
		}

		policies, err := client.DescribeSchedulingPolicies(ctx, &batch.DescribeSchedulingPoliciesInput{
			Arns: []string{aws.ToString(policy.Arn)},
		})
		if err != nil {
			t.Fatal(err)
		}

		return []map[string]string{
			environments[0].Tags, queues[0].Tags, definitions.JobDefinitions[0].Tags, jobs.Jobs[0].Tags, policies.SchedulingPolicies[0].Tags,
		}
	}
	list := func(arn *string) map[string]string {
		out, err := client.ListTagsForResource(ctx, &batch.ListTagsForResourceInput{ResourceArn: arn})
		if err != nil {
			t.Fatal(err)
		}

		return out.Tags
	}
	tag := func(arn *string, tags map[string]string) error {
		_, err := client.TagResource(ctx, &batch.TagResourceInput{ResourceArn: arn, Tags: tags})

		return err
	}
	untag := func(arn *string, keys ...string) error {
		_, err := client.UntagResource(ctx, &batch.UntagResourceInput{ResourceArn: arn, TagKeys: keys})

		return err
	}

	arns := []*string{environment.ComputeEnvironmentArn, queue.JobQueueArn, definition.JobDefinitionArn, job.JobArn, policy.Arn}
	untagged, tagged, removed := []any{}, []any{}, []any{}

	for _, arn := range arns {
		untagged = append(untagged, list(arn))

		for _, tags := range []map[string]string{{"team": "data", "stage": "test"}, {"stage": "prod", "owner": ""}} {
			if err := tag(arn, tags); err != nil {
				t.Fatal(err)
			}
		}

		tagged = append(tagged, list(arn))
	}

	afterTag := described()

	for _, arn := range arns {
		if err := untag(arn, "team", "owner", "absent"); err != nil {
			t.Fatal(err)
		}

		removed = append(removed, list(arn))
	}

	missing := aws.String("arn:aws:batch:us-east-1:000000000000:job-queue/batch-tag-missing")
	otherService := aws.String("arn:aws:securitylake:us-east-1:000000000000:job-queue/batch-tag-queue")
	_, missingList := client.ListTagsForResource(ctx, &batch.ListTagsForResourceInput{ResourceArn: missing})
	_, byName := client.ListTagsForResource(ctx, &batch.ListTagsForResourceInput{ResourceArn: aws.String("batch-tag-queue")})

	// A resource holds 50 tags and no more; it has one already.
	many := map[string]string{}
	for i := range 49 {
		many["key-"+strings.Repeat("k", i)] = "v"
	}

	if err := tag(queue.JobQueueArn, many); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"untagged":     untagged,
		"tagged":       tagged,
		"afterTag":     afterTag,
		"removed":      removed,
		"afterUntag":   described()[2:],
		"missingList":  refusalFrom(t, missingList),
		"missingTag":   refusalFrom(t, tag(missing, map[string]string{"a": "b"})),
		"missingUntag": refusalFrom(t, untag(missing, "a")),
		"otherService": refusalFrom(t, tag(otherService, map[string]string{"a": "b"})),
		"byName":       refusalFrom(t, byName),
		"tooMany":      refusalFrom(t, tag(queue.JobQueueArn, map[string]string{"one-more": "v"})),
		"noTags":       refusalFrom(t, tag(queue.JobQueueArn, map[string]string{})),
		// Empty rather than nil, which the SDK refuses on its own.
		"noKeys": refusalFrom(t, untag(queue.JobQueueArn, []string{}...)),
	})
}
