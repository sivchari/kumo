package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/eventbridge"
	"github.com/sivchari/kumo/internal/service/sfn"
	"github.com/sivchari/kumo/internal/service/sns"
)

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
