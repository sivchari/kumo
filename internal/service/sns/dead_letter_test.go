package sns

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const (
	testRegionARN   = "arn:aws:sqs:us-east-1:000000000000:"
	testDeadLetter  = testRegionARN + "dead"
	testGoneQueue   = testRegionARN + "gone"
	testRedrive     = `{"deadLetterTargetArn":"` + testDeadLetter + `"}`
	redriveEndpoint = "http://endpoint.test/"
)

var errNoSuchQueue = errors.New("queue does not exist")

// deadLetterQueue is an SQSPublisher with one queue that exists, the dead-letter
// queue, and hands on what is sent to it.
type deadLetterQueue struct {
	arn      string
	messages chan queued
}

type queued struct {
	body, groupID, deduplicationID string
	attributes                     map[string]MessageAttribute
}

func newDeadLetterQueue(arn string) *deadLetterQueue {
	return &deadLetterQueue{arn: arn, messages: make(chan queued, 16)}
}

func (q *deadLetterQueue) PublishToSQS(_ context.Context, endpoint, body, groupID, deduplicationID string, attributes map[string]MessageAttribute) error {
	if endpoint != q.arn {
		return errNoSuchQueue
	}

	q.messages <- queued{body: body, groupID: groupID, deduplicationID: deduplicationID, attributes: attributes}

	return nil
}

// answer is a RoundTripper that answers every request with a status, and counts
// the posts of notifications.
type answer struct {
	status   int
	attempts atomic.Int32
}

func (a *answer) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get(headerMessageType) == snsNotificationType {
		a.attempts.Add(1)
	}

	return &http.Response{StatusCode: a.status, Status: http.StatusText(a.status), Body: http.NoBody}, nil
}

func TestRedrivePolicy_Validated(t *testing.T) {
	t.Parallel()

	const standard, fifo = "standard-topic", "fifo-topic.fifo"

	tests := []struct {
		name   string
		topic  string
		policy string
		want   string
	}{
		{name: "queue of the topic's account and region", topic: standard, policy: testRedrive},
		{name: "fifo queue of a fifo topic", topic: fifo, policy: `{"deadLetterTargetArn":"` + testDeadLetter + `.fifo"}`},
		{name: "not json", topic: standard, policy: "{", want: "JSON object"},
		{name: "no target", topic: standard, policy: `{}`, want: "ARN of an SQS queue"},
		{name: "not a queue", topic: standard, policy: `{"deadLetterTargetArn":"arn:aws:sns:us-east-1:000000000000:dead"}`, want: "ARN of an SQS queue"},
		{name: "another account", topic: standard, policy: `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:111111111111:dead"}`, want: "account and region"},
		{name: "another region", topic: standard, policy: `{"deadLetterTargetArn":"arn:aws:sqs:eu-west-1:000000000000:dead"}`, want: "account and region"},
		{name: "fifo queue of a standard topic", topic: standard, policy: `{"deadLetterTargetArn":"` + testDeadLetter + `.fifo"}`, want: "FIFO"},
		{name: "standard queue of a fifo topic", topic: fifo, policy: testRedrive, want: "FIFO"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")

			topic, err := store.CreateTopic(t.Context(), tt.topic, nil, nil)
			if err != nil {
				t.Fatalf("CreateTopic: %v", err)
			}

			_, subscribeErr := store.Subscribe(t.Context(), topic.ARN, protocolSQS, testGoneQueue,
				map[string]string{subscriptionAttrRedrivePolicy: tt.policy})

			sub, err := store.Subscribe(t.Context(), topic.ARN, protocolSQS, testGoneQueue, nil)
			if err != nil {
				t.Fatalf("Subscribe: %v", err)
			}

			setErr := store.SetSubscriptionAttribute(t.Context(), sub.ARN, subscriptionAttrRedrivePolicy, tt.policy)

			for call, err := range map[string]error{"Subscribe": subscribeErr, "SetSubscriptionAttributes": setErr} {
				checkRedriveError(t, call, err, tt.want)
			}
		})
	}
}

func checkRedriveError(t *testing.T, call string, err error, want string) {
	t.Helper()

	var topicErr *TopicError

	switch {
	case want == "" && err != nil:
		t.Errorf("%s = %v, want no error", call, err)
	case want != "" && (!errors.As(err, &topicErr) || topicErr.Code != errInvalidParameter || !strings.Contains(topicErr.Message, want)):
		t.Errorf("%s = %v, want InvalidParameter naming %q", call, err, want)
	}
}

func TestSetSubscriptionAttribute_EmptyRedrivePolicyRemovesIt(t *testing.T) {
	t.Parallel()

	store, topicARN := newTopicWithSQSSubscription(t, newDeadLetterQueue(testDeadLetter), nil)
	arn := onlySubscriptionARN(t, store, topicARN)

	for _, value := range []string{testRedrive, ""} {
		if err := store.SetSubscriptionAttribute(t.Context(), arn, subscriptionAttrRedrivePolicy, value); err != nil {
			t.Fatalf("SetSubscriptionAttribute(%q): %v", value, err)
		}
	}

	sub, err := store.GetSubscription(t.Context(), arn)
	if err != nil {
		t.Fatalf("GetSubscription: %v", err)
	}

	if policy, ok := sub.SubscriptionAttributes[subscriptionAttrRedrivePolicy]; ok {
		t.Errorf("RedrivePolicy = %q, want none", policy)
	}
}

// redriveCase publishes to one subscription whose endpoint fails.
type redriveCase struct {
	name     string
	protocol string
	raw      bool
	status   int
	attempts int32
}

func TestPublish_MovesUndeliveredMessagesToTheDeadLetterQueue(t *testing.T) {
	t.Parallel()

	tests := []redriveCase{
		{name: "queue that does not exist", protocol: protocolSQS},
		{name: "raw delivery to a queue that does not exist", protocol: protocolSQS, raw: true},
		{name: "function that cannot be invoked", protocol: protocolLambda},
		{name: "endpoint refusing the message", protocol: protocolHTTP, status: http.StatusBadRequest, attempts: 1},
		{name: "endpoint failing for good", protocol: protocolHTTPS, status: http.StatusInternalServerError, attempts: 4},
		{name: "raw delivery to a failing endpoint", protocol: protocolHTTP, raw: true, status: http.StatusNotFound, attempts: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.run(t)
		})
	}
}

func (tt redriveCase) run(t *testing.T) {
	t.Helper()

	queue := newDeadLetterQueue(testDeadLetter)
	endpoint := &answer{status: tt.status}

	store := NewMemoryStorage("")
	store.SetSQSPublisher(queue)
	store.SetLambdaInvoker(&capturingInvoker{err: errors.New("function not found")})
	store.http.client = &http.Client{Transport: endpoint}
	store.http.retryDelay = time.Millisecond

	topic, err := store.CreateTopic(t.Context(), "redrive", nil, nil)
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	target := map[string]string{protocolSQS: testGoneQueue, protocolLambda: "arn:aws:lambda:us-east-1:000000000000:function:gone"}[tt.protocol]
	if target == "" {
		target = redriveEndpoint
	}

	attributes := map[string]string{subscriptionAttrRedrivePolicy: testRedrive}
	if tt.raw {
		attributes[subscriptionAttrRawMessageDelivery] = attrValueTrue
	}

	sub, err := store.Subscribe(t.Context(), topic.ARN, tt.protocol, target, nil)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	// Confirmed by hand, so that no confirmation is posted to the endpoint.
	store.mu.Lock()
	store.Subscriptions[sub.ARN].PendingConfirmation = false
	store.Subscriptions[sub.ARN].SubscriptionAttributes = attributes
	store.mu.Unlock()

	published := map[string]MessageAttribute{"trace": {DataType: dataTypeString, StringValue: testTraceValueAbc}}
	if _, err := store.Publish(t.Context(), topic.ARN, "hello", "", "", "", "", published); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	select {
	case got := <-queue.messages:
		tt.check(t, got)
	case <-time.After(httpTestTimeout):
		t.Fatal("nothing reached the dead-letter queue")
	}

	if got := endpoint.attempts.Load(); got != tt.attempts {
		t.Errorf("attempts = %d, want %d", got, tt.attempts)
	}
}

// check verifies the message is the one the subscriber was to receive.
func (tt redriveCase) check(t *testing.T, got queued) {
	t.Helper()

	if tt.raw {
		if got.body != "hello" || got.attributes["trace"].StringValue != testTraceValueAbc {
			t.Errorf("dead letter = %q with %v, want the bare message and its attributes", got.body, got.attributes)
		}

		return
	}

	for _, want := range []string{`"Type":"Notification"`, `"Message":"hello"`, `"trace"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("dead letter = %s, want it to hold %s", got.body, want)
		}
	}
}

func TestPublish_FIFODeadLetterKeepsItsGroup(t *testing.T) {
	t.Parallel()

	queue := newDeadLetterQueue(testDeadLetter + fifoSuffix)
	store := NewMemoryStorage("")
	store.SetSQSPublisher(queue)

	topic, err := store.CreateTopic(t.Context(), "orders.fifo", nil, nil)
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	if _, err := store.Subscribe(t.Context(), topic.ARN, protocolSQS, testGoneQueue+fifoSuffix,
		map[string]string{subscriptionAttrRedrivePolicy: `{"deadLetterTargetArn":"` + queue.arn + `"}`}); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	messageID, err := store.Publish(t.Context(), topic.ARN, "hello", "", "", "group", "", nil)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}

	got := <-queue.messages
	if got.groupID != "group" || got.deduplicationID != messageID {
		t.Errorf("group, deduplication ID = %q, %q, want %q, %q", got.groupID, got.deduplicationID, "group", messageID)
	}
}

// What a drain cannot deliver is moved while the queues are still open.
func TestDrain_MovesUndeliveredMessagesToTheDeadLetterQueue(t *testing.T) {
	tests := []struct {
		name       string
		endpoint   *delayedEndpoint
		retryDelay time.Duration
		took       time.Duration
	}{
		{name: "endpoint that does not answer", endpoint: &delayedEndpoint{delay: time.Hour}, took: 2800 * time.Millisecond},
		{name: "endpoint failing until no retry is left", endpoint: &delayedEndpoint{failures: 100}, retryDelay: time.Second, took: 2 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := captureLog(t)
			store := newDrainStore(tt.endpoint)
			store.http.retryDelay = tt.retryDelay

			var moved atomic.Int32

			synctest.Test(t, func(t *testing.T) {
				enqueueWithDeadLetter(store, &moved)
				enqueueWithDeadLetter(store, &moved)
				synctest.Wait()

				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()

				start := time.Now()
				if err := store.Drain(ctx); err != nil || time.Since(start) != tt.took {
					t.Errorf("Drain() = %v after %s, want none after %s", err, time.Since(start), tt.took)
				}

				if err := store.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}
			})

			if got := moved.Load(); got != 2 {
				t.Errorf("moved = %d, want 2", got)
			}

			checkLostLog(t, log, "")
		})
	}
}

// Without a drain there is no time to move anything: the queues are closing.
func TestClose_LosesWhatHasADeadLetterQueue(t *testing.T) {
	log := captureLog(t)
	store := newDrainStore(&delayedEndpoint{delay: time.Hour})

	var moved atomic.Int32

	synctest.Test(t, func(t *testing.T) {
		enqueueWithDeadLetter(store, &moved)
		synctest.Wait()

		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})

	if got := moved.Load(); got != 0 {
		t.Errorf("moved = %d, want none", got)
	}

	checkLostLog(t, log, "messages=1")
}

func enqueueWithDeadLetter(store *MemoryStorage, moved *atomic.Int32) {
	header := http.Header{}
	header.Set(headerTopicARN, drainTopicARN)
	header.Set(headerSubscriptionARN, drainTopicARN+":sub")
	store.http.enqueue("sub", httpRequest{url: redriveEndpoint, header: header, body: []byte(drainPayload), deadLetter: func() { moved.Add(1) }})
}
