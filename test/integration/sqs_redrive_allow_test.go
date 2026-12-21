//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/sivchari/golden"
)

// dlqPermissionFixture holds the ARNs of dead-letter queues carrying each
// RedriveAllowPolicy, and the name and ARN of the source queue they are judged against.
type dlqPermissionFixture struct {
	denyAll, byOtherQueue, bySourceQueue, allowAll string
	sourceName, sourceARN                          string
}

func newDLQPermissionFixture(t *testing.T, client *sqs.Client, prefix string) dlqPermissionFixture {
	t.Helper()

	f := dlqPermissionFixture{sourceName: prefix + "-source"}

	allowAllName := prefix + "-allow-all"
	f.allowAll = sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, allowAllName, map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"allowAll"}`}))

	arnPrefix := strings.TrimSuffix(f.allowAll, allowAllName)
	f.sourceARN = arnPrefix + f.sourceName

	f.denyAll = sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, prefix+"-deny-all", map[string]string{"RedriveAllowPolicy": `{"redrivePermission":"denyAll"}`}))
	f.byOtherQueue = sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, prefix+"-by-other", map[string]string{
		"RedriveAllowPolicy": `{"redrivePermission":"byQueue","sourceQueueArns":["` + arnPrefix + `unrelated-queue"]}`,
	}))
	f.bySourceQueue = sqsQueueARN(t, client, newSQSAttributeTestQueue(t, client, prefix+"-by-source", map[string]string{
		"RedriveAllowPolicy": `{"redrivePermission":"byQueue","sourceQueueArns":["` + f.sourceARN + `"]}`,
	}))

	return f
}

func redrivePolicyFor(target string) string {
	return `{"deadLetterTargetArn":"` + target + `","maxReceiveCount":3}`
}

func TestSQS_CreateQueue_RedriveAllowPolicyRefusals(t *testing.T) {
	client := newSQSClient(t)
	f := newDLQPermissionFixture(t, client, "test-allow-create")

	tests := []struct {
		name   string
		target string
	}{
		{name: "deny_all", target: f.denyAll},
		{name: "by_queue_without_source", target: f.byOtherQueue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{
				QueueName:  aws.String(f.sourceName),
				Attributes: map[string]string{"RedrivePolicy": redrivePolicyFor(tt.target)},
			})

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))
		})
	}

	// A target whose permission admits the source takes the policy. The source name is
	// reused, which also shows the refused creates above left no queue behind.
	for name, target := range map[string]string{"allow_all": f.allowAll, "by_queue_with_source": f.bySourceQueue} {
		t.Run(name, func(t *testing.T) {
			queueURL := newSQSAttributeTestQueue(t, client, f.sourceName, map[string]string{"RedrivePolicy": redrivePolicyFor(target)})
			if got := getSQSAttributes(t, client, queueURL, types.QueueAttributeNameRedrivePolicy).Attributes["RedrivePolicy"]; !strings.Contains(got, target) {
				t.Errorf("RedrivePolicy = %s, want one naming %s", got, target)
			}
		})
	}
}

func TestSQS_SetQueueAttributes_RedriveAllowPolicyRefusals(t *testing.T) {
	client := newSQSClient(t)
	f := newDLQPermissionFixture(t, client, "test-allow-set")
	sourceURL := newSQSAttributeTestQueue(t, client, f.sourceName, nil)

	tests := []struct {
		name   string
		target string
	}{
		{name: "deny_all", target: f.denyAll},
		{name: "by_queue_without_source", target: f.byOtherQueue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
				QueueUrl:   sourceURL,
				Attributes: map[string]string{"RedrivePolicy": redrivePolicyFor(tt.target)},
			})

			golden.New(t).Assert(t.Name(), sqsErrorFields(t, err))

			// A refused write stores nothing.
			if got := getSQSAttributes(t, client, sourceURL, types.QueueAttributeNameRedrivePolicy).Attributes["RedrivePolicy"]; got != "" {
				t.Errorf("a refused write left RedrivePolicy = %s", got)
			}
		})
	}

	for name, target := range map[string]string{"allow_all": f.allowAll, "by_queue_with_source": f.bySourceQueue} {
		t.Run(name, func(t *testing.T) {
			if _, err := client.SetQueueAttributes(t.Context(), &sqs.SetQueueAttributesInput{
				QueueUrl:   sourceURL,
				Attributes: map[string]string{"RedrivePolicy": redrivePolicyFor(target)},
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
