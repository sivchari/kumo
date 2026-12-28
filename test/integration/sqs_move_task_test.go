//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/sivchari/golden"
)

// TestSQS_MessageMoveTask_Redrive checks the redrive of a dead letter queue: a
// message that failed goes back to its queue.
func TestSQS_MessageMoveTask_Redrive(t *testing.T) {
	client := newSQSClient(t)
	// A receive hides the message for no time, so the next one finds it again.
	deadURL := newSQSAttributeTestQueue(t, client, "test-redrive-dead", map[string]string{"VisibilityTimeout": "0"})
	deadARN := aws.String(sqsQueueARN(t, client, deadURL))
	sourceURL := newSQSAttributeTestQueue(t, client, "test-redrive-source", map[string]string{
		"VisibilityTimeout": "0",
		"RedrivePolicy":     `{"deadLetterTargetArn":"` + *deadARN + `","maxReceiveCount":1}`,
	})

	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: sourceURL, MessageBody: aws.String("failed once")}); err != nil {
		t.Fatal(err)
	}

	receiveOne(t, client, sourceURL)

	if left := receiveOne(t, client, sourceURL).Messages; len(left) != 0 {
		t.Fatalf("received %d messages, want the message in the dead letter queue", len(left))
	}

	sources, err := client.ListDeadLetterSourceQueues(t.Context(), &sqs.ListDeadLetterSourceQueuesInput{QueueUrl: deadURL})
	if err != nil {
		t.Fatal(err)
	}

	if len(sources.QueueUrls) != 1 || sources.QueueUrls[0] != *sourceURL {
		t.Errorf("ListDeadLetterSourceQueues = %q, want only %s", sources.QueueUrls, *sourceURL)
	}

	// Someone looks at the failed message before redriving it.
	receiveOne(t, client, deadURL)

	if _, err := client.StartMessageMoveTask(t.Context(), &sqs.StartMessageMoveTaskInput{SourceArn: deadARN}); err != nil {
		t.Fatal(err)
	}

	tasks, err := client.ListMessageMoveTasks(t.Context(), &sqs.ListMessageMoveTasksInput{SourceArn: deadARN})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("StartedTimestamp", "SourceArn", "ResultMetadata")).Assert(t.Name(), tasks)

	redriven := receiveOne(t, client, sourceURL).Messages
	if len(redriven) != 1 || aws.ToString(redriven[0].Body) != "failed once" {
		t.Errorf("received %d messages after the redrive, want the one that failed", len(redriven))
	}
}

// TestSQS_MessageMoveTask_Cancel checks a task with a rate, which runs long
// enough to be cancelled, and the calls SQS refuses meanwhile.
func TestSQS_MessageMoveTask_Cancel(t *testing.T) {
	client := newSQSClient(t)
	deadURL := newSQSAttributeTestQueue(t, client, "test-move-cancel-dead", nil)
	deadARN := aws.String(sqsQueueARN(t, client, deadURL))
	sourceURL := newSQSAttributeTestQueue(t, client, "test-move-cancel-source", map[string]string{
		"RedrivePolicy": `{"deadLetterTargetArn":"` + *deadARN + `","maxReceiveCount":1}`,
	})
	sourceARN := aws.String(sqsQueueARN(t, client, sourceURL))

	if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{QueueUrl: deadURL, MessageBody: aws.String("waiting")}); err != nil {
		t.Fatal(err)
	}

	start := func(from *string) (*sqs.StartMessageMoveTaskOutput, error) {
		return client.StartMessageMoveTask(t.Context(), &sqs.StartMessageMoveTaskInput{
			SourceArn:                    from,
			DestinationArn:               sourceARN,
			MaxNumberOfMessagesPerSecond: aws.Int32(1),
		})
	}

	_, err := start(sourceARN)
	golden.New(t).Assert(t.Name()+"_not_a_dead_letter_queue", sqsErrorFields(t, err))

	task, err := start(deadARN)
	if err != nil {
		t.Fatal(err)
	}

	_, err = start(deadARN)
	golden.New(t).Assert(t.Name()+"_already_running", sqsErrorFields(t, err))

	cancelled, err := client.CancelMessageMoveTask(t.Context(), &sqs.CancelMessageMoveTaskInput{TaskHandle: task.TaskHandle})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_cancel", cancelled)

	_, err = client.CancelMessageMoveTask(t.Context(), &sqs.CancelMessageMoveTaskInput{TaskHandle: task.TaskHandle})
	golden.New(t).Assert(t.Name()+"_cancel_again", sqsErrorFields(t, err))

	listed, err := client.ListMessageMoveTasks(t.Context(), &sqs.ListMessageMoveTasksInput{SourceArn: deadARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Results) != 1 || aws.ToString(listed.Results[0].Status) != "CANCELLED" || listed.Results[0].TaskHandle != nil {
		t.Errorf("ListMessageMoveTasks = %+v, want the cancelled task without a handle", listed.Results)
	}

	if got := getSQSAttributes(t, client, deadURL, types.QueueAttributeNameApproximateNumberOfMessages).Attributes; got["ApproximateNumberOfMessages"] != "1" {
		t.Errorf("dead letter queue holds %v messages after the cancel, want 1", got)
	}
}
