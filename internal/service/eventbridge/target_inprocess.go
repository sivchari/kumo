package eventbridge

import (
	"context"
	"strings"
)

// SNSPublisher publishes a rule target's event to an SNS topic. The server
// wiring layer provides an implementation backed by the SNS storage, so the
// topic's own subscriptions (SQS, Lambda, ...) receive the event.
type SNSPublisher interface {
	Publish(ctx context.Context, topicARN, message string) error
}

// StateMachineStarter starts an execution of a Step Functions state machine
// with the rule target's event as its input. The server wiring layer provides
// an implementation backed by the Step Functions storage.
type StateMachineStarter interface {
	StartExecution(ctx context.Context, stateMachineARN, input string) error
}

// Position of the service and resource-type segments in an ARN of the form
// arn:partition:service:region:account:resource-type:resource.
const (
	arnServiceIndex      = 2
	arnResourceTypeIndex = 5
	snsARNSegments       = 6
	stateMachineSegments = 7
)

// resourceTypeStateMachine is the resource type of a Step Functions state
// machine ARN (arn:aws:states:region:account:stateMachine:name).
const resourceTypeStateMachine = "stateMachine"

// isSNSArn reports whether arn is an SNS topic ARN
// (arn:aws:sns:region:account:topic-name).
func isSNSArn(arn string) bool {
	parts := strings.SplitN(arn, ":", snsARNSegments)

	return len(parts) == snsARNSegments &&
		parts[0] == "arn" &&
		parts[arnServiceIndex] == "sns" &&
		parts[arnResourceTypeIndex] != "" &&
		!strings.Contains(parts[arnResourceTypeIndex], ":")
}

// isStateMachineArn reports whether arn is a Step Functions state machine ARN
// (arn:aws:states:region:account:stateMachine:name). Execution and activity
// ARNs share the service segment but are not valid rule targets.
func isStateMachineArn(arn string) bool {
	parts := strings.SplitN(arn, ":", stateMachineSegments)

	return len(parts) == stateMachineSegments &&
		parts[0] == "arn" &&
		parts[arnServiceIndex] == "states" &&
		parts[arnResourceTypeIndex] == resourceTypeStateMachine &&
		parts[stateMachineSegments-1] != ""
}

// SetSNSPublisher installs the publisher that delivers events to SNS topic
// targets. It is called by the server wiring layer after all services have
// been registered; without it SNS targets are only recorded.
func (s *MemoryStorage) SetSNSPublisher(p SNSPublisher) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.snsPublisher = p
}

// SetStateMachineStarter installs the starter that delivers events to Step
// Functions state machine targets. It is called by the server wiring layer
// after all services have been registered; without it state machine targets
// are only recorded.
func (s *MemoryStorage) SetStateMachineStarter(st StateMachineStarter) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stateMachineStarter = st
}

// deliverToSNS publishes the event to an SNS topic target.
func (s *MemoryStorage) deliverToSNS(publisher SNSPublisher, target *Target, payload []byte) {
	if payload == nil {
		return
	}

	if publisher == nil {
		s.logger.Error("SNS target is not deliverable: no SNS publisher is wired", "topic", target.Arn)

		return
	}

	if err := publisher.Publish(s.deliveryCtx, target.Arn, string(payload)); err != nil {
		s.logger.Error("failed to deliver event to SNS", "error", err, "topic", target.Arn)

		return
	}

	s.logger.Info("delivered event to SNS", "topic", target.Arn)
}

// deliverToStateMachine starts an execution of a Step Functions state machine
// target. The execution name is left empty so Step Functions generates one,
// as EventBridge does.
func (s *MemoryStorage) deliverToStateMachine(starter StateMachineStarter, target *Target, payload []byte) {
	if payload == nil {
		return
	}

	if starter == nil {
		s.logger.Error("state machine target is not deliverable: no Step Functions starter is wired", "stateMachine", target.Arn)

		return
	}

	if err := starter.StartExecution(s.deliveryCtx, target.Arn, string(payload)); err != nil {
		s.logger.Error("failed to deliver event to Step Functions", "error", err, "stateMachine", target.Arn)

		return
	}

	s.logger.Info("delivered event to Step Functions", "stateMachine", target.Arn)
}
