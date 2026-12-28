package s3

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
)

// SQSPublisher is the interface the S3 service uses to deliver event
// notification messages to SQS queues. The server wiring layer
// provides a concrete implementation backed by the SQS storage.
type SQSPublisher interface {
	// PublishToSQS sends a single message to the SQS queue identified
	// by queueARN. The body is the full JSON event notification.
	PublishToSQS(ctx context.Context, queueARN, body string) error
}

// LambdaInvoker is the interface the S3 service uses to invoke Lambda
// functions for bucket notifications. Implemented by the server wiring so
// the s3 package does not import the lambda service.
type LambdaInvoker interface {
	InvokeAsync(ctx context.Context, functionArn string, payload []byte) error
}

// EventBridgePublisher is the interface the S3 service uses to put the events
// of a bucket with EventBridge notifications on the default event bus. The
// server wiring layer provides a concrete implementation backed by the
// EventBridge storage.
type EventBridgePublisher interface {
	PutEvent(ctx context.Context, event *EventBridgeEvent) error
}

// EventBridgeEvent is an event of a bucket as EventBridge receives it. Detail
// is a JSON object and Resources are ARNs.
type EventBridgeEvent struct {
	Source     string
	DetailType string
	Detail     string
	Resources  []string
}

// SNSPublisher is the interface the S3 service uses to deliver event
// notification messages to SNS topics. The server wiring layer provides
// a concrete implementation backed by the SNS storage.
type SNSPublisher interface {
	Publish(ctx context.Context, topicARN, message, subject string) error
}

// snsNotificationSubject is the Subject AWS attaches to S3 event
// notification messages published to SNS.
const snsNotificationSubject = "Amazon S3 Notification"

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the S3 service.
type Service struct {
	storage       Storage
	logger        *slog.Logger
	sqsPublisher  SQSPublisher
	lambdaInvoker LambdaInvoker
	snsPublisher  SNSPublisher
	// eventBridge is the in-process hop to the EventBridge service.
	eventBridge EventBridgePublisher
	// notifications counts the goroutines sending event notifications.
	notifications sync.WaitGroup
}

// New creates a new S3 service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
		logger:  slog.New(slog.NewTextHandler(os.Stdout, nil)),
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return "s3"
}

// Storage exposes the underlying storage so other services that need to
// operate on the same bucket store (notably the cloudcontrol service,
// which proxies AWS::S3::Bucket through the existing S3 storage) can
// read and mutate it without going back through HTTP.
func (s *Service) Storage() Storage {
	return s.storage
}

// RegisterRoutes registers the S3 routes.
func (s *Service) RegisterRoutes(r service.Router) {
	// Bucket operations
	r.Handle("GET", "/", withPresignedCheck(s.ListBuckets))
	// handle registers an operation on a bucket or an object.
	handle := func(method, pattern string, handler http.HandlerFunc) {
		r.Handle(method, pattern, s.withCORS(withPresignedCheck(handler)))
	}
	handle("PUT", "/{bucket}", s.handleBucketPut)
	handle("DELETE", "/{bucket}", s.handleBucketDelete)
	handle("HEAD", "/{bucket}", s.handleBucketHead)

	// Bucket-level GET handles ListObjects, ListMultipartUploads, versioning queries
	handle("GET", "/{bucket}", s.handleBucketGet)
	handle("POST", "/{bucket}", s.handleBucketPost)

	// Object operations with multipart upload support
	handle("PUT", "/{bucket}/{key...}", s.handleObjectPut)
	handle("GET", "/{bucket}/{key...}", s.handleObjectGet)
	handle("DELETE", "/{bucket}/{key...}", s.handleObjectDelete)
	handle("HEAD", "/{bucket}/{key...}", s.handleObjectHead)
	handle("POST", "/{bucket}/{key...}", s.handleObjectPost)

	// CORS preflight
	r.Handle("OPTIONS", "/{bucket}", s.HandleCORSPreflight)
	r.Handle("OPTIONS", "/{bucket}/{key...}", s.HandleCORSPreflight)
}

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

// SetSQSPublisher installs the adapter that delivers S3 event
// notification messages to SQS queues. Called by the server wiring
// layer after all services have been registered.
func (s *Service) SetSQSPublisher(p SQSPublisher) {
	s.sqsPublisher = p
}

// SetLambdaInvoker installs the adapter that invokes Lambda functions for
// S3 bucket notifications. Called by the server wiring layer after all
// services have been registered.
func (s *Service) SetLambdaInvoker(inv LambdaInvoker) {
	s.lambdaInvoker = inv
}

// SetSNSPublisher installs the adapter that delivers S3 event
// notification messages to SNS topics. Called by the server wiring
// layer after all services have been registered.
func (s *Service) SetSNSPublisher(p SNSPublisher) {
	s.snsPublisher = p
}

// SetEventBridgePublisher installs the adapter that puts the events of buckets
// with EventBridge notifications on the event bus. Called by the server wiring
// layer after all services have been registered.
func (s *Service) SetEventBridgePublisher(p EventBridgePublisher) {
	s.eventBridge = p
}

// buildEventNotification constructs the S3 event notification message
// body shared by every notification destination (SQS, Lambda, ...). Its event
// name has no "s3:", unlike the one a configuration asks for.
func buildEventNotification(event *objectEvent, configID string) EventNotification {
	return EventNotification{
		Records: []EventRecord{{
			EventVersion: "2.1",
			EventSource:  "aws:s3",
			AWSRegion:    "us-east-1",
			EventTime:    time.Now().UTC().Format(time.RFC3339),
			EventName:    strings.TrimPrefix(event.name, "s3:"),
			UserIdentity: map[string]string{"principalId": "EXAMPLE"},
			S3: EventRecordS3Detail{
				SchemaVersion:   "1.0",
				ConfigurationID: configID,
				Bucket: EventRecordBucket{
					Name: event.bucket,
					Arn:  bucketARNPrefix + event.bucket,
				},
				Object: EventRecordObject{
					Key:       url.QueryEscape(event.key),
					Size:      event.size,
					ETag:      strings.Trim(event.etag, "\""),
					VersionID: event.versionID,
				},
			},
		}},
	}
}

// emitSQSNotifications delivers S3 event notification messages to
// every SQS queue configured in the bucket's notification configuration
// whose event filter matches the event.
func (s *Service) emitSQSNotifications(ctx context.Context, event *objectEvent) {
	bucket, key := event.bucket, event.key
	defer panics.Recover("s3: event notification to SQS panicked", "bucket", bucket, "key", key, "event", event.name)

	if s.sqsPublisher == nil {
		return
	}

	configs := s.storage.GetQueueConfigurations(ctx, bucket)
	if len(configs) == 0 {
		return
	}

	for _, cfg := range configs {
		if !matchesEventFilter(cfg.Events, event.name) || !matchesKeyFilter(cfg.Filter, key) {
			continue
		}

		record := buildEventNotification(event, cfg.ID)

		body, err := json.Marshal(record)
		if err != nil {
			s.logger.Error("failed to marshal S3 event notification", "error", err)

			continue
		}

		if err := s.sqsPublisher.PublishToSQS(ctx, cfg.QueueArn, string(body)); err != nil {
			s.logger.Error("failed to deliver S3 notification to SQS",
				"bucket", bucket, "key", key, "queueArn", cfg.QueueArn, "error", err)
		}
	}
}

// emitLambdaNotifications invokes every Lambda function configured in the
// bucket's notification configuration whose event filter matches the
// event, asynchronously delivering the S3 event notification payload.
func (s *Service) emitLambdaNotifications(ctx context.Context, event *objectEvent) {
	bucket, key := event.bucket, event.key
	defer panics.Recover("s3: event notification to Lambda panicked", "bucket", bucket, "key", key, "event", event.name)

	if s.lambdaInvoker == nil {
		return
	}

	configs := s.storage.GetLambdaConfigurations(ctx, bucket)
	if len(configs) == 0 {
		return
	}

	for _, cfg := range configs {
		if !matchesEventFilter(cfg.Events, event.name) || !matchesKeyFilter(cfg.Filter, key) {
			continue
		}

		record := buildEventNotification(event, cfg.ID)

		body, err := json.Marshal(record)
		if err != nil {
			s.logger.Error("failed to marshal S3 event notification", "error", err)

			continue
		}

		if err := s.lambdaInvoker.InvokeAsync(ctx, cfg.LambdaFunctionArn, body); err != nil {
			s.logger.Error("failed to invoke Lambda for S3 notification",
				"bucket", bucket, "key", key, "functionArn", cfg.LambdaFunctionArn, "error", err)
		}
	}
}

// emitSNSNotifications publishes S3 event notification messages to every
// SNS topic configured in the bucket's notification configuration whose
// event filter matches the event.
func (s *Service) emitSNSNotifications(ctx context.Context, event *objectEvent) {
	bucket, key := event.bucket, event.key
	defer panics.Recover("s3: event notification to SNS panicked", "bucket", bucket, "key", key, "event", event.name)

	if s.snsPublisher == nil {
		return
	}

	configs := s.storage.GetTopicConfigurations(ctx, bucket)
	if len(configs) == 0 {
		return
	}

	for _, cfg := range configs {
		if !matchesEventFilter(cfg.Events, event.name) || !matchesKeyFilter(cfg.Filter, key) {
			continue
		}

		record := buildEventNotification(event, cfg.ID)

		body, err := json.Marshal(record)
		if err != nil {
			s.logger.Error("failed to marshal S3 event notification", "error", err)

			continue
		}

		if err := s.snsPublisher.Publish(ctx, cfg.TopicArn, string(body), snsNotificationSubject); err != nil {
			s.logger.Error("failed to deliver S3 notification to SNS",
				"bucket", bucket, "key", key, "topicArn", cfg.TopicArn, "error", err)
		}
	}
}

// matchesEventFilter checks whether an eventName (e.g. "s3:ObjectCreated:Put")
// matches any of the configured event filter strings (e.g. "s3:ObjectCreated:*").
func matchesEventFilter(filters []string, eventName string) bool {
	for _, f := range filters {
		if f == eventName {
			return true
		}

		if strings.HasSuffix(f, "*") {
			prefix := strings.TrimSuffix(f, "*")
			if strings.HasPrefix(eventName, prefix) {
				return true
			}
		}
	}

	return false
}

// matchesKeyFilter checks an object key against a configuration's S3Key
// filter rules. AWS applies every rule: an object must match the prefix
// rule and the suffix rule when both are present. Rule names are
// case-insensitive per the S3 notification filtering documentation. A
// missing filter matches every key.
func matchesKeyFilter(filter *NotificationFilter, key string) bool {
	if filter == nil || filter.S3Key == nil {
		return true
	}

	for _, rule := range filter.S3Key.FilterRules {
		switch {
		case strings.EqualFold(rule.Name, "prefix"):
			if !strings.HasPrefix(key, decodeFilterValue(rule.Value)) {
				return false
			}
		case strings.EqualFold(rule.Name, "suffix"):
			if !strings.HasSuffix(key, decodeFilterValue(rule.Value)) {
				return false
			}
		}
	}

	return true
}

// decodeFilterValue interprets a filter rule value the way AWS documents it:
// a space is configured as "+" and other special characters are
// percent-encoded, so the value is URL-decoded before it is compared with
// the raw object key. A value that does not decode is used verbatim.
func decodeFilterValue(value string) string {
	decoded, err := url.QueryUnescape(value)
	if err != nil {
		return value
	}

	return decoded
}

// bucketARNPrefix precedes the bucket name in a bucket ARN.
const bucketARNPrefix = "arn:aws:s3:::"

// emitEventBridge sends the event of an object to EventBridge, as Object
// Created or Object Deleted.
func (s *Service) emitEventBridge(ctx context.Context, event *objectEvent) {
	bucket, key := event.bucket, event.key
	defer panics.Recover("s3: event notification to EventBridge panicked", "bucket", bucket, "key", key)

	if !s.storage.IsEventBridgeEnabled(ctx, bucket) || s.eventBridge == nil {
		return
	}

	detailType, detail := eventBridgeDetail(event)

	detailJSON, err := json.Marshal(detail)
	if err != nil {
		s.logger.Error("failed to marshal S3 event detail", "error", err)

		return
	}

	put := &EventBridgeEvent{
		Source:     "aws.s3",
		DetailType: detailType,
		Detail:     string(detailJSON),
		Resources:  []string{bucketARNPrefix + bucket},
	}

	if err := s.eventBridge.PutEvent(ctx, put); err != nil {
		s.logger.Error("failed to emit S3 event to EventBridge", "bucket", bucket, "key", key, "error", err)

		return
	}

	s.logger.Info("emitted S3 event", "detailType", detailType, "bucket", bucket, "key", key)
}

// eventBridgeDetail returns the detail type and the detail of the EventBridge
// event of an object.
func eventBridgeDetail(event *objectEvent) (detailType string, detail map[string]any) {
	object := map[string]any{"key": event.key}

	if event.size != nil {
		object["size"] = *event.size
	}

	if event.etag != "" {
		object["etag"] = strings.Trim(event.etag, "\"")
	}

	if event.versionID != "" {
		object["version-id"] = event.versionID
	}

	detail = map[string]any{
		"version":    "0",
		"bucket":     map[string]string{"name": event.bucket},
		"object":     object,
		"request-id": uuid.New().String(),
	}

	switch event.name {
	case eventObjectRemovedDelete:
		detail["reason"], detail["deletion-type"] = "DeleteObject", "Permanently Deleted"
	case eventObjectRemovedMarker:
		detail["reason"], detail["deletion-type"] = "DeleteObject", "Delete Marker Created"
	default:
		return "Object Created", detail
	}

	return "Object Deleted", detail
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "S3",
		Category:    "Storage",
		Description: "Object storage",
	}
}
