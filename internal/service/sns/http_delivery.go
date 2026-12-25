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
	// httpRetryBaseDelay is the wait before the first retry; it doubles for
	// each further one. SNS waits far longer, which would only slow a local test.
	httpRetryBaseDelay = 100 * time.Millisecond
	// httpResponseLimit caps how much of a response body is read and dropped.
	httpResponseLimit = 1 << 20
)

// httpRequest is one POST to an http or https endpoint.
type httpRequest struct {
	url    string
	header http.Header
	body   []byte
}

// httpDeliverer POSTs messages to http and https endpoints off the request
// path. Messages for one subscription are sent one at a time in the order they
// were queued, so an endpoint sees a subscription's messages in publish order.
type httpDeliverer struct {
	client     *http.Client
	retries    int
	retryDelay time.Duration

	mu     sync.Mutex
	queues map[string][]httpRequest // keyed by subscription ARN; a key means a worker is running
}

func newHTTPDeliverer() *httpDeliverer {
	return &httpDeliverer{
		client:     &http.Client{Timeout: httpDeliveryTimeout, Transport: newHTTPTransport()},
		retries:    httpDeliveryRetries,
		retryDelay: httpRetryBaseDelay,
		queues:     make(map[string][]httpRequest),
	}
}

// newHTTPTransport returns a transport with a connection pool of its own.
//
// Anyone in the process may close the idle connections of
// http.DefaultTransport, as every httptest.Server.Close does. That can fail a
// POST the endpoint has already answered, and the retry then delivers the
// message a second time.
func newHTTPTransport() *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		return base.Clone()
	}

	return &http.Transport{Proxy: http.ProxyFromEnvironment}
}

// enqueue schedules req behind the messages already queued for key.
func (d *httpDeliverer) enqueue(key string, req httpRequest) {
	d.mu.Lock()
	defer d.mu.Unlock()

	queue, running := d.queues[key]
	d.queues[key] = append(queue, req)

	if !running {
		go d.drain(key)
	}
}

// drain sends the queue of key until it is empty.
func (d *httpDeliverer) drain(key string) {
	for {
		d.mu.Lock()

		queue := d.queues[key]
		if len(queue) == 0 {
			delete(d.queues, key)
			d.mu.Unlock()

			return
		}

		req := queue[0]
		d.queues[key] = queue[1:]

		d.mu.Unlock()

		d.sendRecovered(req)
	}
}

// sendRecovered sends req. A panic loses this message only: were it to end the
// worker, the key would stay in queues and nothing behind it would be sent.
func (d *httpDeliverer) sendRecovered(req httpRequest) {
	defer panics.Recover("sns: delivery to http endpoint panicked",
		"endpoint", req.url, "messageType", req.header.Get(headerMessageType))

	d.send(req)
}

// send POSTs req, retrying 5xx and 429 responses and connection failures. Any
// other response is a permanent failure.
func (d *httpDeliverer) send(req httpRequest) {
	for attempt := 0; ; attempt++ {
		retryable, err := d.post(req)
		if err == nil {
			return
		}

		if !retryable || attempt >= d.retries {
			slog.Error("sns: failed to deliver to http endpoint",
				"endpoint", req.url,
				"messageType", req.header.Get(headerMessageType),
				"attempts", attempt+1,
				"error", err,
			)

			return
		}

		time.Sleep(d.retryDelay << attempt)
	}
}

// post makes one attempt. retryable reports whether a failure is worth another.
func (d *httpDeliverer) post(req httpRequest) (retryable bool, err error) {
	httpReq, err := http.NewRequestWithContext(context.Background(), http.MethodPost, req.url, bytes.NewReader(req.body))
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

	m.http.enqueue(sub.ARN, httpRequest{url: sub.Endpoint, header: header, body: body})
}

// deliverToHTTP queues a notification for an http or https subscription. The
// subscription's RawMessageDelivery attribute decides between the bare message
// and the JSON envelope.
func (m *MemoryStorage) deliverToHTTP(sub *Subscription, message, subject, messageID string, attributes map[string]MessageAttribute) error {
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

	m.http.enqueue(sub.ARN, httpRequest{url: sub.Endpoint, header: header, body: body})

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
			envelope.MessageAttributes[name] = httpMessageAttribute(attr)
		}
	}

	return envelope
}

// httpMessageAttribute projects a publish attribute the way SNS posts it to an
// endpoint: Binary values are base64-encoded, every other type keeps its
// DataType and string value.
func httpMessageAttribute(attr MessageAttribute) snsNotificationAttribute {
	if strings.HasPrefix(attr.DataType, dataTypeBinary) {
		return snsNotificationAttribute{Type: attr.DataType, Value: base64.StdEncoding.EncodeToString(attr.BinaryValue)}
	}

	if attr.DataType == "" {
		attr.DataType = dataTypeString
	}

	return snsNotificationAttribute{Type: attr.DataType, Value: attr.StringValue}
}
