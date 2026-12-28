//go:build integration

package integration

import (
	"strconv"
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

	// At one message a second these keep the task running well past the calls
	// below.
	sendSQSBodies(t, client, deadURL, 10)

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

	_, err = client.CancelMessageMoveTask(t.Context(), &sqs.CancelMessageMoveTaskInput{TaskHandle: task.TaskHandle})
	golden.New(t).Assert(t.Name()+"_cancel_again", sqsErrorFields(t, err))

	listed, err := client.ListMessageMoveTasks(t.Context(), &sqs.ListMessageMoveTasksInput{SourceArn: deadARN})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Results) != 1 || aws.ToString(listed.Results[0].Status) != "CANCELLED" || listed.Results[0].TaskHandle != nil {
		t.Errorf("ListMessageMoveTasks = %+v, want the cancelled task without a handle", listed.Results)
	}

	// How many moved before the cancel depends on how long the calls took.
	want := strconv.FormatInt(10-cancelled.ApproximateNumberOfMessagesMoved, 10)
	if got := getSQSAttributes(t, client, deadURL, types.QueueAttributeNameApproximateNumberOfMessages).Attributes; got["ApproximateNumberOfMessages"] != want {
		t.Errorf("dead letter queue holds %v messages after the cancel, want %s", got, want)
	}
}

// sendSQSBodies sends count messages to the queue in one batch.
func sendSQSBodies(t *testing.T, client *sqs.Client, queueURL *string, count int) {
	t.Helper()

	entries := make([]types.SendMessageBatchRequestEntry, count)
	for i := range entries {
		id := strconv.Itoa(i)
		entries[i] = types.SendMessageBatchRequestEntry{Id: aws.String(id), MessageBody: aws.String(id)}
	}

	if _, err := client.SendMessageBatch(t.Context(), &sqs.SendMessageBatchInput{QueueUrl: queueURL, Entries: entries}); err != nil {
		t.Fatal(err)
	}
}

// TestSQS_MessageMoveTask_FIFOGroupInOrder checks that a redrive does not move
// the rest of a message group past a message of it that is in flight.
func TestSQS_MessageMoveTask_FIFOGroupInOrder(t *testing.T) {
	client := newSQSClient(t)
	fifo := map[string]string{"FifoQueue": "true", "ContentBasedDeduplication": "true"}
	deadURL := newSQSAttributeTestQueue(t, client, "test-move-order-dead.fifo", fifo)
	deadARN := aws.String(sqsQueueARN(t, client, deadURL))
	sourceURL := newSQSAttributeTestQueue(t, client, "test-move-order-source.fifo", map[string]string{
		"FifoQueue":     "true",
		"RedrivePolicy": `{"deadLetterTargetArn":"` + *deadARN + `","maxReceiveCount":1}`,
	})

	for _, body := range []string{"m0", "m1", "m2", "m3"} {
		if _, err := client.SendMessage(t.Context(), &sqs.SendMessageInput{
			QueueUrl: deadURL, MessageBody: aws.String(body), MessageGroupId: aws.String("group"),
		}); err != nil {
			t.Fatal(err)
		}
	}

	head, err := client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: deadURL, VisibilityTimeout: 600})
	if err != nil {
		t.Fatal(err)
	}

	if len(head.Messages) != 1 {
		t.Fatalf("received %d messages, want the head of the group", len(head.Messages))
	}

	if _, err := client.StartMessageMoveTask(t.Context(), &sqs.StartMessageMoveTaskInput{
		SourceArn:      deadARN,
		DestinationArn: aws.String(sqsQueueARN(t, client, sourceURL)),
	}); err != nil {
		t.Fatal(err)
	}

	if moved := receiveOne(t, client, sourceURL).Messages; len(moved) != 0 {
		t.Errorf("%q overtook the message in flight", aws.ToString(moved[0].Body))
	}
}

// TestSQS_MessageMoveTask_QueueDeleted checks that a task ends with its queue,
// and does not go on with a queue created under the same name.
func TestSQS_MessageMoveTask_QueueDeleted(t *testing.T) {
	client := newSQSClient(t)
	deadURL := newSQSAttributeTestQueue(t, client, "test-move-deleted-dead", nil)
	deadARN := aws.String(sqsQueueARN(t, client, deadURL))
	newSQSAttributeTestQueue(t, client, "test-move-deleted-source", map[string]string{
		"RedrivePolicy": `{"deadLetterTargetArn":"` + *deadARN + `","maxReceiveCount":1}`,
	})
	targetURL := newSQSAttributeTestQueue(t, client, "test-move-deleted-target", nil)
	targetARN := aws.String(sqsQueueARN(t, client, targetURL))

	sendSQSBodies(t, client, deadURL, 10)

	start := func() {
		t.Helper()

		if _, err := client.StartMessageMoveTask(t.Context(), &sqs.StartMessageMoveTaskInput{
			SourceArn: deadARN, DestinationArn: targetARN, MaxNumberOfMessagesPerSecond: aws.Int32(1),
		}); err != nil {
			t.Fatal(err)
		}
	}

	latest := func() []types.ListMessageMoveTasksResultEntry {
		t.Helper()

		output, err := client.ListMessageMoveTasks(t.Context(), &sqs.ListMessageMoveTasksInput{SourceArn: deadARN})
		if err != nil {
			t.Fatal(err)
		}

		return output.Results
	}

	start()

	if _, err := client.DeleteQueue(t.Context(), &sqs.DeleteQueueInput{QueueUrl: deadURL}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String("test-move-deleted-dead")}); err != nil {
		t.Fatal(err)
	}

	if got := latest(); len(got) != 0 {
		t.Errorf("tasks of the recreated queue = %+v, want none", got)
	}

	sendSQSBodies(t, client, deadURL, 10)
	start()

	if _, err := client.DeleteQueue(t.Context(), &sqs.DeleteQueueInput{QueueUrl: targetURL}); err != nil {
		t.Fatal(err)
	}

	if got := latest(); len(got) != 1 || aws.ToString(got[0].Status) != "FAILED" {
		t.Errorf("tasks after the destination was deleted = %+v, want one that failed", got)
	}
}
