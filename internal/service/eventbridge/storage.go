package eventbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/awsauth"
	"github.com/sivchari/kumo/internal/awsname"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Default event bus name.
const defaultEventBusName = "default"

// maxDeliveredEvents bounds the kumo-specific delivery-verification log so a
// long-running emulator session cannot grow it (and its allocations) forever.
const maxDeliveredEvents = 1000

// Error codes.
const (
	errEventBusNotFound      = "ResourceNotFoundException"
	errEventBusAlreadyExists = "ResourceAlreadyExistsException"
	errRuleNotFound          = "ResourceNotFoundException"
	errInvalidParameter      = "ValidationException"

	msgEventBusNotFound = "Event bus not found"
	msgRuleNotFound     = "Rule not found"
)

// Storage defines the EventBridge storage interface.
type Storage interface {
	// Event Bus operations.
	CreateEventBus(ctx context.Context, req *CreateEventBusRequest) (*EventBus, error)
	DeleteEventBus(ctx context.Context, name string) error
	DescribeEventBus(ctx context.Context, name string) (*EventBus, error)
	ListEventBuses(ctx context.Context, namePrefix string, limit int32, nextToken string) ([]*EventBus, string, error)

	// Rule operations.
	PutRule(ctx context.Context, req *PutRuleRequest) (*Rule, error)
	DeleteRule(ctx context.Context, eventBusName, ruleName string, force bool) error
	DescribeRule(ctx context.Context, eventBusName, ruleName string) (*Rule, error)
	ListRules(ctx context.Context, eventBusName, namePrefix string, limit int32, nextToken string) ([]*Rule, string, error)

	// Target operations.
	PutTargets(ctx context.Context, eventBusName, ruleName string, targets []TargetInput) ([]PutTargetsResultEntry, error)
	RemoveTargets(ctx context.Context, eventBusName, ruleName string, ids []string, force bool) ([]RemoveTargetsResultEntry, error)
	ListTargetsByRule(ctx context.Context, eventBusName, ruleName string, limit int32, nextToken string) ([]*Target, string, error)

	// Event operations.
	PutEvents(ctx context.Context, entries []PutEventsRequestEntry) ([]PutEventsResultEntry, error)
	GetDeliveredEvents(ctx context.Context) []DeliveredEvent

	// Connection operations.
	CreateConnection(ctx context.Context, req *CreateConnectionRequest) (*Connection, error)
	DescribeConnection(ctx context.Context, name string) (*Connection, error)
	DeleteConnection(ctx context.Context, name string) (*Connection, error)

	// API Destination operations.
	CreateAPIDestination(ctx context.Context, req *CreateAPIDestinationRequest) (*APIDestination, error)
	DescribeAPIDestination(ctx context.Context, name string) (*APIDestination, error)
	DeleteAPIDestination(ctx context.Context, name string) error

	// Tag operations.
	ListTagsForResource(ctx context.Context, arn string) ([]Tag, error)
	TagResource(ctx context.Context, arn string, tags []Tag) error
	UntagResource(ctx context.Context, arn string, tagKeys []string) error

	// DispatchAction dispatches the request to the appropriate handler.
	DispatchAction(action string) bool
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// WithBaseURL overrides the base URL for internal service-to-service
// communication; without it the storage follows service.BaseURL.
func WithBaseURL(url string) Option {
	return func(s *MemoryStorage) {
		s.baseURL = url
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu              sync.RWMutex                    `json:"-"`
	EventBuses      map[string]*EventBus            `json:"eventBuses"`
	Rules           map[string]map[string]*Rule     `json:"rules"`
	Targets         map[string]map[string][]*Target `json:"targets"`
	Connections     map[string]*Connection          `json:"connections"`
	APIDestinations map[string]*APIDestination      `json:"apiDestinations"`
	Tags            map[string][]Tag                `json:"tags"`
	DeliveredEvents []DeliveredEvent                `json:"-"`
	region          string
	accountID       string
	dataDir         string
	baseURL         string
	logger          *slog.Logger
	// httpClient is shared across delivery goroutines so the underlying
	// transport can pool connections instead of leaking one per event.
	httpClient *http.Client
	// destinationClient sends the requests to API destinations.
	destinationClient *http.Client
	// throttle bounds the delivery attempts in flight to AWS service targets,
	// and destinationThrottle those to API destinations.
	throttle            *throttle
	destinationThrottle *throttle
	// deliveryCtx is cancelled by Close so in-flight async deliveries
	// (Lambda / SQS / API destination Invokes) abort on shutdown instead
	// of outliving the server.
	deliveryCtx    context.Context //nolint:containedctx // intentional: scopes background goroutines to storage lifetime
	deliveryCancel context.CancelFunc
	// retryCtx is done once deliveries are no longer to wait for a retry: on
	// Drain, and with deliveryCtx on Close.
	retryCtx    context.Context
	stopRetries context.CancelFunc
	// deliveries counts the delivery goroutines still running.
	deliveries service.Group
	// snsPublisher and stateMachineStarter are the in-process hops to the
	// SNS and Step Functions services, installed by the server wiring layer.
	snsPublisher        SNSPublisher
	stateMachineStarter StateMachineStarter
}

// selfURL returns the endpoint used for in-process calls back into kumo.
func (s *MemoryStorage) selfURL() string {
	if s.baseURL != "" {
		return s.baseURL
	}

	return service.BaseURL()
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	ctx, cancel := context.WithCancel(context.Background())
	retryCtx, stopRetries := context.WithCancel(ctx)
	// A context makes its channel on first use, which may be inside a
	// testing/synctest bubble.
	retryCtx.Done()

	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = "us-east-1"
	}

	s := &MemoryStorage{
		destinationClient:   newDestinationClient(),
		EventBuses:          make(map[string]*EventBus),
		Rules:               make(map[string]map[string]*Rule),
		Targets:             make(map[string]map[string][]*Target),
		Connections:         make(map[string]*Connection),
		APIDestinations:     make(map[string]*APIDestination),
		Tags:                make(map[string][]Tag),
		region:              region,
		accountID:           service.AccountID(),
		logger:              slog.New(slog.NewTextHandler(os.Stdout, nil)),
		httpClient:          &http.Client{Timeout: deliveryTimeout, Transport: newDeliveryTransport()},
		throttle:            newThrottle(),
		destinationThrottle: newThrottle(),
		deliveryCtx:         ctx,
		deliveryCancel:      cancel,
		retryCtx:            retryCtx,
		stopRetries:         stopRetries,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "eventbridge", s)
	}

	if _, exists := s.EventBuses[defaultEventBusName]; !exists {
		now := time.Now()
		s.EventBuses[defaultEventBusName] = &EventBus{
			Name:         defaultEventBusName,
			Arn:          fmt.Sprintf("arn:aws:events:%s:%s:event-bus/%s", s.region, s.accountID, defaultEventBusName),
			CreationTime: now,
			LastModified: now,
		}
		s.Rules[defaultEventBusName] = make(map[string]*Rule)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.EventBuses == nil {
		s.EventBuses = make(map[string]*EventBus)
	}

	if s.Rules == nil {
		s.Rules = make(map[string]map[string]*Rule)
	}

	if s.Targets == nil {
		s.Targets = make(map[string]map[string][]*Target)
	}

	if s.Connections == nil {
		s.Connections = make(map[string]*Connection)
	}

	if s.APIDestinations == nil {
		s.APIDestinations = make(map[string]*APIDestination)
	}

	if s.Tags == nil {
		s.Tags = make(map[string][]Tag)
	}

	s.migrateRuleARNs()

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "eventbridge", s.MarshalJSON)
}

// Close stops the deliveries in progress and saves the storage state to disk if
// persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.deliveryCancel != nil {
		s.stopDeliveries()
	}

	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "eventbridge", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateEventBus creates a new event bus.
func (s *MemoryStorage) CreateEventBus(_ context.Context, req *CreateEventBusRequest) (*EventBus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.EventBuses[req.Name]; exists {
		return nil, &ServiceError{Code: errEventBusAlreadyExists, Message: "Event bus already exists"}
	}

	now := time.Now()
	eventBus := &EventBus{
		Name:         req.Name,
		Arn:          fmt.Sprintf("arn:aws:events:%s:%s:event-bus/%s", s.region, s.accountID, req.Name),
		Description:  req.Description,
		CreationTime: now,
		LastModified: now,
	}

	s.EventBuses[req.Name] = eventBus
	s.Rules[req.Name] = make(map[string]*Rule)

	s.saveLocked()

	return eventBus, nil
}

// DeleteEventBus deletes an event bus.
func (s *MemoryStorage) DeleteEventBus(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name == defaultEventBusName {
		return &ServiceError{Code: errInvalidParameter, Message: "Cannot delete the default event bus"}
	}

	if _, exists := s.EventBuses[name]; !exists {
		return &ServiceError{Code: errEventBusNotFound, Message: msgEventBusNotFound}
	}

	delete(s.EventBuses, name)
	delete(s.Rules, name)

	for key := range s.Targets {
		if strings.HasPrefix(key, name+":") {
			delete(s.Targets, key)
		}
	}

	s.saveLocked()

	return nil
}

// DescribeEventBus describes an event bus.
func (s *MemoryStorage) DescribeEventBus(_ context.Context, name string) (*EventBus, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if name == "" {
		name = defaultEventBusName
	}

	eventBus, exists := s.EventBuses[name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: msgEventBusNotFound}
	}

	return eventBus, nil
}

// ListEventBuses lists event buses in name order.
func (s *MemoryStorage) ListEventBuses(_ context.Context, namePrefix string, limit int32, nextToken string) ([]*EventBus, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var eventBuses []*EventBus

	for _, eb := range s.EventBuses {
		if namePrefix == "" || strings.HasPrefix(eb.Name, namePrefix) {
			eventBuses = append(eventBuses, eb)
		}
	}

	return pageByName(eventBuses, func(eb *EventBus) string { return eb.Name }, limit, nextToken,
		"ListEventBuses", namePrefix)
}

// ruleARN returns the ARN of a rule, which names its event bus only when that
// is not the default bus.
func (s *MemoryStorage) ruleARN(eventBusName, ruleName string) string {
	resource := ruleName
	if eventBusName != defaultEventBusName {
		resource = eventBusName + "/" + ruleName
	}

	return fmt.Sprintf("arn:aws:events:%s:%s:rule/%s", s.region, s.accountID, resource)
}

// migrateRuleARNs rewrites the default-bus rule ARNs of a snapshot that names
// the bus in them, and moves the tags of those rules to the new ARNs. Must be
// called under lock.
func (s *MemoryStorage) migrateRuleARNs() {
	for name, rule := range s.Rules[defaultEventBusName] {
		prefix, ok := strings.CutSuffix(rule.Arn, ":rule/"+defaultEventBusName+"/"+name)
		if !ok {
			continue
		}

		arn := prefix + ":rule/" + name

		if tags, tagged := s.Tags[rule.Arn]; tagged {
			s.Tags[arn] = mergeTags(s.Tags[arn], tags)
			delete(s.Tags, rule.Arn)
		}

		rule.Arn = arn
	}
}

// PutRule creates or updates a rule.
func (s *MemoryStorage) PutRule(_ context.Context, req *PutRuleRequest) (*Rule, error) {
	if req.EventPattern == "" && req.ScheduleExpression == "" {
		return nil, &ServiceError{Code: errInvalidParameter, Message: "Parameter(s) EventPattern or ScheduleExpression must be specified."}
	}

	// A rule that only has a schedule has no pattern.
	if req.EventPattern != "" {
		if err := validateEventPattern(req.EventPattern); err != nil {
			return nil, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	eventBusName := req.EventBusName
	if eventBusName == "" {
		eventBusName = defaultEventBusName
	}

	if _, exists := s.EventBuses[eventBusName]; !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: msgEventBusNotFound}
	}

	now := time.Now()
	state := RuleStateEnabled

	if req.State == "DISABLED" {
		state = RuleStateDisabled
	}

	rule := &Rule{
		Name:               req.Name,
		Arn:                s.ruleARN(eventBusName, req.Name),
		EventBusName:       eventBusName,
		EventPattern:       req.EventPattern,
		ScheduleExpression: req.ScheduleExpression,
		State:              state,
		Description:        req.Description,
		RoleArn:            req.RoleArn,
		CreationTime:       now,
		LastModified:       now,
	}

	if s.Rules[eventBusName] == nil {
		s.Rules[eventBusName] = make(map[string]*Rule)
	}

	s.Rules[eventBusName][req.Name] = rule

	if len(req.Tags) > 0 {
		s.Tags[rule.Arn] = req.Tags
	}

	s.saveLocked()

	return rule, nil
}

// DeleteRule deletes a rule.
func (s *MemoryStorage) DeleteRule(_ context.Context, eventBusName, ruleName string, _ bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if eventBusName == "" {
		eventBusName = defaultEventBusName
	}

	rules, exists := s.Rules[eventBusName]
	if !exists {
		return &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	if _, exists := rules[ruleName]; !exists {
		return &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	delete(rules, ruleName)

	targetKey := eventBusName + ":" + ruleName
	delete(s.Targets, targetKey)

	s.saveLocked()

	return nil
}

// DescribeRule describes a rule.
func (s *MemoryStorage) DescribeRule(_ context.Context, eventBusName, ruleName string) (*Rule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if eventBusName == "" {
		eventBusName = defaultEventBusName
	}

	rules, exists := s.Rules[eventBusName]
	if !exists {
		return nil, &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	rule, exists := rules[ruleName]
	if !exists {
		return nil, &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	return rule, nil
}

// ListRules lists rules for an event bus in name order.
func (s *MemoryStorage) ListRules(_ context.Context, eventBusName, namePrefix string, limit int32, nextToken string) ([]*Rule, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if eventBusName == "" {
		eventBusName = defaultEventBusName
	}

	if _, exists := s.EventBuses[eventBusName]; !exists {
		return nil, "", &ServiceError{Code: errEventBusNotFound, Message: msgEventBusNotFound}
	}

	var result []*Rule

	for _, rule := range s.Rules[eventBusName] {
		if namePrefix == "" || strings.HasPrefix(rule.Name, namePrefix) {
			result = append(result, rule)
		}
	}

	return pageByName(result, func(rule *Rule) string { return rule.Name }, limit, nextToken,
		"ListRules", eventBusName, namePrefix)
}

// convertTargetInput converts a TargetInput to a Target.
func convertTargetInput(t *TargetInput) *Target {
	target := &Target{
		ID:             t.ID,
		Arn:            t.Arn,
		RoleArn:        t.RoleArn,
		Input:          t.Input,
		InputPath:      t.InputPath,
		HTTPParameters: t.HTTPParameters,

		SQSParameters:    t.SQSParameters,
		DeadLetterConfig: t.DeadLetterConfig,
		RetryPolicy:      t.RetryPolicy,
	}

	if t.InputTransformer != nil {
		target.InputTransformer = &InputTransformer{
			InputPathsMap: t.InputTransformer.InputPathsMap,
			InputTemplate: t.InputTransformer.InputTemplate,
		}
	}

	return target
}

// PutTargets adds targets to a rule.
func (s *MemoryStorage) PutTargets(_ context.Context, eventBusName, ruleName string, targets []TargetInput) ([]PutTargetsResultEntry, error) {
	if err := validateTargets(targets); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if eventBusName == "" {
		eventBusName = defaultEventBusName
	}

	rules, exists := s.Rules[eventBusName]
	if !exists {
		return nil, &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	if _, exists := rules[ruleName]; !exists {
		return nil, &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	targetKey := eventBusName + ":" + ruleName

	if s.Targets[targetKey] == nil {
		s.Targets[targetKey] = make(map[string][]*Target)
	}

	var failedEntries []PutTargetsResultEntry

	for _, t := range targets {
		target := convertTargetInput(&t)

		// Find and update existing target or add new one.
		found := false
		existingTargets := s.Targets[targetKey][ruleName]

		for i, existing := range existingTargets {
			if existing.ID == t.ID {
				existingTargets[i] = target
				found = true

				break
			}
		}

		if !found {
			s.Targets[targetKey][ruleName] = append(s.Targets[targetKey][ruleName], target)
		}
	}

	s.saveLocked()

	return failedEntries, nil
}

// RemoveTargets removes targets from a rule.
func (s *MemoryStorage) RemoveTargets(_ context.Context, eventBusName, ruleName string, ids []string, _ bool) ([]RemoveTargetsResultEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if eventBusName == "" {
		eventBusName = defaultEventBusName
	}

	targetKey := eventBusName + ":" + ruleName

	var failedEntries []RemoveTargetsResultEntry

	if s.Targets[targetKey] == nil {
		return failedEntries, nil
	}

	existingTargets := s.Targets[targetKey][ruleName]

	var newTargets []*Target

	idsToRemove := make(map[string]bool)
	for _, id := range ids {
		idsToRemove[id] = true
	}

	for _, target := range existingTargets {
		if !idsToRemove[target.ID] {
			newTargets = append(newTargets, target)
		}
	}

	s.Targets[targetKey][ruleName] = newTargets

	s.saveLocked()

	return failedEntries, nil
}

// ListTargetsByRule lists targets for a rule in ID order.
func (s *MemoryStorage) ListTargetsByRule(_ context.Context, eventBusName, ruleName string, limit int32, nextToken string) ([]*Target, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if eventBusName == "" {
		eventBusName = defaultEventBusName
	}

	if _, exists := s.EventBuses[eventBusName]; !exists {
		return nil, "", &ServiceError{Code: errEventBusNotFound, Message: msgEventBusNotFound}
	}

	if _, exists := s.Rules[eventBusName][ruleName]; !exists {
		return nil, "", &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	// Sorting a copy leaves the order the targets are delivered to as it was.
	targets := slices.Clone(s.Targets[eventBusName+":"+ruleName][ruleName])

	return pageByName(targets, func(target *Target) string { return target.ID }, limit, nextToken,
		"ListTargetsByRule", eventBusName, ruleName)
}

// PutEvents puts events to the event bus, matches against rules, and records deliveries.
func (s *MemoryStorage) PutEvents(_ context.Context, entries []PutEventsRequestEntry) ([]PutEventsResultEntry, error) {
	if err := checkEntries(entries); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	results := make([]PutEventsResultEntry, len(entries))
	receivedAt := time.Now()

	for i, entry := range entries {
		if rejected := rejectEntry(&entry); rejected != nil {
			results[i] = *rejected

			continue
		}

		entry.receivedAt = receivedAt
		eventID := uuid.New().String()
		results[i] = PutEventsResultEntry{EventID: eventID}

		eventBusName := entry.EventBusName
		if eventBusName == "" {
			eventBusName = defaultEventBusName
		}

		s.matchAndDeliver(eventID, eventBusName, &entry)
	}

	s.saveLocked()

	return results, nil
}

// matchingRules returns the enabled rules whose pattern matches envelope.
func matchingRules(rules map[string]*Rule, envelope []byte) []*Rule {
	var matched []*Rule

	event := decodeEnvelope(envelope)

	for _, rule := range rules {
		if rule.State == RuleStateEnabled && matchEventPattern(rule.EventPattern, event) {
			matched = append(matched, rule)
		}
	}

	return matched
}

// matchAndDeliver matches an event against rules, records deliveries, and performs HTTP delivery for API destinations. Must be called under lock.
func (s *MemoryStorage) matchAndDeliver(eventID, eventBusName string, entry *PutEventsRequestEntry) {
	rules, exists := s.Rules[eventBusName]
	if !exists {
		return
	}

	// Rules match the envelope that targets receive.
	event := s.buildEventEnvelope(eventID, entry)

	for _, rule := range matchingRules(rules, event) {
		targetKey := eventBusName + ":" + rule.Name
		ruleTargets := s.Targets[targetKey][rule.Name]

		var entryTime string
		if entry.Time != nil {
			entryTime = entry.Time.Format(time.RFC3339)
		}

		for _, target := range ruleTargets {
			s.DeliveredEvents = append(s.DeliveredEvents, DeliveredEvent{
				EventID:      eventID,
				Source:       entry.Source,
				DetailType:   entry.DetailType,
				Detail:       entry.Detail,
				EventBusName: eventBusName,
				RuleName:     rule.Name,
				TargetID:     target.ID,
				TargetArn:    target.Arn,
				Time:         entryTime,
			})

			s.startDelivery(eventBusName, rule, target, event)
		}

		s.trimDeliveredEventsLocked()
	}
}

// trimDeliveredEventsLocked drops the oldest entries beyond the cap.
// Caller must hold s.mu.
func (s *MemoryStorage) trimDeliveredEventsLocked() {
	if excess := len(s.DeliveredEvents) - maxDeliveredEvents; excess > 0 {
		s.DeliveredEvents = append([]DeliveredEvent(nil), s.DeliveredEvents[excess:]...)
	}
}

// eventTime returns the time field of an event: the entry's Time, or else the
// time of the PutEvents call.
func eventTime(entry *PutEventsRequestEntry) string {
	at := entry.receivedAt
	if entry.Time != nil {
		at = entry.Time.Time
	}

	return at.UTC().Format(time.RFC3339)
}

// eventResources returns the resources field of an event, which is an empty
// array rather than null when the entry names none.
func eventResources(entry *PutEventsRequestEntry) []string {
	if entry.Resources == nil {
		return []string{}
	}

	return entry.Resources
}

// targetSender returns the attempt that delivers event to target, or nil when
// kumo only records deliveries to that kind of target. Must be called under
// lock.
func (s *MemoryStorage) targetSender(target *Target, event []byte) func() error {
	payload := buildTargetInput(event, target)
	if payload == nil {
		return nil
	}

	dest := s.resolveAPIDestination(target.Arn)
	publisher, starter := s.snsPublisher, s.stateMachineStarter

	switch {
	case dest != nil:
		return func() error { return s.deliverToHTTP(dest, target, payload) }
	case strings.Contains(target.Arn, ":api-destination/"):
		return func() error {
			return &DeliveryError{Code: ErrorCodeNoResource, Message: "API destination does not exist: " + target.Arn}
		}
	case isSQSArn(target.Arn):
		return func() error { return s.deliverToSQS(target, event, payload) }
	case isLambdaArn(target.Arn):
		return func() error { return s.deliverToLambda(target, payload) }
	case isSNSArn(target.Arn) && publisher != nil:
		return func() error { return s.deliverToSNS(publisher, target, payload) }
	case isStateMachineArn(target.Arn) && starter != nil:
		return func() error { return s.deliverToStateMachine(starter, target, payload) }
	default:
		return nil
	}
}

// buildEventEnvelope builds the CloudWatch Events envelope of an event. A
// Detail that is not JSON is left out of it, and it is nil when the envelope
// cannot be encoded.
func (s *MemoryStorage) buildEventEnvelope(eventID string, entry *PutEventsRequestEntry) []byte {
	payload := map[string]any{
		"version":     "0",
		"id":          eventID,
		"source":      entry.Source,
		"detail-type": entry.DetailType,
		"region":      s.region,
		"account":     s.accountID,
		"time":        eventTime(entry),
		"resources":   eventResources(entry),
	}

	if json.Valid([]byte(entry.Detail)) {
		payload["detail"] = json.RawMessage(entry.Detail)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		s.logger.Error("failed to marshal event payload", "error", err)

		return nil
	}

	return body
}

// buildTargetInput returns what the target receives for an event.
func buildTargetInput(body []byte, target *Target) []byte {
	// A constant Input replaces the event entirely; nothing from the event is
	// passed to the target.
	if target.Input != "" {
		return []byte(target.Input)
	}

	if body == nil {
		return nil
	}

	if target.InputTransformer != nil {
		if transformed := applyInputTransformer(body, target.InputTransformer); transformed != nil {
			return transformed
		}
	}

	if target.InputPath != "" {
		if resolved := resolveInputPath(body, target.InputPath); resolved != nil {
			return resolved
		}

		// With InputPath only the part it selects is passed on, so a path that
		// selects nothing must not pass the whole event. AWS does not document
		// what it sends then; the empty match list is what LocalStack sends.
		return []byte("[]")
	}

	return body
}

// resolveInputPath extracts the part of payload that inputPath selects, such as
// $.detail.ids[0]. It returns nil when the path selects nothing.
func resolveInputPath(payload []byte, inputPath string) []byte {
	path := strings.TrimPrefix(inputPath, "$.")
	if path == "" || path == "$" {
		return payload
	}

	event := decodeObject(payload)
	if event == nil {
		return nil
	}

	value, ok := lookupJSONPath(event, inputPath)
	if !ok {
		return nil
	}

	result, err := json.Marshal(value)
	if err != nil {
		return nil
	}

	return result
}

// applyInputTransformer applies an InputTransformer to an event payload.
// It extracts values from the event JSON using InputPathsMap (simple JSONPath expressions),
// then replaces <key> placeholders in InputTemplate with the extracted values.
func applyInputTransformer(payload []byte, transformer *InputTransformer) []byte {
	event := decodeObject(payload)
	if event == nil {
		return nil
	}

	values := make(map[string]any, len(transformer.InputPathsMap))
	for key, path := range transformer.InputPathsMap {
		values[key] = extractJSONPath(event, path)
	}

	// Replace <key> placeholders in the template.
	result := transformer.InputTemplate

	for key, val := range values {
		placeholder := "<" + key + ">"

		var replacement string

		switch v := val.(type) {
		case nil:
			replacement = "null"
		case string:
			// Strings are quoted in the output.
			quoted, _ := json.Marshal(v)
			replacement = string(quoted)
		default:
			// Objects, arrays, numbers, booleans are serialized as raw JSON.
			raw, _ := json.Marshal(v)
			replacement = string(raw)
		}

		result = strings.ReplaceAll(result, placeholder, replacement)
	}

	return []byte(result)
}

// extractJSONPath extracts a value from a nested map using a simple JSONPath expression.
// Supports paths like "$.detail.marker", "$.source".
func extractJSONPath(obj map[string]any, path string) any {
	value, _ := lookupJSONPath(obj, path)

	return value
}

// lookupJSONPath is extractJSONPath that also reports whether the path exists,
// which tells a missing member from a null one.
func lookupJSONPath(obj map[string]any, path string) (any, bool) {
	path = strings.TrimPrefix(path, "$.")
	if path == "" || path == "$" {
		return obj, true
	}

	var current any = obj

	for _, part := range strings.Split(path, ".") {
		next, ok := jsonMember(current, part)
		if !ok {
			return nil, false
		}

		current = next
	}

	return current, true
}

// jsonMember follows one dot-separated part of a JSON path, a key optionally
// followed by array indices such as ids[0][1], and reports false when value has
// no such member.
func jsonMember(value any, part string) (any, bool) {
	key, indices, indexed := strings.Cut(part, "[")

	object, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}

	current, ok := object[key]
	if !ok || !indexed {
		return current, ok
	}

	indices, ok = strings.CutSuffix(indices, "]")
	if !ok {
		return nil, false
	}

	for _, text := range strings.Split(indices, "][") {
		list, ok := current.([]any)

		index, err := strconv.Atoi(text)
		if !ok || err != nil || index < 0 || index >= len(list) {
			return nil, false
		}

		current = list[index]
	}

	return current, true
}

// deliverToHTTP sends an event to an API Destination's HTTP endpoint.
func (s *MemoryStorage) deliverToHTTP(dest *APIDestination, target *Target, payload []byte) error {
	endpoint := expandEndpointPathParameters(dest.InvocationEndpoint, target.HTTPParameters)
	method := dest.HTTPMethod

	if method == "" {
		method = http.MethodPost
	}

	req, err := http.NewRequestWithContext(s.deliveryCtx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return &DeliveryError{Code: ErrorCodeInvalidParameter, Message: err.Error()}
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Amazon/EventBridge/ApiDestinations")
	applyHTTPParameters(req, target.HTTPParameters)
	// The connection comes last: its values take precedence over the target's.
	s.authorize(req, dest.ConnectionArn)

	resp, err := s.destinationClient.Do(req)
	if err != nil {
		return transportError(err)
	}

	defer func() {
		drain(resp.Body)
		_ = resp.Body.Close()
	}()

	if err := replyError(resp, apiDestinationReply(resp.Header)); err != nil {
		return err
	}

	s.logger.Info("delivered event to API destination", "endpoint", endpoint)

	return nil
}

// isSQSArn returns true if the ARN is an SQS queue ARN.
func isSQSArn(arn string) bool {
	return strings.Contains(arn, ":sqs:")
}

// deliverToSQS sends an event to an SQS queue target. event is the matched
// event that a JSON path in SqsParameters refers to.
func (s *MemoryStorage) deliverToSQS(target *Target, event, payload []byte) error {
	groupID, err := messageGroupID(target.SQSParameters, event)
	if err != nil {
		return err
	}

	if err := s.sendToSQS(target.Arn, string(payload), groupID, nil); err != nil {
		return err
	}

	s.logger.Info("delivered event to SQS", "queue", target.Arn)

	return nil
}

// messageGroupID returns the message group of an SQS target, resolving a JSON
// path such as $.detail.orderId against the event.
func messageGroupID(params *SQSParameters, event []byte) (string, error) {
	if params == nil {
		return "", nil
	}

	if !strings.HasPrefix(params.MessageGroupID, "$.") {
		return params.MessageGroupID, nil
	}

	value, ok := extractJSONPathBytes(event, params.MessageGroupID).(string)
	if !ok || value == "" {
		return "", &DeliveryError{
			Code:    ErrorCodeInvalidParameter,
			Message: "MessageGroupId path does not match a string in the event: " + params.MessageGroupID,
		}
	}

	return value, nil
}

// extractJSONPathBytes is extractJSONPath over encoded JSON.
func extractJSONPathBytes(data []byte, path string) any {
	obj := decodeObject(data)
	if obj == nil {
		return nil
	}

	return extractJSONPath(obj, path)
}

// sendToSQS sends a message to an SQS queue via the local kumo SQS endpoint.
func (s *MemoryStorage) sendToSQS(queueARN, message, groupID string, attributes map[string]any) error {
	// Extract queue name from ARN: arn:aws:sqs:region:account:queue-name
	parts := strings.Split(queueARN, ":")
	if len(parts) < sqsARNSegments {
		return &DeliveryError{Code: ErrorCodeInvalidParameter, Message: "invalid SQS ARN: " + queueARN}
	}

	baseURL := s.selfURL()

	reqBody := map[string]any{
		"QueueUrl":    fmt.Sprintf("%s/%s/%s", baseURL, s.accountID, parts[len(parts)-1]),
		"MessageBody": message,
	}
	if groupID != "" {
		reqBody["MessageGroupId"] = groupID
	}

	if len(attributes) > 0 {
		reqBody["MessageAttributes"] = attributes
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal SQS SendMessage request: %w", err)
	}

	req, err := http.NewRequestWithContext(s.deliveryCtx, http.MethodPost, baseURL+"/", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to create SQS request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("X-Amz-Target", "AmazonSQS.SendMessage")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return transportError(err)
	}

	defer func() {
		drain(resp.Body)
		_ = resp.Body.Close()
	}()

	return replyError(resp, serviceFailure)
}

// isLambdaArn returns true if the ARN is a Lambda function ARN.
func isLambdaArn(arn string) bool {
	return strings.Contains(arn, ":lambda:")
}

// deliverToLambda invokes a Lambda function asynchronously via the local kumo Lambda endpoint.
func (s *MemoryStorage) deliverToLambda(target *Target, payload []byte) error {
	// Lambda ARN: arn:aws:lambda:region:account:function:function-name[:qualifier]
	parts := strings.Split(target.Arn, ":")
	if len(parts) < 7 || parts[5] != "function" {
		return &DeliveryError{Code: ErrorCodeInvalidParameter, Message: "invalid Lambda ARN: " + target.Arn}
	}

	functionName := awsname.LambdaFunctionName(target.Arn)
	endpoint := fmt.Sprintf("%s/2015-03-31/functions/%s/invocations", s.selfURL(), functionName)

	req, err := http.NewRequestWithContext(s.deliveryCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("failed to create Lambda invoke request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Amz-Invocation-Type", "Event")
	req.Header.Set("Authorization", awsauth.ScopeHeader("lambda"))

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return transportError(err)
	}

	defer func() {
		drain(resp.Body)
		_ = resp.Body.Close()
	}()

	if err := replyError(resp, serviceFailure); err != nil {
		return err
	}

	s.logger.Info("delivered event to Lambda", "function", functionName)

	return nil
}

// expandEndpointPathParameters replaces each "*" wildcard in the invocation
// endpoint with the corresponding value from PathParameterValues, in order.
// AWS EventBridge substitutes path parameters into the endpoint at delivery
// time; without this, the literal "*" would be sent and the target would 404.
func expandEndpointPathParameters(endpoint string, params *HTTPParameters) string {
	if params == nil {
		return endpoint
	}

	for _, value := range params.PathParameterValues {
		endpoint = strings.Replace(endpoint, "*", url.PathEscape(value), 1)
	}

	return endpoint
}

// applyHTTPParameters applies HTTP parameters from a target to an HTTP request.
func applyHTTPParameters(req *http.Request, params *HTTPParameters) {
	if params == nil {
		return
	}

	for k, v := range params.HeaderParameters {
		req.Header.Set(k, v)
	}

	if len(params.QueryStringParameters) > 0 {
		q := req.URL.Query()
		for k, v := range params.QueryStringParameters {
			q.Set(k, v)
		}

		req.URL.RawQuery = q.Encode()
	}
}

// GetDeliveredEvents returns all delivered events.
func (s *MemoryStorage) GetDeliveredEvents(_ context.Context) []DeliveredEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]DeliveredEvent, len(s.DeliveredEvents))
	copy(result, s.DeliveredEvents)

	return result
}

// CreateConnection creates a new connection.
func (s *MemoryStorage) CreateConnection(_ context.Context, req *CreateConnectionRequest) (*Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Connections[req.Name]; exists {
		return nil, &ServiceError{Code: errEventBusAlreadyExists, Message: "Connection already exists"}
	}

	now := time.Now()
	conn := &Connection{
		Name:               req.Name,
		Arn:                fmt.Sprintf("arn:aws:events:%s:%s:connection/%s", s.region, s.accountID, req.Name),
		ConnectionState:    "AUTHORIZED",
		AuthorizationType:  req.AuthorizationType,
		AuthParameters:     req.AuthParameters,
		CreationTime:       now,
		LastModifiedTime:   now,
		LastAuthorizedTime: now,
	}

	s.Connections[req.Name] = conn

	s.saveLocked()

	return conn, nil
}

// DescribeConnection describes a connection.
func (s *MemoryStorage) DescribeConnection(_ context.Context, name string) (*Connection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	conn, exists := s.Connections[name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: "Connection not found"}
	}

	return conn, nil
}

// DeleteConnection deletes a connection.
func (s *MemoryStorage) DeleteConnection(_ context.Context, name string) (*Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	conn, exists := s.Connections[name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: "Connection not found"}
	}

	delete(s.Connections, name)

	s.saveLocked()

	return conn, nil
}

// CreateAPIDestination creates a new API destination.
func (s *MemoryStorage) CreateAPIDestination(_ context.Context, req *CreateAPIDestinationRequest) (*APIDestination, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.APIDestinations[req.Name]; exists {
		return nil, &ServiceError{Code: errEventBusAlreadyExists, Message: "API destination already exists"}
	}

	rateLimit := req.InvocationRateLimitPerSecond
	if rateLimit == 0 {
		rateLimit = defaultInvocationRate
	}

	now := time.Now()
	dest := &APIDestination{
		Name:                         req.Name,
		Arn:                          fmt.Sprintf("arn:aws:events:%s:%s:api-destination/%s", s.region, s.accountID, req.Name),
		ConnectionArn:                req.ConnectionArn,
		InvocationEndpoint:           req.InvocationEndpoint,
		HTTPMethod:                   req.HTTPMethod,
		InvocationRateLimitPerSecond: rateLimit,
		APIDestinationState:          "ACTIVE",
		CreationTime:                 now,
		LastModifiedTime:             now,
	}

	s.APIDestinations[req.Name] = dest

	s.saveLocked()

	return dest, nil
}

// DescribeAPIDestination describes an API destination.
func (s *MemoryStorage) DescribeAPIDestination(_ context.Context, name string) (*APIDestination, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dest, exists := s.APIDestinations[name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: "API destination not found"}
	}

	return dest, nil
}

// DeleteAPIDestination deletes an API destination.
func (s *MemoryStorage) DeleteAPIDestination(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.APIDestinations[name]; !exists {
		return &ServiceError{Code: errEventBusNotFound, Message: "API destination not found"}
	}

	delete(s.APIDestinations, name)

	s.saveLocked()

	return nil
}

// resolveAPIDestination finds the API destination for a target ARN.
// Lookup is by name (the suffix after ":api-destination/") so callers can supply
// a target ARN whose region/account differs from the storage's own — AWS production
// callers usually pin their target ARNs to the production region, while kumo emits
// API destination ARNs under its configured emulator region.
func (s *MemoryStorage) resolveAPIDestination(targetArn string) *APIDestination {
	name := targetArn
	if i := strings.LastIndex(targetArn, ":api-destination/"); i >= 0 {
		name = targetArn[i+len(":api-destination/"):]
	}

	if dest, ok := s.APIDestinations[name]; ok {
		return dest
	}

	return nil
}

// ListTagsForResource returns the tags for a resource.
func (s *MemoryStorage) ListTagsForResource(_ context.Context, arn string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tags, exists := s.Tags[arn]
	if !exists {
		return []Tag{}, nil
	}

	result := make([]Tag, len(tags))
	copy(result, tags)

	return result, nil
}

// TagResource adds or updates tags on a resource.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Tags[arn] = mergeTags(s.Tags[arn], tags)

	s.saveLocked()

	return nil
}

// mergeTags adds tags to existing, replacing the values of keys it already has.
func mergeTags(existing, tags []Tag) []Tag {
	for _, newTag := range tags {
		found := false

		for i, existingTag := range existing {
			if existingTag.Key == newTag.Key {
				existing[i].Value = newTag.Value
				found = true

				break
			}
		}

		if !found {
			existing = append(existing, newTag)
		}
	}

	return existing
}

// UntagResource removes tags from a resource.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	existing, exists := s.Tags[arn]
	if !exists {
		return nil
	}

	keysToRemove := make(map[string]bool, len(tagKeys))
	for _, key := range tagKeys {
		keysToRemove[key] = true
	}

	var remaining []Tag

	for _, tag := range existing {
		if !keysToRemove[tag.Key] {
			remaining = append(remaining, tag)
		}
	}

	if len(remaining) == 0 {
		delete(s.Tags, arn)
	} else {
		s.Tags[arn] = remaining
	}

	s.saveLocked()

	return nil
}

// DispatchAction checks if the action is valid.
func (s *MemoryStorage) DispatchAction(_ string) bool {
	return true
}
