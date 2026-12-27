package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/eventbridge"
	"github.com/sivchari/kumo/internal/service/lambda"
	"github.com/sivchari/kumo/internal/service/s3"
	"github.com/sivchari/kumo/internal/service/sqs"
)

const deliveryWait = 5 * time.Second

// wiredServices is the services that send to each other, wired as the server
// wires them. No server listens, so whatever arrives was delivered in process.
type wiredServices struct {
	s3      *s3.Service
	s3Store *s3.MemoryStorage
	events  *eventbridge.Service
	rules   *eventbridge.MemoryStorage
	queues  *sqs.MemoryStorage
	lambdas *lambda.MemoryStorage
	invoker *lambdaAsyncInvoker
}

func newWiredServices(t *testing.T) *wiredServices {
	t.Helper()

	w := &wiredServices{
		s3Store: s3.NewMemoryStorage(),
		rules:   eventbridge.NewMemoryStorage(),
		queues:  sqs.NewMemoryStorage("http://sqs.test"),
		lambdas: lambda.NewMemoryStorage("http://lambda.test"),
	}
	w.s3 = s3.New(w.s3Store)
	w.events = eventbridge.New(w.rules)
	lambdaSvc := lambda.New(w.lambdas, "http://lambda.test")
	w.invoker = &lambdaAsyncInvoker{lambda: lambdaSvc}

	t.Cleanup(func() {
		if err := lambdaSvc.Close(); err != nil {
			t.Errorf("close lambda: %v", err)
		}
	})

	registry := service.NewRegistry()
	registry.Register(w.s3)
	registry.Register(w.events)
	registry.Register(sqs.New(w.queues, "http://sqs.test"))
	registry.Register(lambdaSvc)

	wireEventBridgeToSQS(registry)
	wireEventBridgeToLambda(registry)
	wireS3toEventBridge(registry)

	return w
}

// createQueue returns the URL of a new queue.
func (w *wiredServices) createQueue(t *testing.T, name string) string {
	t.Helper()

	queue, err := w.queues.CreateQueue(t.Context(), name, nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue: %v", err)
	}

	return queue.URL
}

// createFunction creates a function whose invocations are sent to the returned
// channel.
func (w *wiredServices) createFunction(t *testing.T, name string) <-chan string {
	t.Helper()

	payloads := make(chan string, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		payloads <- string(body)
	}))
	t.Cleanup(endpoint.Close)

	if _, err := w.lambdas.CreateFunction(t.Context(), &lambda.CreateFunctionRequest{
		FunctionName:   name,
		Role:           "arn:aws:iam::000000000000:role/test",
		InvokeEndpoint: endpoint.URL,
	}); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	return payloads
}

// putRule sends the events of source to target.
func (w *wiredServices) putRule(t *testing.T, source string, target *eventbridge.TargetInput) {
	t.Helper()

	if _, err := w.rules.PutRule(t.Context(), &eventbridge.PutRuleRequest{
		Name:         "from-" + strings.ReplaceAll(source, ".", "-"),
		EventPattern: `{"source":["` + source + `"]}`,
	}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	if _, err := w.rules.PutTargets(t.Context(), "", "from-"+strings.ReplaceAll(source, ".", "-"), []eventbridge.TargetInput{*target}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}
}

func (w *wiredServices) putEvent(t *testing.T, source string) {
	t.Helper()

	if _, err := w.rules.PutEvents(t.Context(), []eventbridge.PutEventsRequestEntry{
		{Source: source, DetailType: "Order", Detail: `{"orderId":"o-1"}`},
	}); err != nil {
		t.Fatalf("PutEvents: %v", err)
	}
}

// receive waits for a message of the queue at queueURL.
func (w *wiredServices) receive(t *testing.T, queueURL string) *sqs.Message {
	t.Helper()

	wait := int(deliveryWait / time.Second)

	messages, err := w.queues.ReceiveMessage(t.Context(), queueURL, 1, 30, &wait)
	if err != nil {
		t.Fatalf("ReceiveMessage: %v", err)
	}

	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}

	return messages[0]
}

func receivePayload(t *testing.T, payloads <-chan string) string {
	t.Helper()

	select {
	case payload := <-payloads:
		return payload
	case <-time.After(deliveryWait):
		t.Fatal("the function was not invoked")

		return ""
	}
}

func TestWireEventBridge_DeliversToQueueAndFunction(t *testing.T) {
	t.Parallel()

	w := newWiredServices(t)
	queueURL := w.createQueue(t, "orders")
	payloads := w.createFunction(t, "ship")

	w.putRule(t, "to.queue", &eventbridge.TargetInput{ID: "1", Arn: "arn:aws:sqs:us-east-1:000000000000:orders", Input: `{"to":"queue"}`})
	w.putRule(t, "to.function", &eventbridge.TargetInput{ID: "1", Arn: "arn:aws:lambda:us-east-1:000000000000:function:ship", Input: `{"to":"function"}`})

	w.putEvent(t, "to.queue")
	w.putEvent(t, "to.function")

	if got, want := w.receive(t, queueURL).Body, `{"to":"queue"}`; got != want {
		t.Errorf("message = %s, want %s", got, want)
	}

	if got, want := receivePayload(t, payloads), `{"to":"function"}`; got != want {
		t.Errorf("payload = %s, want %s", got, want)
	}
}

// A missing target is not retried, and the event goes to the dead-letter queue.
func TestWireEventBridge_DeadLettersMissingTargets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		arn  string
	}{
		{name: "queue", arn: "arn:aws:sqs:us-east-1:000000000000:gone"},
		{name: "function", arn: "arn:aws:lambda:us-east-1:000000000000:function:gone"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := newWiredServices(t)
			dlqURL := w.createQueue(t, "dlq")

			w.putRule(t, "to.gone", &eventbridge.TargetInput{
				ID:               "1",
				Arn:              tt.arn,
				DeadLetterConfig: &eventbridge.DeadLetterConfig{Arn: "arn:aws:sqs:us-east-1:000000000000:dlq"},
			})
			w.putEvent(t, "to.gone")

			attributes := w.receive(t, dlqURL).MessageAttributes

			for name, want := range map[string]string{"ERROR_CODE": eventbridge.ErrorCodeNoResource, "RETRY_ATTEMPTS": "0", "TARGET_ARN": tt.arn} {
				if got := attributes[name].StringValue; got != want {
					t.Errorf("attribute %s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestWireS3toEventBridge_PutsObjectCreatedEvent(t *testing.T) {
	t.Parallel()

	w := newWiredServices(t)
	queueURL := w.createQueue(t, "uploads")
	w.putRule(t, "aws.s3", &eventbridge.TargetInput{ID: "1", Arn: "arn:aws:sqs:us-east-1:000000000000:uploads"})

	if err := w.s3Store.CreateBucket(t.Context(), "inbox"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	w.s3Store.SetEventBridgeNotification(t.Context(), "inbox", true)

	router := NewRouter(slog.New(slog.DiscardHandler))
	w.s3.RegisterRoutes(router)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/inbox/a.txt", strings.NewReader("hi")))

	if rec.Code != http.StatusOK {
		t.Fatalf("PutObject status = %d: %s", rec.Code, rec.Body)
	}

	var event struct {
		Source    string   `json:"source"`
		Resources []string `json:"resources"`
		Detail    struct {
			Object struct {
				Key string `json:"key"`
			} `json:"object"`
		} `json:"detail"`
	}

	body := w.receive(t, queueURL).Body
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		t.Fatalf("message is not the event: %v: %s", err, body)
	}

	if event.Source != "aws.s3" || event.Detail.Object.Key != "a.txt" || len(event.Resources) != 1 || event.Resources[0] != "arn:aws:s3:::inbox" {
		t.Errorf("event = %s, want the Object Created event of inbox/a.txt", body)
	}
}

// A notification to a function that does not exist surfaces as an error for the
// sender to log, instead of vanishing.
func TestLambdaAsyncInvoker_InvokeAsync(t *testing.T) {
	t.Parallel()

	w := newWiredServices(t)
	payloads := w.createFunction(t, "my-func")

	// The alias the ARN below names.
	version, err := w.lambdas.PublishVersion(t.Context(), "my-func", &lambda.PublishVersionRequest{})
	if err != nil {
		t.Fatalf("PublishVersion: %v", err)
	}

	if _, err := w.lambdas.CreateAlias(t.Context(), "my-func", &lambda.CreateAliasRequest{Name: "PROD", FunctionVersion: version.Version}); err != nil {
		t.Fatalf("CreateAlias: %v", err)
	}

	if err := w.invoker.InvokeAsync(t.Context(), "arn:aws:lambda:us-east-1:000000000000:function:my-func:PROD", []byte(`{"n":1}`)); err != nil {
		t.Fatalf("InvokeAsync() error = %v", err)
	}

	if got := receivePayload(t, payloads); got != `{"n":1}` {
		t.Errorf("payload = %s, want {\"n\":1}", got)
	}

	err = w.invoker.InvokeAsync(t.Context(), "arn:aws:lambda:us-east-1:000000000000:function:gone", []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("InvokeAsync() error = %v, want one naming the missing function", err)
	}
}
