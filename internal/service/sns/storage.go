package sns

import (
	"cmp"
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

	protocolEmail       = "email"
	protocolEmailJSON   = "email-json"
	protocolSMS         = "sms"
	protocolApplication = "application"
	protocolFirehose    = "firehose"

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
	PublishSMS(ctx context.Context, phoneNumber string, message *PublishBatchEntry) (*PublishResult, error)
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

	m.relinkSubscriptionsLocked()

	for _, endpoint := range m.PlatformEndpoints {
		if endpoint != nil && endpoint.Attributes == nil {
			endpoint.Attributes = make(map[string]string)
		}
	}

	return nil
}

// relinkSubscriptionsLocked makes the ARN map and the topics share one object
// per subscription, as they do before a snapshot gives each a copy of its own.
// The copy by ARN wins, and a subscription that only one side lists is kept.
func (m *MemoryStorage) relinkSubscriptionsLocked() {
	for _, topic := range m.Topics {
		if topic == nil {
			continue
		}

		for arn, sub := range topic.Subscriptions {
			if _, ok := m.Subscriptions[arn]; !ok {
				m.Subscriptions[arn] = sub
			}
		}

		topic.Subscriptions = make(map[string]*Subscription)
	}

	for arn, sub := range m.Subscriptions {
		if sub == nil {
			delete(m.Subscriptions, arn)

			continue
		}

		if topic := m.Topics[sub.TopicARN]; topic != nil {
			topic.Subscriptions[arn] = sub
		}
	}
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

	// Checked before anything is stored: a refused request leaves no topic.
	if err := checkAttributes(topicAttributeRules, attributes); err != nil {
		return nil, err
	}

	if err := checkTopicKind(name, attributes); err != nil {
		return nil, err
	}

	tags, err := mergeTags(nil, tags)
	if err != nil {
		return nil, err
	}

	// Creating a topic that exists returns it, unless it is asked to differ.
	if topic, exists := m.Topics[arn]; exists {
		if err := checkExistingTopic(topic, m.Tags[arn], attributes, tags); err != nil {
			return nil, err
		}

		return topic.snapshot(), nil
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

	return topic.snapshot(), nil
}

// snapshot returns a copy of a topic that can be read while other requests
// update the stored one. It carries neither the subscriptions, which have reads
// of their own, nor the deduplication state.
func (t *Topic) snapshot() *Topic {
	clone := *t
	clone.Attributes = maps.Clone(t.Attributes)
	clone.Subscriptions = nil
	clone.Deduplications = nil

	return &clone
}

// GetTopic returns the topic with the given ARN, or NotFound.
func (m *MemoryStorage) GetTopic(_ context.Context, topicARN string) (*Topic, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return nil, &TopicError{Code: errNotFound, Message: "Topic does not exist: " + topicARN}
	}

	return topic.snapshot(), nil
}

// SetTopicAttribute writes name=value into the topic's attribute map.
//
// A name a topic does not have, or a value outside its range, is refused. So
// is FifoTopic, which only CreateTopic sets. The DisplayName field on the topic
// is updated along with its attribute.
func (m *MemoryStorage) SetTopicAttribute(_ context.Context, topicARN, name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return &TopicError{Code: errNotFound, Message: "Topic does not exist: " + topicARN}
	}

	settable := maps.Clone(topicAttributeRules)
	delete(settable, attrFifoTopic)

	value, err := checkAttribute(settable, name, value)
	if err != nil {
		return err
	}

	if name == attrContentDedup {
		if err := checkContentDeduplication(topic.Attributes[attrFifoTopic] == attrValueTrue, value); err != nil {
			return err
		}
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
		// DeleteTopic is idempotent, so only a name that no topic can have is
		// refused. See https://docs.aws.amazon.com/sns/latest/api/API_DeleteTopic.html
		if !isTopicARN(topicARN) {
			return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: TopicArn"}
		}

		return nil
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

	merged, err := mergeTags(existing, tags)
	if err != nil {
		return err
	}

	m.Tags[resourceArn] = merged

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
		allTopics = append(allTopics, topic.snapshot())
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

// Subscribe creates a subscription, or returns the one the topic has for the
// protocol and endpoint. The result is a snapshot.
//
// A subscription to an http or https endpoint starts pending (see
// awaitsConfirmation): SNS posts a SubscriptionConfirmation to the endpoint,
// and nothing else until the endpoint confirms it with ConfirmSubscription.
// Subscribing again while it is pending posts another one.
func (m *MemoryStorage) Subscribe(_ context.Context, topicARN, protocol, endpoint string, attributes map[string]string) (*Subscription, error) {
	subscription, err := m.createSubscription(topicARN, protocol, endpoint, attributes)
	if err != nil {
		return nil, err
	}

	if subscription.PendingConfirmation {
		m.deliverConfirmation(subscription)
	}

	return subscription, nil
}

// awaitsConfirmation reports whether a new subscription of protocol is pending
// until its endpoint confirms it.
func awaitsConfirmation(protocol string) bool {
	return protocol == protocolHTTP || protocol == protocolHTTPS
}

// checkSubscriptionRequest refuses a protocol, endpoint or attributes that no
// subscription of the topic can have.
func checkSubscriptionRequest(topic *Topic, protocol, endpoint string, attributes map[string]string) error {
	if err := checkEndpoint(protocol, endpoint); err != nil {
		return err
	}

	// A FIFO topic keeps its order only into queues.
	// See https://docs.aws.amazon.com/sns/latest/dg/sns-fifo-topics.html
	if topic.Attributes[attrFifoTopic] == attrValueTrue && protocol != protocolSQS {
		return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Invalid protocol type: " + protocol}
	}

	if err := checkAttributes(subscriptionAttributeRules, attributes); err != nil {
		return err
	}

	if policy := attributes[subscriptionAttrRedrivePolicy]; policy != "" {
		if err := validateRedrivePolicy(topic.ARN, policy); err != nil {
			return err
		}
	}

	return validateFilterAttributes(inAttributesMember, attributes)
}

// createSubscription stores a subscription unless the topic has it, and
// returns a snapshot, which stays valid while the subscription is confirmed.
func (m *MemoryStorage) createSubscription(topicARN, protocol, endpoint string, attributes map[string]string) (*Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return nil, &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Topic does not exist: %s", topicARN),
		}
	}

	if err := checkSubscriptionRequest(topic, protocol, endpoint, attributes); err != nil {
		return nil, err
	}

	if existing := m.findSubscriptionLocked(topicARN, protocol, endpoint); existing != nil {
		if err := checkResubscribe(existing, attributes); err != nil {
			return nil, err
		}

		return existing.snapshot(), nil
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

	return subscription.snapshot(), nil
}

// findSubscriptionLocked returns the subscription of a topic for a protocol and
// endpoint, or nil.
func (m *MemoryStorage) findSubscriptionLocked(topicARN, protocol, endpoint string) *Subscription {
	for _, sub := range m.Subscriptions {
		if sub.TopicARN == topicARN && sub.Protocol == protocol && sub.Endpoint == endpoint {
			return sub
		}
	}

	return nil
}

// checkResubscribe refuses to subscribe an endpoint again with attributes that
// differ from what its subscription holds. A request without attributes asks
// for no change.
func checkResubscribe(existing *Subscription, attributes map[string]string) error {
	// What a subscription that does not hold an attribute has.
	defaults := map[string]string{
		subscriptionAttrRawMessageDelivery: "false",
		subscriptionAttrFilterPolicyScope:  filterScopeAttributes,
	}

	for name, value := range attributes {
		if cmp.Or(value, defaults[name]) != cmp.Or(existing.SubscriptionAttributes[name], defaults[name]) {
			return &TopicError{
				Code:    errInvalidParameter,
				Message: "Invalid parameter: Attributes Reason: Subscription already exists with different attributes",
			}
		}
	}

	return nil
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

	value, err := checkAttribute(subscriptionAttributeRules, name, value)
	if err != nil {
		return err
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
	case name == subscriptionAttrFilterPolicy || name == subscriptionAttrFilterPolicyScope:
		changed := maps.Clone(subscription.SubscriptionAttributes)
		changed[name] = value

		if err := validateFilterAttributes(namedAttribute, changed); err != nil {
			return err
		}

		subscription.SubscriptionAttributes = changed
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

// Publish fans a message out to the topic's subscribers. Like SNS, it
// validates a json-structured body before it looks the topic up, so a
// malformed body is reported even when the topic does not exist.
//
// It is how other services notify a topic. The checks and the FIFO
// deduplication of the Publish API are PublishMessage's.
func (m *MemoryStorage) Publish(ctx context.Context, topicARN, message, messageStructure, subject, messageGroupID, messageDeduplicationID string, attributes map[string]MessageAttribute) (string, error) {
	messages, err := messagesForStructure(message, messageStructure)
	if err != nil {
		return "", err
	}

	messageID := uuid.New().String()

	if fault := m.fanOut(ctx, topicARN, messageID, messages, &PublishBatchEntry{
		Message:                message,
		Subject:                subject,
		MessageGroupID:         messageGroupID,
		MessageDeduplicationID: messageDeduplicationID,
		MessageAttributes:      attributes,
	}); fault != nil {
		return "", fault
	}

	return messageID, nil
}

// fanOut delivers a message to the subscribers of a topic. A failed delivery is
// logged and does not fail the publish.
func (m *MemoryStorage) fanOut(ctx context.Context, topicARN, messageID string, messages protocolMessages, entry *PublishBatchEntry) *TopicError {
	m.mu.RLock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		m.mu.RUnlock()

		return &TopicError{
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

	deduplicationID := cmp.Or(entry.MessageDeduplicationID, contentDeduplicationID(topic.Attributes, entry.Message))
	m.mu.RUnlock()

	// Deliver to all subscriptions.
	for _, sub := range subscriptions {
		if err := m.deliverMessage(ctx, sub, messages, entry.Subject, messageID, entry.MessageGroupID, deduplicationID, entry.MessageAttributes); err != nil {
			slog.Error("sns: failed to deliver to subscription",
				"endpoint", sub.Endpoint,
				"protocol", sub.Protocol,
				"topicArn", sub.TopicARN,
				"error", err,
			)

			continue
		}
	}

	return nil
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

// deliverMessage delivers the subscription's protocol entry of messages to a
// subscription.
func (m *MemoryStorage) deliverMessage(ctx context.Context, sub *Subscription, messages protocolMessages, subject, messageID, messageGroupID, messageDeduplicationID string, attributes map[string]MessageAttribute) error {
	if sub.PendingConfirmation {
		return nil
	}

	message := messages.forProtocol(sub.Protocol)
	if !matchesFilterPolicy(sub, message, attributes) {
		return nil
	}

	redrive := m.redriver(ctx, sub, messageID, messageGroupID, messageDeduplicationID, attributes)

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
	attrs := sqsDeliveryAttributes(attributes, isRawMessageDelivery(sub))

	if err := m.SqsPublisher.PublishToSQS(ctx, sub.Endpoint, body, messageGroupID, messageDeduplicationID, attrs); err != nil {
		return fmt.Errorf("failed to publish to SQS: %w", err)
	}

	return nil
}

// sqsDeliveryAttributes returns the SQS message attributes of a delivery. Raw
// delivery forwards those of the publisher, with a missing DataType taken for
// "String". The notification envelope carries them in its body, so a delivery
// of one has none.
// See https://docs.aws.amazon.com/sns/latest/dg/sns-large-payload-raw-message-delivery.html
func sqsDeliveryAttributes(attributes map[string]MessageAttribute, raw bool) map[string]MessageAttribute {
	if !raw {
		return nil
	}

	attrs := make(map[string]MessageAttribute, len(attributes))

	for name, attr := range attributes {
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
	data, err := json.Marshal(buildNotification(sub, message, subject, messageID, attributes))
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

// isTopicARN reports whether arn has the form of a topic ARN.
func isTopicARN(arn string) bool {
	resource, ok := snsResource(arn)

	return ok && resource != "" && !strings.ContainsAny(resource, ":/")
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
