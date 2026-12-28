package sns

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
)

const (
	subscriptionAttrRedrivePolicy = "RedrivePolicy"

	// fifoSuffix ends the names of FIFO topics and queues.
	fifoSuffix = ".fifo"

	// The number of fields of an SQS queue ARN and of a topic ARN, and the
	// fields that name the service, the region, the account and the resource.
	arnFields        = 6
	arnServiceField  = 2
	arnRegionField   = 3
	arnAccountField  = 4
	arnResourceField = 5
)

// redrivePolicy is the RedrivePolicy attribute of a subscription.
// See https://docs.aws.amazon.com/sns/latest/dg/sns-dead-letter-queues.html
type redrivePolicy struct {
	DeadLetterTargetArn string `json:"deadLetterTargetArn"`
}

// validateRedrivePolicy checks that policy names a queue the messages of a
// subscription to topicARN can be moved to: an SQS queue of the topic's account
// and region, which is a FIFO queue exactly when the topic is a FIFO topic.
// Whether the queue exists is only found out when a message is moved.
func validateRedrivePolicy(topicARN, policy string) error {
	var redrive redrivePolicy
	if err := json.Unmarshal([]byte(policy), &redrive); err != nil {
		return invalidRedrivePolicy("it must be a JSON object")
	}

	queue := strings.Split(redrive.DeadLetterTargetArn, ":")
	if len(queue) != arnFields || queue[0] != "arn" || queue[arnServiceField] != protocolSQS || queue[arnResourceField] == "" {
		return invalidRedrivePolicy("deadLetterTargetArn must be the ARN of an SQS queue")
	}

	topic := strings.Split(topicARN, ":")
	if queue[arnRegionField] != topic[arnRegionField] || queue[arnAccountField] != topic[arnAccountField] {
		return invalidRedrivePolicy("the queue must be in the account and region of the subscription")
	}

	if strings.HasSuffix(queue[arnResourceField], fifoSuffix) != strings.HasSuffix(topicARN, fifoSuffix) {
		return invalidRedrivePolicy("the queue of a FIFO topic must be a FIFO queue, that of a standard topic a standard queue")
	}

	return nil
}

func invalidRedrivePolicy(reason string) error {
	return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: RedrivePolicy: " + reason}
}

// deadLetterTarget returns the ARN of the dead-letter queue of sub, or "" when
// it has none.
func deadLetterTarget(sub *Subscription) string {
	var redrive redrivePolicy
	if err := json.Unmarshal([]byte(sub.SubscriptionAttributes[subscriptionAttrRedrivePolicy]), &redrive); err != nil {
		return ""
	}

	return redrive.DeadLetterTargetArn
}

// redriver returns what moves a message sub could not be given to the
// dead-letter queue of sub, or nil when there is nowhere to move it. The body it
// takes is the message as sub was to receive it.
func (m *MemoryStorage) redriver(ctx context.Context, sub *Subscription, subject, messageID, groupID, deduplicationID string, attributes map[string]MessageAttribute) func(body string) {
	target, publisher := deadLetterTarget(sub), m.SqsPublisher
	if target == "" || publisher == nil {
		return nil
	}

	// The request that published may be over by the time a delivery fails.
	ctx = context.WithoutCancel(ctx)
	attrs := sqsDeliveryAttributes(messageID, subject, attributes, isRawMessageDelivery(sub))

	// A FIFO queue refuses a message without a deduplication ID unless it makes
	// one itself.
	if deduplicationID == "" && strings.HasSuffix(target, fifoSuffix) {
		deduplicationID = messageID
	}

	subscriptionARN := sub.ARN

	return func(body string) {
		if err := publisher.PublishToSQS(ctx, target, body, groupID, deduplicationID, attrs); err != nil {
			slog.Error("sns: failed to move message to dead-letter queue",
				"queue", target, "subscriptionArn", subscriptionARN, "messageId", messageID, "error", err)

			return
		}

		slog.Warn("sns: moved message to dead-letter queue",
			"queue", target, "subscriptionArn", subscriptionARN, "messageId", messageID)
	}
}

// queueBody returns a published message as an SQS queue gets it from sub.
func queueBody(sub *Subscription, message, subject, messageID string, attributes map[string]MessageAttribute) string {
	if isRawMessageDelivery(sub) {
		return message
	}

	return buildSNSNotificationEnvelope(sub, message, subject, messageID, attributes)
}
