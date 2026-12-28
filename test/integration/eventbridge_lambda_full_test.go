//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// A function that takes no more events throttles EventBridge, which moves the
// event to the dead-letter queue of the target once its retries are used up.
func TestEventBridge_LambdaTargetRefusesEvent(t *testing.T) {
	// More than kumo queues for one function.
	const tooMany = 2000

	release := make(chan struct{})
	arrived := make(chan struct{}, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}

		<-release
	}))
	t.Cleanup(endpoint.Close)

	ctx := t.Context()
	suffix := uniqueSuffix()
	name := "busy-" + suffix
	createLambdaWithEndpoint(t, name, endpoint.URL)
	t.Cleanup(func() { close(release) })

	functions := newLambdaClient(t)

	invoke := func() error {
		_, err := functions.Invoke(ctx, &lambda.InvokeInput{
			FunctionName:   aws.String(name),
			InvocationType: lambdatypes.InvocationTypeEvent,
		}, func(o *lambda.Options) { o.RetryMaxAttempts = 1 })

		return err
	}

	// The first event is with the endpoint before the queue is filled, so that
	// none leaves the queue once it is full.
	if err := invoke(); err != nil {
		t.Fatal(err)
	}

	<-arrived

	var refused *lambdatypes.TooManyRequestsException

	for i := 0; i < tooMany && refused == nil; i++ {
		if err := invoke(); err != nil && !errors.As(err, &refused) {
			t.Fatal(err)
		}
	}

	if refused == nil {
		t.Fatalf("%d asynchronous invocations were all accepted", tooMany)
	}

	queues := newSQSClient(t)

	queue, err := queues.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: aws.String("busy-dlq-" + suffix)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = queues.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: queue.QueueUrl})
	})

	attributes, err := queues.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       queue.QueueUrl,
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameQueueArn},
	})
	if err != nil {
		t.Fatal(err)
	}

	function, err := functions.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	events := newEventBridgeClient(t)
	rule := aws.String("busy-rule-" + suffix)

	if _, err := events.PutRule(ctx, &eventbridge.PutRuleInput{
		Name:         rule,
		EventPattern: aws.String(`{"source":["busy.` + suffix + `"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = events.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{Rule: rule, Ids: []string{"1"}})
		_, _ = events.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: rule})
	})

	if _, err := events.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule: rule,
		Targets: []ebtypes.Target{{
			Id:               aws.String("1"),
			Arn:              function.Configuration.FunctionArn,
			RetryPolicy:      &ebtypes.RetryPolicy{MaximumRetryAttempts: aws.Int32(2)},
			DeadLetterConfig: &ebtypes.DeadLetterConfig{Arn: aws.String(attributes.Attributes[string(sqstypes.QueueAttributeNameQueueArn)])},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := events.PutEvents(ctx, &eventbridge.PutEventsInput{Entries: []ebtypes.PutEventsRequestEntry{{
		Source:     aws.String("busy." + suffix),
		DetailType: aws.String("Order"),
		Detail:     aws.String(`{}`),
	}}}); err != nil {
		t.Fatal(err)
	}

	received, err := queues.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:              queue.QueueUrl,
		MessageAttributeNames: []string{"All"},
		WaitTimeSeconds:       10,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(received.Messages) != 1 {
		t.Fatalf("dead letters = %d, want 1", len(received.Messages))
	}

	attribute := func(name string) string {
		return aws.ToString(received.Messages[0].MessageAttributes[name].StringValue)
	}

	if code, retries := attribute("ERROR_CODE"), attribute("RETRY_ATTEMPTS"); code != "THROTTLING" || retries != "2" {
		t.Errorf("ERROR_CODE, RETRY_ATTEMPTS = %q, %q, want THROTTLING after 2 retries", code, retries)
	}
}
