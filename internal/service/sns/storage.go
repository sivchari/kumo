package sns

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/awsname"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	defaultRegion = "us-east-1"

	protocolSQS    = "sqs"
	protocolLambda = "lambda"
	protocolHTTP   = "http"
	protocolHTTPS  = "https"

	dataTypeString = "String"

	snsNotificationType       = "Notification"
	signatureVersion          = "1"
	signaturePlaceholder      = "EXAMPLE"
	signingCertURLPlaceholder = "https://sns.us-east-1.amazonaws.com/SimpleNotificationService-0000000000000000000000.pem"

	subscriptionAttrRawMessageDelivery = "RawMessageDelivery"
)

// SQSPublisher is an interface for publishing messages to SQS.
type SQSPublisher interface {
	PublishToSQS(ctx context.Context, queueURL, messageBody, messageGroupID, messageDeduplicationID string, attributes map[string]MessageAttribute) error
}

// LambdaInvoker asynchronously invokes the Lambda function behind a
// lambda-protocol subscription. The server wiring provides an implementation
// so the sns package does not import the lambda service.
type LambdaInvoker interface {
	InvokeAsync(ctx context.Context, functionArn string, payload []byte) error
}

// Storage defines the SNS storage interface.
type Storage interface {
	CreateTopic(ctx context.Context, name string, attributes map[string]string, tags []Tag) (*Topic, error)
	GetTopic(ctx context.Context, topicARN string) (*Topic, error)
	SetTopicAttribute(ctx context.Context, topicARN, name, value string) error
	DeleteTopic(ctx context.Context, topicARN string) error
	ListTopics(ctx context.Context, nextToken string) ([]*Topic, string, error)
	Subscribe(ctx context.Context, topicARN, protocol, endpoint string, attributes map[string]string) (*Subscription, error)
	GetSubscription(ctx context.Context, subscriptionARN string) (*Subscription, error)
	SetSubscriptionAttribute(ctx context.Context, subscriptionARN, name, value string) error
	Unsubscribe(ctx context.Context, subscriptionARN string) error
	Publish(ctx context.Context, topicARN, message, messageStructure, subject, messageGroupID, messageDeduplicationID string, attributes map[string]MessageAttribute) (string, error)
	PublishMessage(ctx context.Context, topicARN string, message *PublishBatchEntry) (*PublishResult, error)
	PublishBatch(ctx context.Context, topicARN string, entries []PublishBatchEntry) (*PublishBatchResult, error)
	ConfirmSubscription(ctx context.Context, topicARN, token string, authenticateOnUnsubscribe bool) (string, error)
	UnsubscribeByLink(ctx context.Context, subscriptionARN string) error
	SubscriptionCounts(ctx context.Context, topicARN string) (SubscriptionCounts, error)
	ListSubscriptions(ctx context.Context, nextToken string) ([]*Subscription, string, error)
	ListSubscriptionsByTopic(ctx context.Context, topicARN, nextToken string) ([]*Subscription, string, error)
	ListTagsForResource(ctx context.Context, resourceArn string) ([]Tag, error)
	TagResource(ctx context.Context, resourceArn string, tags []Tag) error
	UntagResource(ctx context.Context, resourceArn string, tagKeys []string) error
	CreatePlatformApplication(ctx context.Context, name, platform string, attributes map[string]string) (*PlatformApplication, error)
	DeletePlatformApplication(ctx context.Context, applicationARN string) error
	GetPlatformApplication(ctx context.Context, applicationARN string) (*PlatformApplication, error)
	SetPlatformApplicationAttributes(ctx context.Context, applicationARN string, attributes map[string]string) error
	ListPlatformApplications(ctx context.Context, nextToken string) ([]*PlatformApplication, string, error)
	CreatePlatformEndpoint(ctx context.Context, applicationARN, token string, attributes map[string]string) (*PlatformEndpoint, error)
	DeleteEndpoint(ctx context.Context, endpointARN string) error
	GetEndpoint(ctx context.Context, endpointARN string) (*PlatformEndpoint, error)
	SetEndpointAttributes(ctx context.Context, endpointARN string, attributes map[string]string) error
	ListEndpointsByPlatformApplication(ctx context.Context, applicationARN, nextToken string) ([]*PlatformEndpoint, string, error)
	IsPhoneNumberOptedOut(ctx context.Context, phoneNumber string) (bool, error)
	ListOptedOutPhoneNumbers(ctx context.Context, nextToken string) ([]string, string, error)
	OptInPhoneNumber(ctx context.Context, phoneNumber string) error
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu            sync.RWMutex             `json:"-"`
	Topics        map[string]*Topic        `json:"topics"`         // keyed by ARN
	Subscriptions map[string]*Subscription `json:"subscriptions"`  // keyed by ARN
	Tags          map[string][]Tag         `json:"tags,omitempty"` // keyed by resource ARN

	// Deactivated holds the subscriptions an anonymous visit of their
	// UnsubscribeURL removed, keyed by ARN, so the token of the
	// UnsubscribeConfirmation can restore them.
	Deactivated map[string]*Subscription `json:"deactivated,omitempty"`

	// PlatformApplications and PlatformEndpoints are the mobile push state,
	// keyed by ARN. A platform application keeps its credential.
	PlatformApplications map[string]*PlatformApplication `json:"platformApplications,omitempty"`
	PlatformEndpoints    map[string]*PlatformEndpoint    `json:"platformEndpoints,omitempty"`

	// OptedOutPhoneNumbers holds the phone numbers whose holders opted out of
	// SMS messages. SNS records an opt-out when the holder replies STOP to a
	// message, so no API of kumo adds to it.
	OptedOutPhoneNumbers map[string]struct{} `json:"optedOutPhoneNumbers,omitempty"`

	baseURL       string
	SqsPublisher  SQSPublisher `json:"-"`
	lambdaInvoker LambdaInvoker
	http          *httpDeliverer
	dataDir       string
}

// NewMemoryStorage creates a new in-memory SNS storage.
func NewMemoryStorage(baseURL string, opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Topics:        make(map[string]*Topic),
		Subscriptions: make(map[string]*Subscription),
		Tags:          make(map[string][]Tag),
		Deactivated:   make(map[string]*Subscription),
		baseURL:       baseURL,
		http:          newHTTPDeliverer(),

		PlatformApplications: make(map[string]*PlatformApplication),
		PlatformEndpoints:    make(map[string]*PlatformEndpoint),
		OptedOutPhoneNumbers: make(map[string]struct{}),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "sns", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.Topics == nil {
		m.Topics = make(map[string]*Topic)
	}

	if m.Subscriptions == nil {
		m.Subscriptions = make(map[string]*Subscription)
	}

	if m.Tags == nil {
		m.Tags = make(map[string][]Tag)
	}

	if m.Deactivated == nil {
		m.Deactivated = make(map[string]*Subscription)
	}

	if m.PlatformApplications == nil {
		m.PlatformApplications = make(map[string]*PlatformApplication)
	}

	if m.PlatformEndpoints == nil {
		m.PlatformEndpoints = make(map[string]*PlatformEndpoint)
	}

	if m.OptedOutPhoneNumbers == nil {
		m.OptedOutPhoneNumbers = make(map[string]struct{})
	}

	for _, topic := range m.Topics {
		if topic != nil && topic.Subscriptions == nil {
			topic.Subscriptions = make(map[string]*Subscription)
		}
	}

	for _, endpoint := range m.PlatformEndpoints {
		if endpoint != nil && endpoint.Attributes == nil {
			endpoint.Attributes = make(map[string]string)
		}
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "sns", m.MarshalJSON)
}

// Close stops the deliveries to http and https endpoints and saves the storage
// state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	m.http.close()

	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "sns", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// SetSQSPublisher sets the SQS publisher for SNS to SQS integration.
func (m *MemoryStorage) SetSQSPublisher(publisher SQSPublisher) {
	m.SqsPublisher = publisher
}

// SetLambdaInvoker sets the invoker used to deliver notifications to
// lambda-protocol subscriptions. It is never persisted.
func (m *MemoryStorage) SetLambdaInvoker(invoker LambdaInvoker) {
	m.lambdaInvoker = invoker
}

// CreateTopic creates a new topic.
func (m *MemoryStorage) CreateTopic(_ context.Context, name string, attributes map[string]string, tags []Tag) (*Topic, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !isValidTopicName(name) {
		return nil, &TopicError{
			Code:    "InvalidParameter",
			Message: "Topic name contains invalid characters",
		}
	}

	arn := m.buildTopicARN(name)

	// Creating a topic that exists returns it, unless it is asked to differ.
	if topic, exists := m.Topics[arn]; exists {
		if err := checkExistingTopic(topic, m.Tags[arn], attributes, tags); err != nil {
			return nil, err
		}

		return topic, nil
	}

	topic := &Topic{
		ARN:           arn,
		Name:          name,
		CreatedTime:   time.Now(),
		Attributes:    attributes,
		Subscriptions: make(map[string]*Subscription),
	}

	if len(tags) > 0 {
		m.Tags[arn] = tags
	}

	if attributes != nil {
		if displayName, ok := attributes[attrDisplayName]; ok {
			topic.DisplayName = displayName
		}
	}

	m.Topics[arn] = topic

	m.saveLocked()

	return topic, nil
}

// GetTopic returns the topic with the given ARN, or NotFound.
func (m *MemoryStorage) GetTopic(_ context.Context, topicARN string) (*Topic, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return nil, &TopicError{Code: errNotFound, Message: "Topic does not exist: " + topicARN}
	}

	return topic, nil
}

// SetTopicAttribute writes name=value into the topic's attribute map.
//
// AWS exposes a small set of mutable topic attributes via SetTopicAttributes
// (DisplayName, Policy, DeliveryPolicy, plus the *FeedbackRoleArn and
// *FeedbackSampleRate families). kumo does not enforce or validate any of
// them; we just persist the write so subsequent GetTopicAttributes reflects
// it. The DisplayName field on the topic is also updated so existing code
// paths that read it directly stay consistent.
func (m *MemoryStorage) SetTopicAttribute(_ context.Context, topicARN, name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return &TopicError{Code: errNotFound, Message: "Topic does not exist: " + topicARN}
	}

	if topic.Attributes == nil {
		topic.Attributes = make(map[string]string)
	}

	topic.Attributes[name] = value

	if name == attrDisplayName {
		topic.DisplayName = value
	}

	m.saveLocked()

	return nil
}

// DeleteTopic deletes a topic.
func (m *MemoryStorage) DeleteTopic(_ context.Context, topicARN string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Topic does not exist: %s", topicARN),
		}
	}

	for subARN := range topic.Subscriptions {
		delete(m.Subscriptions, subARN)
	}

	for subARN, deactivated := range m.Deactivated {
		if deactivated.TopicARN == topicARN {
			delete(m.Deactivated, subARN)
		}
	}

	delete(m.Topics, topicARN)
	delete(m.Tags, topicARN)

	m.saveLocked()

	return nil
}

// checkTaggableLocked fails unless the ARN is of a topic, the one SNS resource
// that carries tags. The caller must hold the lock.
func (m *MemoryStorage) checkTaggableLocked(resourceArn string) error {
	if _, ok := m.Topics[resourceArn]; !ok {
		return &TopicError{Code: errResourceNotFound, Message: "Resource does not exist"}
	}

	return nil
}

// ListTagsForResource returns the tags for a given resource ARN.
func (m *MemoryStorage) ListTagsForResource(_ context.Context, resourceArn string) ([]Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if err := m.checkTaggableLocked(resourceArn); err != nil {
		return nil, err
	}

	tags, ok := m.Tags[resourceArn]
	if !ok {
		return []Tag{}, nil
	}

	result := make([]Tag, len(tags))
	copy(result, tags)

	return result, nil
}

// TagResource adds or overwrites tags on a resource ARN.
func (m *MemoryStorage) TagResource(_ context.Context, resourceArn string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkTaggableLocked(resourceArn); err != nil {
		return err
	}

	existing := m.Tags[resourceArn]

	for _, tag := range tags {
		replaced := false

		for i, e := range existing {
			if e.Key == tag.Key {
				existing[i] = tag
				replaced = true

				break
			}
		}

		if !replaced {
			existing = append(existing, tag)
		}
	}

	m.Tags[resourceArn] = existing

	m.saveLocked()

	return nil
}

// UntagResource removes the given tag keys from a resource ARN.
func (m *MemoryStorage) UntagResource(_ context.Context, resourceArn string, tagKeys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkTaggableLocked(resourceArn); err != nil {
		return err
	}

	existing, exists := m.Tags[resourceArn]
	if !exists {
		return nil
	}

	remove := make(map[string]struct{}, len(tagKeys))
	for _, k := range tagKeys {
		remove[k] = struct{}{}
	}

	remaining := make([]Tag, 0, len(existing))

	for _, tag := range existing {
		if _, drop := remove[tag.Key]; drop {
			continue
		}

		remaining = append(remaining, tag)
	}

	if len(remaining) == 0 {
		delete(m.Tags, resourceArn)
	} else {
		m.Tags[resourceArn] = remaining
	}

	m.saveLocked()

	return nil
}

// ListTopics returns all topics.
func (m *MemoryStorage) ListTopics(_ context.Context, nextToken string) ([]*Topic, string, error) {
	if err := checkNextToken(nextToken, isTopicToken); err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	allTopics := make([]*Topic, 0, len(m.Topics))
	for _, topic := range m.Topics {
		allTopics = append(allTopics, topic)
	}

	sort.Slice(allTopics, func(i, j int) bool {
		return allTopics[i].ARN < allTopics[j].ARN
	})

	maxResults := 100
	startIdx := indexFrom(allTopics, func(t *Topic) string { return t.ARN }, nextToken)

	endIdx := min(startIdx+maxResults, len(allTopics))
	result := allTopics[startIdx:endIdx]

	var newNextToken string
	if endIdx < len(allTopics) {
		newNextToken = allTopics[endIdx].ARN
	}

	return result, newNextToken, nil
}

// Subscribe creates a subscription.
//
// A subscription to an http or https endpoint starts pending (see
// awaitsConfirmation): SNS posts a SubscriptionConfirmation to the endpoint,
// and nothing else until the endpoint confirms it with ConfirmSubscription.
func (m *MemoryStorage) Subscribe(_ context.Context, topicARN, protocol, endpoint string, attributes map[string]string) (*Subscription, error) {
	subscription, created, err := m.createSubscription(topicARN, protocol, endpoint, attributes)
	if err != nil {
		return nil, err
	}

	if created.PendingConfirmation {
		m.deliverConfirmation(created)
	}

	return subscription, nil
}

// awaitsConfirmation reports whether a new subscription of protocol is pending
// until its endpoint confirms it.
func awaitsConfirmation(protocol string) bool {
	return protocol == protocolHTTP || protocol == protocolHTTPS
}

// createSubscription stores a new subscription. It returns the stored
// subscription and a snapshot of it as created, which stays valid while the
// subscription is confirmed.
func (m *MemoryStorage) createSubscription(topicARN, protocol, endpoint string, attributes map[string]string) (stored, created *Subscription, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return nil, nil, &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Topic does not exist: %s", topicARN),
		}
	}

	validProtocols := map[string]bool{
		protocolHTTP: true, protocolHTTPS: true, "email": true, "email-json": true,
		"sms": true, protocolSQS: true, "application": true, protocolLambda: true,
		"firehose": true,
	}

	if !validProtocols[protocol] {
		return nil, nil, &TopicError{
			Code:    "InvalidParameter",
			Message: fmt.Sprintf("Invalid parameter: Protocol %s is not supported", protocol),
		}
	}

	if policy := attributes[subscriptionAttrRedrivePolicy]; policy != "" {
		if err := validateRedrivePolicy(topicARN, policy); err != nil {
			return nil, nil, err
		}
	}

	subscriptionARN := m.buildSubscriptionARN(topicARN)

	subscription := &Subscription{
		ARN:                    subscriptionARN,
		TopicARN:               topicARN,
		Protocol:               protocol,
		Endpoint:               endpoint,
		Owner:                  service.AccountID(),
		SubscriptionAttributes: attributes,
	}

	// For SQS and Lambda protocols, auto-confirm.
	if protocol == protocolSQS || protocol == protocolLambda {
		subscription.ConfirmationWasAuthenticated = true
	}

	subscription.PendingConfirmation = awaitsConfirmation(protocol)

	m.Subscriptions[subscriptionARN] = subscription
	topic.Subscriptions[subscriptionARN] = subscription

	m.saveLocked()

	created = subscription.snapshot()

	return subscription, created, nil
}

// GetSubscription returns a subscription by ARN.
//
// The result is a snapshot taken under the lock, attributes included, so it
// can be read while other requests update the stored subscription.
func (m *MemoryStorage) GetSubscription(_ context.Context, subscriptionARN string) (*Subscription, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	subscription, exists := m.Subscriptions[subscriptionARN]
	if !exists {
		return nil, &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Subscription does not exist: %s", subscriptionARN),
		}
	}

	return subscription.snapshot(), nil
}

// snapshot returns a copy of the subscription that shares no map with it. The
// caller must hold the lock that guards the subscription.
func (s *Subscription) snapshot() *Subscription {
	clone := *s
	clone.SubscriptionAttributes = maps.Clone(s.SubscriptionAttributes)

	return &clone
}

// SetSubscriptionAttribute sets a single attribute on a subscription.
func (m *MemoryStorage) SetSubscriptionAttribute(_ context.Context, subscriptionARN, name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	subscription, exists := m.Subscriptions[subscriptionARN]
	if !exists {
		return &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Subscription does not exist: %s", subscriptionARN),
		}
	}

	if subscription.SubscriptionAttributes == nil {
		subscription.SubscriptionAttributes = make(map[string]string)
	}

	switch {
	// An empty RedrivePolicy takes the dead-letter queue away.
	case name == subscriptionAttrRedrivePolicy && value == "":
		delete(subscription.SubscriptionAttributes, name)
	case name == subscriptionAttrRedrivePolicy:
		if err := validateRedrivePolicy(subscription.TopicARN, value); err != nil {
			return err
		}

		subscription.SubscriptionAttributes[name] = value
	default:
		subscription.SubscriptionAttributes[name] = value
	}

	m.saveLocked()

	return nil
}

// Unsubscribe removes a subscription.
func (m *MemoryStorage) Unsubscribe(_ context.Context, subscriptionARN string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	subscription, exists := m.Subscriptions[subscriptionARN]
	if !exists {
		return &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Subscription does not exist: %s", subscriptionARN),
		}
	}

	m.removeSubscriptionLocked(subscription)

	m.saveLocked()

	return nil
}

// removeSubscriptionLocked drops the subscription from the storage and from its
// topic. The caller must hold the write lock.
func (m *MemoryStorage) removeSubscriptionLocked(subscription *Subscription) {
	if topic, exists := m.Topics[subscription.TopicARN]; exists {
		delete(topic.Subscriptions, subscription.ARN)
	}

	delete(m.Subscriptions, subscription.ARN)
}

// SubscriptionCounts counts the confirmed and pending subscriptions the topic
// holds.
func (m *MemoryStorage) SubscriptionCounts(_ context.Context, topicARN string) (SubscriptionCounts, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if _, exists := m.Topics[topicARN]; !exists {
		return SubscriptionCounts{}, &TopicError{Code: errNotFound, Message: "Topic does not exist: " + topicARN}
	}

	var counts SubscriptionCounts

	for _, subscription := range m.Subscriptions {
		if subscription.TopicARN != topicARN {
			continue
		}

		if subscription.PendingConfirmation {
			counts.Pending++
		} else {
			counts.Confirmed++
		}
	}

	return counts, nil
}

// Publish publishes a message to a topic.
// Publish fans a message out to the topic's subscribers. Like SNS, it
// validates a json-structured body before it looks the topic up, so a
// malformed body is reported even when the topic does not exist.
func (m *MemoryStorage) Publish(ctx context.Context, topicARN, message, messageStructure, subject, messageGroupID, messageDeduplicationID string, attributes map[string]MessageAttribute) (string, error) {
	messages, err := messagesForStructure(message, messageStructure)
	if err != nil {
		return "", err
	}

	m.mu.RLock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		m.mu.RUnlock()

		return "", &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Topic does not exist: %s", topicARN),
		}
	}

	// Snapshot subscriptions while holding read lock, so delivery reads their
	// attributes without racing SetSubscriptionAttribute.
	subscriptions := make([]*Subscription, 0, len(topic.Subscriptions))
	for _, sub := range topic.Subscriptions {
		subscriptions = append(subscriptions, sub.snapshot())
	}

	if messageDeduplicationID == "" {
		messageDeduplicationID = contentDeduplicationID(topic.Attributes, message)
	}
	m.mu.RUnlock()

	messageID := uuid.New().String()

	// Deliver to all subscriptions.
	for _, sub := range subscriptions {
		if err := m.deliverMessage(ctx, sub, messages, subject, messageID, messageGroupID, messageDeduplicationID, attributes); err != nil {
			slog.Error("sns: failed to deliver to subscription",
				"endpoint", sub.Endpoint,
				"protocol", sub.Protocol,
				"topicArn", sub.TopicARN,
				"error", err,
			)

			continue
		}
	}

	return messageID, nil
}

// contentDeduplicationID returns the deduplication ID a FIFO topic with
// ContentBasedDeduplication gives a message published without one, or "" for
// any other topic. The subscribed queues get it, whether or not they make IDs
// of their own.
// See https://docs.aws.amazon.com/sns/latest/dg/fifo-message-dedup.html
func contentDeduplicationID(topicAttributes map[string]string, message string) string {
	if topicAttributes[attrFifoTopic] != attrValueTrue || topicAttributes[attrContentDedup] != attrValueTrue {
		return ""
	}

	hash := sha256.Sum256([]byte(message))

	return hex.EncodeToString(hash[:])
}

// matchesFilterPolicy checks whether the given message attributes satisfy the
// subscription's FilterPolicy.  A FilterPolicy is a JSON object whose keys
// are attribute names and whose values are arrays of allowed values.
//
// AWS supports several filter policy operators (exact match, prefix,
// anything-but, numeric, exists, etc.).  This implementation covers:
//   - exact string match  (e.g. ["billing"])
//   - "exists": true/false
//   - "prefix"
//   - "anything-but"  (string list)
//
// If the subscription has no FilterPolicy, all messages match.
func matchesFilterPolicy(filterPolicyJSON string, attributes map[string]MessageAttribute) bool {
	if filterPolicyJSON == "" {
		return true
	}

	var policy map[string][]json.RawMessage
	if err := json.Unmarshal([]byte(filterPolicyJSON), &policy); err != nil {
		// Malformed policy -- deliver to be safe (same as AWS fallback).
		return true
	}

	// Every key in the policy must match at least one condition in its array.
	for key, conditions := range policy {
		attr, exists := attributes[key]

		if !matchesConditions(conditions, attr.StringValue, exists) {
			return false
		}
	}

	return true
}

// matchesConditions evaluates a single filter-policy key's condition array.
// The attribute must satisfy at least one condition in the array.
func matchesConditions(conditions []json.RawMessage, value string, exists bool) bool {
	for _, raw := range conditions {
		if matchesSingleCondition(raw, value, exists) {
			return true
		}
	}

	return false
}

// matchesSingleCondition checks one condition entry.  It can be a plain
// string (exact match) or an object with an operator key.
func matchesSingleCondition(raw json.RawMessage, value string, exists bool) bool {
	// Try plain string (exact match).
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return exists && value == s
	}

	// Try number (exact numeric match against StringValue).
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		return exists && value == n.String()
	}

	// Try boolean -- the only useful boolean in a condition array is
	// a bare true/false which AWS does not actually support at the
	// top level (it needs {"exists": true/false}), but handle it
	// gracefully.
	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		if b {
			return exists
		}

		return !exists
	}

	// Try object (operator form).
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false
	}

	return matchesOperator(obj, value, exists)
}

// matchesOperator handles object-form conditions like {"exists": true},
// {"prefix": "pay"}, {"anything-but": ["x"]}.
//
// matchesOperator evaluates a single SNS filter-policy operator object. Each
// operator returns (result, matched); an unparseable operator value is treated
// as not-matched so evaluation falls through, preserving the original behavior.
func matchesOperator(obj map[string]json.RawMessage, value string, exists bool) bool {
	if result, matched := matchExists(obj, exists); matched {
		return result
	}

	if result, matched := matchPrefix(obj, value, exists); matched {
		return result
	}

	if result, matched := matchAnythingBut(obj, value, exists); matched {
		return result
	}

	return false
}

// matchExists handles {"exists": true/false}.
func matchExists(obj map[string]json.RawMessage, exists bool) (bool, bool) {
	raw, ok := obj["exists"]
	if !ok {
		return false, false
	}

	var want bool
	if err := json.Unmarshal(raw, &want); err != nil {
		return false, false
	}

	return want == exists, true
}

// matchPrefix handles {"prefix": "val"}.
func matchPrefix(obj map[string]json.RawMessage, value string, exists bool) (bool, bool) {
	raw, ok := obj["prefix"]
	if !ok {
		return false, false
	}

	var prefix string
	if err := json.Unmarshal(raw, &prefix); err != nil {
		return false, false
	}

	return exists && strings.HasPrefix(value, prefix), true
}

// matchAnythingBut handles {"anything-but": ["v1",...]} or {"anything-but": "v1"}.
func matchAnythingBut(obj map[string]json.RawMessage, value string, exists bool) (bool, bool) {
	raw, ok := obj["anything-but"]
	if !ok {
		return false, false
	}

	if !exists {
		return false, true
	}

	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		for _, deny := range arr {
			if value == deny {
				return false, true
			}
		}

		return true, true
	}

	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return value != single, true
	}

	return false, false
}

// deliverMessage delivers the subscription's protocol entry of messages to a
// subscription.
func (m *MemoryStorage) deliverMessage(ctx context.Context, sub *Subscription, messages protocolMessages, subject, messageID, messageGroupID, messageDeduplicationID string, attributes map[string]MessageAttribute) error {
	if sub.PendingConfirmation {
		return nil
	}

	if sub.SubscriptionAttributes != nil {
		if fp, ok := sub.SubscriptionAttributes["FilterPolicy"]; ok {
			if !matchesFilterPolicy(fp, attributes) {
				return nil
			}
		}
	}

	message := messages.forProtocol(sub.Protocol)
	redrive := m.redriver(ctx, sub, subject, messageID, messageGroupID, messageDeduplicationID, attributes)

	var err error

	switch sub.Protocol {
	case protocolSQS:
		err = m.deliverToSQS(ctx, sub, message, subject, messageID, messageGroupID, messageDeduplicationID, attributes)
	case protocolLambda:
		err = m.deliverToLambda(ctx, sub, message, subject, messageID, attributes)
	case protocolHTTP, protocolHTTPS:
		// The POSTs happen later, and the message is moved once they are given up.
		return m.deliverToHTTP(sub, message, subject, messageID, attributes, redrive)
	}

	// Other protocols are not implemented.
	if err != nil && redrive != nil {
		redrive(queueBody(sub, message, subject, messageID, attributes))
	}

	return err
}

// deliverToSQS delivers a message to an sqs-protocol subscription. It
// builds the message body (raw or enveloped, depending on the
// subscription's RawMessageDelivery attribute) and the SQS message
// attributes, then hands both to the configured SQSPublisher.
func (m *MemoryStorage) deliverToSQS(ctx context.Context, sub *Subscription, message, subject, messageID, messageGroupID, messageDeduplicationID string, attributes map[string]MessageAttribute) error {
	if m.SqsPublisher == nil {
		return nil
	}

	body := queueBody(sub, message, subject, messageID, attributes)
	attrs := sqsDeliveryAttributes(messageID, subject, attributes, isRawMessageDelivery(sub))

	if err := m.SqsPublisher.PublishToSQS(ctx, sub.Endpoint, body, messageGroupID, messageDeduplicationID, attrs); err != nil {
		return fmt.Errorf("failed to publish to SQS: %w", err)
	}

	return nil
}

// sqsDeliveryAttributes builds the SQS message attributes for a delivery.
// MessageId (and Subject, when non-empty) are always included for
// backward compatibility with kumo's existing behavior. When raw is true,
// the publisher-supplied attributes are merged in by presence (not by
// value) so that Number/Binary attributes and empty StringValues are
// still forwarded; a missing DataType defaults to "String". Envelope-mode
// deliveries already carry attributes inside the JSON body, so they are
// not duplicated as SQS attributes.
func sqsDeliveryAttributes(messageID, subject string, attributes map[string]MessageAttribute, raw bool) map[string]MessageAttribute {
	attrs := map[string]MessageAttribute{
		"MessageId": {DataType: dataTypeString, StringValue: messageID},
	}
	if subject != "" {
		attrs["Subject"] = MessageAttribute{DataType: dataTypeString, StringValue: subject}
	}

	if !raw {
		return attrs
	}

	for name, attr := range attributes {
		if _, exists := attrs[name]; exists {
			continue
		}

		if attr.DataType == "" {
			attr.DataType = dataTypeString
		}

		attrs[name] = attr
	}

	return attrs
}

// isRawMessageDelivery checks whether the subscription has RawMessageDelivery enabled.
func isRawMessageDelivery(sub *Subscription) bool {
	if sub.SubscriptionAttributes == nil {
		return false
	}

	return sub.SubscriptionAttributes[subscriptionAttrRawMessageDelivery] == "true"
}

// buildSNSNotificationEnvelope wraps a message in the SNS notification JSON
// envelope that AWS sends to SQS when RawMessageDelivery is not enabled.
func buildSNSNotificationEnvelope(sub *Subscription, message, subject, messageID string, attributes map[string]MessageAttribute) string {
	now := time.Now().UTC().Format(time.RFC3339)

	envelope := snsNotificationEnvelope{
		Type:             snsNotificationType,
		MessageID:        messageID,
		TopicArn:         sub.TopicARN,
		Message:          message,
		Timestamp:        now,
		SignatureVersion: signatureVersion,
		Signature:        signaturePlaceholder,
		SigningCertURL:   signingCertURLPlaceholder,
		UnsubscribeURL:   unsubscribeURL(sub.ARN),
	}

	if subject != "" {
		envelope.Subject = subject
	}

	if len(attributes) > 0 {
		envelope.MessageAttributes = make(map[string]snsNotificationAttribute, len(attributes))
		for k, v := range attributes {
			envelope.MessageAttributes[k] = snsNotificationAttribute{
				Type:  v.DataType,
				Value: v.StringValue,
			}
		}
	}

	data, err := json.Marshal(envelope)
	if err != nil {
		// Fallback to raw message if marshaling fails.
		return message
	}

	return string(data)
}

// ListSubscriptions returns all subscriptions.
func (m *MemoryStorage) ListSubscriptions(_ context.Context, nextToken string) ([]*Subscription, string, error) {
	if err := checkNextToken(nextToken, isSubscriptionToken); err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	allSubs := make([]*Subscription, 0, len(m.Subscriptions))
	for _, sub := range m.Subscriptions {
		allSubs = append(allSubs, sub.snapshot())
	}

	sort.Slice(allSubs, func(i, j int) bool {
		return allSubs[i].ARN < allSubs[j].ARN
	})

	maxResults := 100
	startIdx := indexFrom(allSubs, func(s *Subscription) string { return s.ARN }, nextToken)

	endIdx := min(startIdx+maxResults, len(allSubs))
	result := allSubs[startIdx:endIdx]

	var newNextToken string
	if endIdx < len(allSubs) {
		newNextToken = allSubs[endIdx].ARN
	}

	return result, newNextToken, nil
}

// ListSubscriptionsByTopic returns subscriptions for a specific topic.
func (m *MemoryStorage) ListSubscriptionsByTopic(_ context.Context, topicARN, nextToken string) ([]*Subscription, string, error) {
	// A subscription ARN repeats the name of its topic.
	name, _ := snsResource(topicARN)
	if err := checkNextToken(nextToken, underResource(name+":")); err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return nil, "", &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Topic does not exist: %s", topicARN),
		}
	}

	allSubs := make([]*Subscription, 0, len(topic.Subscriptions))
	for _, sub := range topic.Subscriptions {
		allSubs = append(allSubs, sub.snapshot())
	}

	sort.Slice(allSubs, func(i, j int) bool {
		return allSubs[i].ARN < allSubs[j].ARN
	})

	maxResults := 100
	startIdx := indexFrom(allSubs, func(s *Subscription) string { return s.ARN }, nextToken)

	endIdx := min(startIdx+maxResults, len(allSubs))
	result := allSubs[startIdx:endIdx]

	var newNextToken string
	if endIdx < len(allSubs) {
		newNextToken = allSubs[endIdx].ARN
	}

	return result, newNextToken, nil
}

// indexFrom returns where the page of nextToken starts in items sorted by key:
// at the token, or where it would be once its item is deleted.
func indexFrom[T any](items []T, key func(T) string, nextToken string) int {
	return sort.Search(len(items), func(i int) bool { return key(items[i]) >= nextToken })
}

func isValidTopicName(name string) bool {
	return awsname.IsValidMessagingResource(name, 256)
}

// buildTopicARN builds an ARN for a topic.
func (m *MemoryStorage) buildTopicARN(name string) string {
	return fmt.Sprintf("arn:aws:sns:%s:%s:%s", defaultRegion, service.AccountID(), name)
}

// buildSubscriptionARN builds an ARN for a subscription.
func (m *MemoryStorage) buildSubscriptionARN(topicARN string) string {
	parts := strings.Split(topicARN, ":")
	topicName := parts[len(parts)-1]

	return fmt.Sprintf("arn:aws:sns:%s:%s:%s:%s",
		defaultRegion, service.AccountID(), topicName, uuid.New().String())
}
