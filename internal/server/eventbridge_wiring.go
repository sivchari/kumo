package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/eventbridge"
	"github.com/sivchari/kumo/internal/service/kinesis"
	"github.com/sivchari/kumo/internal/service/lambda"
	"github.com/sivchari/kumo/internal/service/s3"
	"github.com/sivchari/kumo/internal/service/sfn"
	"github.com/sivchari/kumo/internal/service/sns"
	"github.com/sivchari/kumo/internal/service/sqs"
)

// queueARNSegments is the number of segments of a queue ARN.
const queueARNSegments = 6

// wireEventBridgeToSNS lets EventBridge rule targets that are SNS topics
// publish the event to the topic, in process, so the topic's own SQS and
// Lambda subscriptions receive it.
//
// Without this wiring an SNS target is only recorded: PutEvents matches the
// rule but nothing reaches the topic.
func wireEventBridgeToSNS(registry *service.Registry) {
	storage, ok := eventBridgeStorage(registry)
	if !ok {
		return
	}

	snsSvc, ok := registry.Get("sns")
	if !ok {
		return
	}

	snsTyped, ok := snsSvc.(*sns.Service)
	if !ok {
		return
	}

	storage.SetSNSPublisher(&eventBridgeToSNSPublisher{snsStorage: snsTyped.Storage()})
}

// eventBridgeToSNSPublisher adapts the SNS storage Publish method to the
// EventBridge SNSPublisher interface.
type eventBridgeToSNSPublisher struct {
	snsStorage sns.Storage
}

// Publish sends a rule target's event to an SNS topic as the message body.
// Targets carry no SNS parameters, so no FIFO message group or deduplication
// id is supplied.
func (p *eventBridgeToSNSPublisher) Publish(ctx context.Context, topicARN, message string) error {
	if _, err := p.snsStorage.Publish(ctx, topicARN, message, "", "", "", "", nil); err != nil {
		return fmt.Errorf("eventbridge target publish failed: %w", eventBridgeTargetError(err, "NotFound"))
	}

	return nil
}

// wireEventBridgeToSFN lets EventBridge rule targets that are Step Functions
// state machines start an execution with the event as input, in process.
//
// Without this wiring a state machine target is only recorded: PutEvents
// matches the rule but no execution is started.
func wireEventBridgeToSFN(registry *service.Registry) {
	storage, ok := eventBridgeStorage(registry)
	if !ok {
		return
	}

	sfnSvc, ok := registry.Get("states")
	if !ok {
		return
	}

	sfnTyped, ok := sfnSvc.(*sfn.Service)
	if !ok {
		return
	}

	storage.SetStateMachineStarter(&eventBridgeToSFNStarter{sfnStorage: sfnTyped.Storage()})
}

// eventBridgeToSFNStarter adapts the Step Functions storage StartExecution
// method to the EventBridge StateMachineStarter interface.
type eventBridgeToSFNStarter struct {
	sfnStorage sfn.Storage
}

// StartExecution starts an execution of the state machine with input. The
// execution name is left empty so Step Functions generates one.
func (s *eventBridgeToSFNStarter) StartExecution(ctx context.Context, stateMachineARN, input string) error {
	if _, err := s.sfnStorage.StartExecution(ctx, stateMachineARN, "", input, ""); err != nil {
		return fmt.Errorf("eventbridge target start execution failed: %w", eventBridgeTargetError(err, "StateMachineDoesNotExist"))
	}

	return nil
}

// wireEventBridgeToSQS lets EventBridge rules send events to SQS queues, as
// targets and as dead-letter queues, in process.
//
// Without this wiring a queue target is only recorded and a dead-letter queue
// receives nothing.
func wireEventBridgeToSQS(registry *service.Registry) {
	storage, ok := eventBridgeStorage(registry)
	if !ok {
		return
	}

	sqsSvc, ok := registry.Get("sqs")
	if !ok {
		return
	}

	sqsTyped, ok := sqsSvc.(*sqs.Service)
	if !ok {
		return
	}

	storage.SetQueueSender(&eventBridgeToSQSSender{storage: sqsTyped.Storage(), baseURL: sqsTyped.BaseURL})
}

// eventBridgeToSQSSender adapts the SQS storage SendMessage method to the
// EventBridge QueueSender interface.
type eventBridgeToSQSSender struct {
	storage sqs.Storage
	baseURL func() string
}

// SendMessage sends body to the queue of kumo's account that has the name
// queueARN ends in. The queue's size limit applies, as it does to any sender
// but SNS and S3.
func (s *eventBridgeToSQSSender) SendMessage(ctx context.Context, queueARN, body, groupID string, attributes map[string]eventbridge.MessageAttribute) error {
	parts := strings.Split(queueARN, ":")
	if len(parts) < queueARNSegments {
		return &eventbridge.DeliveryError{Code: eventbridge.ErrorCodeInvalidParameter, Message: "invalid SQS ARN: " + queueARN}
	}

	queueURL := s.baseURL() + "/" + service.AccountID() + "/" + parts[len(parts)-1]

	messageAttributes := make(map[string]sqs.MessageAttributeValue, len(attributes))
	for name, a := range attributes {
		messageAttributes[name] = sqs.MessageAttributeValue{DataType: a.DataType, StringValue: a.StringValue}
	}

	if _, err := s.storage.SendMessage(ctx, queueURL, body, 0, messageAttributes, groupID, ""); err != nil {
		return fmt.Errorf("eventbridge target send message failed: %w", eventBridgeQueueError(err))
	}

	return nil
}

// eventBridgeQueueError classifies an SQS error as eventBridgeTargetError
// does a coded one.
func eventBridgeQueueError(err error) error {
	var queueErr *sqs.QueueError
	if !errors.As(err, &queueErr) {
		return err
	}

	code := eventbridge.ErrorCodeInvalidParameter
	if queueErr.Code == sqs.ErrQueueDoesNotExist.Code {
		code = eventbridge.ErrorCodeNoResource
	}

	return &eventbridge.DeliveryError{Code: code, Message: queueErr.Message}
}

// wireEventBridgeToLambda lets EventBridge rule targets that are Lambda
// functions receive the event as an asynchronous invocation, in process.
//
// Without this wiring a function target is only recorded.
func wireEventBridgeToLambda(registry *service.Registry) {
	storage, ok := eventBridgeStorage(registry)
	if !ok {
		return
	}

	lambdaSvc, ok := registry.Get("lambda")
	if !ok {
		return
	}

	lambdaTyped, ok := lambdaSvc.(*lambda.Service)
	if !ok {
		return
	}

	storage.SetFunctionInvoker(&eventBridgeToLambdaInvoker{lambdaAsyncInvoker{lambda: lambdaTyped}})
}

// eventBridgeToLambdaInvoker is a lambdaAsyncInvoker that classifies its
// errors for EventBridge.
type eventBridgeToLambdaInvoker struct {
	lambdaAsyncInvoker
}

// InvokeAsync queues an asynchronous invocation of the function functionARN
// names.
func (i *eventBridgeToLambdaInvoker) InvokeAsync(ctx context.Context, functionARN string, payload []byte) error {
	err := i.lambdaAsyncInvoker.InvokeAsync(ctx, functionARN, payload)

	// A throttled target is retried as the target's RetryPolicy allows.
	if errors.Is(err, lambda.ErrAsyncQueueFull) {
		return &eventbridge.DeliveryError{Code: eventbridge.ErrorCodeThrottling, Message: lambda.MessageRateExceeded, Retryable: true}
	}

	var fnErr *lambda.FunctionError
	if errors.As(err, &fnErr) && fnErr.Type == lambda.ErrResourceNotFound {
		return &eventbridge.DeliveryError{Code: eventbridge.ErrorCodeNoResource, Message: fnErr.Message}
	}

	return err
}

// wireEventBridgeToKinesis lets EventBridge rule targets that are Kinesis
// streams receive the event as a record, in process.
//
// Without this wiring a stream target is only recorded.
func wireEventBridgeToKinesis(registry *service.Registry) {
	storage, ok := eventBridgeStorage(registry)
	if !ok {
		return
	}

	streams, ok := kinesisStorage(registry)
	if !ok {
		return
	}

	storage.SetStreamPublisher(&eventBridgeToKinesisPublisher{storage: streams})
}

// eventBridgeToKinesisPublisher adapts the Kinesis storage to the EventBridge
// StreamPublisher interface.
type eventBridgeToKinesisPublisher struct {
	storage *kinesis.MemoryStorage
}

// PutRecord puts data on the stream streamARN names.
func (p *eventBridgeToKinesisPublisher) PutRecord(ctx context.Context, streamARN string, data []byte, partitionKey string) error {
	stream, err := p.storage.SourceStream(ctx, streamARN)
	if err == nil {
		_, _, err = p.storage.PutRecord(ctx, stream.StreamName, data, partitionKey, "")
	}

	if err != nil {
		return fmt.Errorf("eventbridge target put record failed: %w", eventBridgeTargetError(err, "ResourceNotFoundException"))
	}

	return nil
}

// wireS3toEventBridge lets buckets with EventBridge notifications put their
// events on the default event bus, in process.
func wireS3toEventBridge(registry *service.Registry) {
	s3Svc, ok := registry.Get("s3")
	if !ok {
		return
	}

	eventsSvc, ok := registry.Get("events")
	if !ok {
		return
	}

	s3Typed, ok := s3Svc.(*s3.Service)
	if !ok {
		return
	}

	eventsTyped, ok := eventsSvc.(*eventbridge.Service)
	if !ok {
		return
	}

	s3Typed.SetEventBridgePublisher(&s3ToEventBridgePublisher{storage: eventsTyped.Storage()})
}

// errEventRejected reports an event that PutEvents did not accept.
var errEventRejected = errors.New("server: EventBridge rejected the event")

// s3ToEventBridgePublisher adapts the EventBridge storage PutEvents method to
// the S3 EventBridgePublisher interface.
type s3ToEventBridgePublisher struct {
	storage eventbridge.Storage
}

// PutEvent puts event on the default event bus.
func (p *s3ToEventBridgePublisher) PutEvent(ctx context.Context, event *s3.EventBridgeEvent) error {
	results, err := p.storage.PutEvents(ctx, []eventbridge.PutEventsRequestEntry{{
		Source:     event.Source,
		DetailType: event.DetailType,
		Detail:     event.Detail,
		Resources:  event.Resources,
	}})
	if err != nil {
		return fmt.Errorf("s3 event put failed: %w", err)
	}

	for _, result := range results {
		if result.ErrorCode != "" {
			return fmt.Errorf("%w: %s: %s", errEventRejected, result.ErrorCode, result.ErrorMessage)
		}
	}

	return nil
}

// eventBridgeTargetError classifies a service error for EventBridge: the
// notFound code means the target is gone, and any other code a request no
// retry can fix. Errors without a code are returned as they are, which
// EventBridge retries.
func eventBridgeTargetError(err error, notFound string) error {
	var coded *service.CodedError
	if !errors.As(err, &coded) {
		return err
	}

	code := eventbridge.ErrorCodeInvalidParameter
	if coded.Code == notFound {
		code = eventbridge.ErrorCodeNoResource
	}

	return &eventbridge.DeliveryError{Code: code, Message: coded.Message}
}

// eventBridgeStorage returns the EventBridge in-memory storage, or false when
// the service is not registered or is backed by another implementation.
func eventBridgeStorage(registry *service.Registry) (*eventbridge.MemoryStorage, bool) {
	svc, ok := registry.Get("events")
	if !ok {
		return nil, false
	}

	typed, ok := svc.(*eventbridge.Service)
	if !ok {
		return nil, false
	}

	storage, ok := typed.Storage().(*eventbridge.MemoryStorage)

	return storage, ok
}
