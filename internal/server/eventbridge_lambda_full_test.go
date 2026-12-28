package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sivchari/kumo/internal/service/eventbridge"
	"github.com/sivchari/kumo/internal/service/lambda"
)

// newHeldEndpoint returns the URL of a server that answers nothing until the
// test ends, and a channel that tells that a request reached it.
func newHeldEndpoint(t *testing.T) (string, <-chan struct{}) {
	t.Helper()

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
	t.Cleanup(func() { close(release) })

	return endpoint.URL, arrived
}

// A function that takes no more events throttles the delivery: it is retried,
// and then the event goes to the dead-letter queue.
func TestWireEventBridge_DeadLettersEventsThatLambdaRefuses(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:lambda:us-east-1:000000000000:function:busy"

	endpoint, arrived := newHeldEndpoint(t)
	w := newWiredServices(t)
	dlqURL := w.createQueue(t, "dlq")

	if _, err := w.lambdas.CreateFunction(t.Context(), &lambda.CreateFunctionRequest{
		FunctionName:   "busy",
		Role:           "arn:aws:iam::000000000000:role/test",
		InvokeEndpoint: endpoint,
	}); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	// The first event is with the endpoint before the queue is filled, so that
	// none leaves the queue once it is full.
	if err := w.invoker.InvokeAsync(t.Context(), arn, []byte(`{}`)); err != nil {
		t.Fatalf("InvokeAsync: %v", err)
	}

	<-arrived

	var err error
	for err == nil {
		err = w.invoker.InvokeAsync(t.Context(), arn, []byte(`{}`))
	}

	if !errors.Is(err, lambda.ErrAsyncQueueFull) {
		t.Fatalf("InvokeAsync = %v, want %v", err, lambda.ErrAsyncQueueFull)
	}

	retries := int32(2)
	w.putRule(t, "to.busy", &eventbridge.TargetInput{
		ID:               "1",
		Arn:              arn,
		RetryPolicy:      &eventbridge.RetryPolicy{MaximumRetryAttempts: &retries},
		DeadLetterConfig: &eventbridge.DeadLetterConfig{Arn: "arn:aws:sqs:us-east-1:000000000000:dlq"},
	})
	w.putEvent(t, "to.busy")

	attributes := w.receive(t, dlqURL).MessageAttributes

	for name, want := range map[string]string{
		"ERROR_CODE":                eventbridge.ErrorCodeThrottling,
		"RETRY_ATTEMPTS":            "2",
		"EXHAUSTED_RETRY_CONDITION": "MaximumRetryAttempts",
	} {
		if got := attributes[name].StringValue; got != want {
			t.Errorf("attribute %s = %q, want %q", name, got, want)
		}
	}
}
