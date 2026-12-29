package sns

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/httpclient"
	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
)

const (
	snsConfirmationType            = "SubscriptionConfirmation"
	snsUnsubscribeConfirmationType = "UnsubscribeConfirmation"

	// pendingConfirmationARN is the SubscriptionArn Subscribe returns for a
	// subscription that awaits confirmation, unless ReturnSubscriptionArn is set.
	pendingConfirmationARN = "pending confirmation"
	// pendingConfirmationListedARN is the SubscriptionArn the List actions
	// report for such a subscription.
	pendingConfirmationListedARN = "PendingConfirmation"

	// confirmationMessageFormat is the Message of a SubscriptionConfirmation.
	confirmationMessageFormat = "You have chosen to subscribe to the topic %s.\n" +
		"To confirm the subscription, visit the SubscribeURL included in this message."

	headerMessageType     = "x-amz-sns-message-type"
	headerMessageID       = "x-amz-sns-message-id"
	headerTopicARN        = "x-amz-sns-topic-arn"
	headerSubscriptionARN = "x-amz-sns-subscription-arn"
	headerRawDelivery     = "x-amz-sns-rawdelivery"
	headerContentType     = "Content-Type"
	headerUserAgent       = "User-Agent"

	httpUserAgent          = "Amazon Simple Notification Service Agent"
	defaultHTTPContentType = "text/plain; charset=UTF-8"

	subscriptionAttrDeliveryPolicy = "DeliveryPolicy"

	// httpDeliveryTimeout bounds one POST, as SNS does.
	httpDeliveryTimeout = 15 * time.Second
	// httpDeliveryRetries is the number of retries after a failed POST, the
	// default numRetries of the SNS delivery policy.
	httpDeliveryRetries = 3
	// httpRetryBaseDelay is the first of the short waits (see
	// healthyRetryPolicy.wait).
	httpRetryBaseDelay = 100 * time.Millisecond
	// httpPauseStep is how long a wait for a retry may outlast a close.
	httpPauseStep = 100 * time.Millisecond
	// httpRetryReserve is the end of a drain in which messages are not retried,
	// so that those behind a failing one still get an attempt, as long as the
	// endpoint fails quickly: one that takes long to fail may use up the drain
	// before they have had one.
	httpRetryReserve = 500 * time.Millisecond
	// httpRedriveReserve is the end of a drain in which endpoints are no longer
	// waited for where there is a dead-letter queue, so that there is time to
	// move the messages to it.
	httpRedriveReserve = 200 * time.Millisecond
	// httpResponseLimit caps how much of a response body is read and dropped.
	httpResponseLimit = 1 << 20
)

// httpRequest is one POST to an http or https endpoint.
type httpRequest struct {
	url    string
	header http.Header
	body   []byte
	// deadLetter moves the message to the dead-letter queue of its
	// subscription; nil when there is none.
	deadLetter func()
	// retry is the policy of the subscription; nil for the default one.
	retry *healthyRetryPolicy
}

// redrive moves the message to the dead-letter queue, and reports whether there
// is one.
func (r httpRequest) redrive() bool {
	if r.deadLetter == nil {
		return false
	}

	r.deadLetter()

	return true
}

// httpDeliverer POSTs messages to http and https endpoints off the request
// path. Messages for one subscription are sent one at a time in the order they
// were queued, so an endpoint sees a subscription's messages in publish order.
//
// A deliverer lives as long as the process, which may use it inside a
// testing/synctest bubble and outside of it. So it makes no channel in a bubble
// that it keeps, and blocks on none made outside of one.
type httpDeliverer struct {
	client     *http.Client
	retries    int
	retryDelay time.Duration

	// ctx ends when d closes, which ends the posts under way; nothing more is
	// sent after that.
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	queues map[string][]httpRequest // keyed by subscription ARN; a key means a worker is running
	// unsent counts, by topic ARN, the messages neither sent nor given up for
	// good.
	unsent map[string]int
	// ended, when a wait asked for it, is closed once a worker ends.
	ended chan struct{}
	// retryUntil, once d drains, is when the last retry may be made.
	retryUntil time.Time
	// posts cancels, by subscription ARN, the posts under way whose message has
	// a dead-letter queue to go to.
	posts map[string]context.CancelFunc
	// givingUp is set while a drain is near its end: such posts are not waited
	// for any more.
	givingUp bool
}

func newHTTPDeliverer() *httpDeliverer {
	ctx, cancel := context.WithCancel(context.Background())
	// A context makes its channel on first use, which may be inside a bubble.
	ctx.Done()

	return &httpDeliverer{
		client:     &http.Client{Timeout: httpDeliveryTimeout, Transport: httpclient.NewSwitchableTransport(httpclient.NewTransport())},
		retries:    httpDeliveryRetries,
		retryDelay: httpRetryBaseDelay,
		ctx:        ctx,
		cancel:     cancel,
		queues:     make(map[string][]httpRequest),
		unsent:     make(map[string]int),
		posts:      make(map[string]context.CancelFunc),
	}
}

// enqueue schedules req behind the messages already queued for key. Once d is
// closed, req is lost.
func (d *httpDeliverer) enqueue(key string, req httpRequest) {
	d.mu.Lock()
	defer d.mu.Unlock()

	topic := req.header.Get(headerTopicARN)

	if d.ctx.Err() != nil {
		logLost(topic, 1)

		return
	}

	d.unsent[topic]++

	queue, running := d.queues[key]
	d.queues[key] = append(queue, req)

	if !running {
		go d.drain(key)
	}
}

// drain sends the queue of key until it is empty or d is closed.
func (d *httpDeliverer) drain(key string) {
	for {
		req, ok := d.next(key)
		if !ok {
			return
		}

		if !d.sendRecovered(req) {
			d.settle(req)
		}
	}
}

// next takes the first message queued for key. When there is none, or nothing
// more is to be sent, it ends the worker of key and reports false.
func (d *httpDeliverer) next(key string) (httpRequest, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	queue := d.queues[key]
	if len(queue) == 0 || d.ctx.Err() != nil {
		delete(d.queues, key)

		if d.ended != nil {
			close(d.ended)
			d.ended = nil
		}

		return httpRequest{}, false
	}

	d.queues[key] = queue[1:]

	return queue[0], true
}

// settle records that req was sent or given up for good.
func (d *httpDeliverer) settle(req httpRequest) {
	d.mu.Lock()
	defer d.mu.Unlock()

	topic := req.header.Get(headerTopicARN)

	d.unsent[topic]--
	if d.unsent[topic] == 0 {
		delete(d.unsent, topic)
	}
}

// flush waits until every queued message was sent or given up. A retry that
// would come less than httpRetryReserve before the deadline of ctx is not made,
// and httpRedriveReserve before it the posts that have a dead-letter queue to
// fall back on are ended. It returns an error if ctx ends first.
func (d *httpDeliverer) flush(ctx context.Context) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return d.wait(ctx)
	}

	d.mu.Lock()
	d.retryUntil = deadline.Add(-httpRetryReserve)
	d.mu.Unlock()

	patient, cancel := context.WithDeadline(ctx, deadline.Add(-httpRedriveReserve))
	defer cancel()

	if d.wait(patient) == nil {
		return nil
	}

	d.giveUp(true)
	defer d.giveUp(false)

	return d.wait(ctx)
}

// giveUp sets whether posts that have a dead-letter queue are to end, ending
// those under way.
func (d *httpDeliverer) giveUp(on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.givingUp = on

	if !on {
		return
	}

	for _, cancel := range d.posts {
		cancel()
	}
}

// postContext returns the context of a post of req, and what releases it.
func (d *httpDeliverer) postContext(req httpRequest) (context.Context, func()) {
	if req.deadLetter == nil {
		return d.ctx, func() {}
	}

	ctx, cancel := context.WithCancel(d.ctx)
	// Only a notification has a dead-letter queue, and it names its
	// subscription, whose messages are posted one at a time.
	key := req.header.Get(headerSubscriptionARN)

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.givingUp {
		cancel()
	} else {
		d.posts[key] = cancel
	}

	return ctx, func() {
		d.mu.Lock()
		delete(d.posts, key)
		d.mu.Unlock()

		cancel()
	}
}

// watch returns the number of workers running and, if there are any, a channel
// that is closed once one of them ends.
func (d *httpDeliverer) watch() (int, <-chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.queues) > 0 && d.ended == nil {
		d.ended = make(chan struct{})
	}

	return len(d.queues), d.ended
}

// wait waits for the workers to end.
func (d *httpDeliverer) wait(ctx context.Context) error {
	for {
		workers, ended := d.watch()
		if workers == 0 {
			return nil
		}

		select {
		case <-ended:
		case <-ctx.Done():
			return fmt.Errorf("deliveries to %d subscriptions did not finish: %w", workers, ctx.Err())
		}
	}
}

// close stops sending, waiting no longer than service.CloseTimeout for the
// posts under way to end, and logs how many messages of each topic were not
// sent.
func (d *httpDeliverer) close() {
	d.cancel()

	ctx, cancel := context.WithTimeout(context.Background(), service.CloseTimeout)
	defer cancel()

	if err := d.wait(ctx); err != nil {
		slog.Warn("sns: deliveries to http endpoints did not stop in time", "error", err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	for topic, messages := range d.unsent {
		logLost(topic, messages)
	}

	clear(d.unsent)
}

// logLost logs that messages of topic were not sent because kumo stops.
func logLost(topic string, messages int) {
	slog.Error("sns: deliveries to http endpoints lost at shutdown", "topicArn", topic, "messages", messages)
}

// sendRecovered sends req, and reports what send does. A panic loses this
// message only: were it to end the worker, the key would stay in queues and
// nothing behind it would be sent.
func (d *httpDeliverer) sendRecovered(req httpRequest) (stopped bool) {
	defer panics.Recover("sns: delivery to http endpoint panicked",
		"endpoint", req.url, "messageType", req.header.Get(headerMessageType))

	return d.send(req)
}

// send POSTs req, retrying 5xx and 429 responses and connection failures. Any
// other response is a permanent failure. What cannot be delivered is moved to
// the dead-letter queue, if there is one. It reports whether it gave req up
// because kumo is stopping, which leaves it undelivered.
func (d *httpDeliverer) send(req httpRequest) (stopped bool) {
	retries := req.retry.retries(d.retries)

	for attempt := 0; ; attempt++ {
		retryable, err := d.post(req)

		switch {
		case err == nil:
			return false
		case d.ctx.Err() != nil:
			return true
		case !retryable || attempt >= retries:
			slog.Error("sns: failed to deliver to http endpoint",
				"endpoint", req.url,
				"messageType", req.header.Get(headerMessageType),
				"attempts", attempt+1,
				"error", err,
			)
			req.redrive()

			return false
		case !d.pause(req.retry.wait(attempt, retries, d.retryDelay)):
			// No time is left to retry. Once d is closed there is none to move
			// the message either.
			return d.ctx.Err() != nil || !req.redrive()
		}
	}
}

// pause waits delay before a retry, and reports whether the retry is to be
// made. It sleeps in short steps rather than selects, since a bubble's clock
// does not advance while a goroutine waits for a channel made outside of it,
// and a delivery policy may ask for an hour, which closing or draining cuts
// short.
func (d *httpDeliverer) pause(delay time.Duration) bool {
	end := time.Now().Add(delay)

	for {
		remaining := max(time.Until(end), 0)
		if !d.mayRetry(remaining) {
			return false
		}

		if remaining == 0 {
			return true
		}

		time.Sleep(min(remaining, httpPauseStep))
	}
}

// mayRetry reports whether a retry may be made after delay.
func (d *httpDeliverer) mayRetry(delay time.Duration) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.ctx.Err() == nil && (d.retryUntil.IsZero() || !time.Now().Add(delay).After(d.retryUntil))
}

// post makes one attempt. retryable reports whether a failure is worth another.
func (d *httpDeliverer) post(req httpRequest) (retryable bool, err error) {
	ctx, release := d.postContext(req)
	defer release()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, req.url, bytes.NewReader(req.body))
	if err != nil {
		return false, fmt.Errorf("failed to build request: %w", err)
	}

	httpReq.Header = req.header.Clone()

	resp, err := d.client.Do(httpReq)
	if err != nil {
		return true, fmt.Errorf("failed to post: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, httpResponseLimit))

	switch {
	case resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices:
		return false, nil
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode >= http.StatusInternalServerError:
		return true, fmt.Errorf("endpoint answered %s", resp.Status)
	default:
		return false, fmt.Errorf("endpoint answered %s", resp.Status)
	}
}

// deliverConfirmation asks the endpoint of a pending http or https
// subscription to confirm it.
func (m *MemoryStorage) deliverConfirmation(sub *Subscription) {
	m.deliverConfirmationMessage(sub, snsConfirmationType, fmt.Sprintf(confirmationMessageFormat, sub.TopicARN))
}

// deliverUnsubscribeConfirmation tells the endpoint of an http or https
// subscription that it was deactivated, and how to restore it.
func (m *MemoryStorage) deliverUnsubscribeConfirmation(sub *Subscription) {
	m.deliverConfirmationMessage(sub, snsUnsubscribeConfirmationType, fmt.Sprintf(unsubscribeConfirmationMessageFormat, sub.ARN))
}

// deliverConfirmationMessage queues a SubscriptionConfirmation or an
// UnsubscribeConfirmation, which differ in type and message. Both carry a
// SubscribeURL that confirms the subscription; only the second one names the
// subscription in a header, since the first one is for a subscription that has
// no ARN yet.
// See https://docs.aws.amazon.com/sns/latest/dg/http-unsubscribe-confirmation-json.html
func (m *MemoryStorage) deliverConfirmationMessage(sub *Subscription, messageType, message string) {
	messageID := uuid.NewString()
	token := confirmationToken(sub.ARN)

	body, err := json.Marshal(snsConfirmationEnvelope{
		Type:             messageType,
		MessageID:        messageID,
		Token:            token,
		TopicArn:         sub.TopicARN,
		Message:          message,
		SubscribeURL:     service.BaseURL() + "/?Action=ConfirmSubscription&TopicArn=" + sub.TopicARN + "&Token=" + token,
		Timestamp:        time.Now().UTC().Format(lambdaTimestampFmt),
		SignatureVersion: signatureVersion,
		Signature:        signaturePlaceholder,
		SigningCertURL:   signingCertURLPlaceholder,
	})
	if err != nil {
		slog.Error("sns: failed to marshal confirmation message", "type", messageType, "subscriptionArn", sub.ARN, "error", err)

		return
	}

	header := httpMessageHeader(messageType, messageID, sub.TopicARN)
	header.Set(headerContentType, httpContentType(sub))

	if messageType == snsUnsubscribeConfirmationType {
		header.Set(headerSubscriptionARN, sub.ARN)
	}

	m.http.enqueue(sub.ARN, httpRequest{url: sub.Endpoint, header: header, body: body, retry: m.retryPolicyOf(sub)})
}

// retryPolicyOf returns the retry policy of the deliveries of a subscription.
func (m *MemoryStorage) retryPolicyOf(sub *Subscription) *healthyRetryPolicy {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var topicPolicy string
	if topic, ok := m.Topics[sub.TopicARN]; ok {
		topicPolicy = topic.Attributes[subscriptionAttrDeliveryPolicy]
	}

	return effectiveRetryPolicy(sub.SubscriptionAttributes[subscriptionAttrDeliveryPolicy], topicPolicy)
}

// deliverToHTTP queues a notification for an http or https subscription. The
// subscription's RawMessageDelivery attribute decides between the bare message
// and the JSON envelope. redrive, when not nil, moves what could not be posted
// to the dead-letter queue.
func (m *MemoryStorage) deliverToHTTP(sub *Subscription, message, subject, messageID string, attributes map[string]MessageAttribute, redrive func(body string)) error {
	header := httpMessageHeader(snsNotificationType, messageID, sub.TopicARN)
	header.Set(headerSubscriptionARN, sub.ARN)
	header.Set(headerContentType, httpContentType(sub))

	body := []byte(message)

	if isRawMessageDelivery(sub) {
		header.Set(headerRawDelivery, attrValueTrue)
	} else {
		var err error

		body, err = json.Marshal(buildHTTPNotification(sub, message, subject, messageID, attributes))
		if err != nil {
			return fmt.Errorf("failed to marshal notification: %w", err)
		}
	}

	req := httpRequest{url: sub.Endpoint, header: header, body: body, retry: m.retryPolicyOf(sub)}
	if redrive != nil {
		req.deadLetter = func() { redrive(string(body)) }
	}

	m.http.enqueue(sub.ARN, req)

	return nil
}

// httpMessageHeader returns the headers every message sent to an endpoint carries.
func httpMessageHeader(messageType, messageID, topicARN string) http.Header {
	header := make(http.Header)
	header.Set(headerMessageType, messageType)
	header.Set(headerMessageID, messageID)
	header.Set(headerTopicARN, topicARN)
	header.Set(headerUserAgent, httpUserAgent)

	return header
}

// httpContentType returns the Content-Type SNS sends to the subscription's
// endpoint: the headerContentType of the subscription's DeliveryPolicy
// requestPolicy when it sets one.
func httpContentType(sub *Subscription) string {
	raw := sub.SubscriptionAttributes[subscriptionAttrDeliveryPolicy]
	if raw == "" {
		return defaultHTTPContentType
	}

	var policy struct {
		RequestPolicy struct {
			HeaderContentType string `json:"headerContentType"`
		} `json:"requestPolicy"`
	}

	if err := json.Unmarshal([]byte(raw), &policy); err != nil || policy.RequestPolicy.HeaderContentType == "" {
		return defaultHTTPContentType
	}

	return policy.RequestPolicy.HeaderContentType
}

// buildHTTPNotification builds the Notification body SNS posts to an endpoint.
// See https://docs.aws.amazon.com/sns/latest/dg/sns-message-and-json-formats.html
func buildHTTPNotification(sub *Subscription, message, subject, messageID string, attributes map[string]MessageAttribute) snsNotificationEnvelope {
	envelope := snsNotificationEnvelope{
		Type:             snsNotificationType,
		MessageID:        messageID,
		TopicArn:         sub.TopicARN,
		Subject:          subject,
		Message:          message,
		Timestamp:        time.Now().UTC().Format(lambdaTimestampFmt),
		SignatureVersion: signatureVersion,
		Signature:        signaturePlaceholder,
		SigningCertURL:   signingCertURLPlaceholder,
		UnsubscribeURL:   service.BaseURL() + "/?Action=Unsubscribe&SubscriptionArn=" + sub.ARN,
	}

	if len(attributes) > 0 {
		envelope.MessageAttributes = make(map[string]snsNotificationAttribute, len(attributes))

		for name, attr := range attributes {
			envelope.MessageAttributes[name] = notificationAttribute(attr)
		}
	}

	return envelope
}

// notificationAttribute projects a publish attribute into a notification
// document: Binary values are base64-encoded, every other type keeps its
// DataType and string value.
func notificationAttribute(attr MessageAttribute) snsNotificationAttribute {
	if strings.HasPrefix(attr.DataType, dataTypeBinary) {
		return snsNotificationAttribute{Type: attr.DataType, Value: base64.StdEncoding.EncodeToString(attr.BinaryValue)}
	}

	if attr.DataType == "" {
		attr.DataType = dataTypeString
	}

	return snsNotificationAttribute{Type: attr.DataType, Value: attr.StringValue}
}
