package eventbridge

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// maxPartitionKeyPathLength is the documented limit of PartitionKeyPath.
	maxPartitionKeyPathLength = 256
	// eventIDPath is what partitions the records of a target that names no path.
	// https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_KinesisParameters.html
	eventIDPath = "$.id"
)

// StreamPublisher puts a record on the Kinesis stream that streamARN names, for
// stream targets. The server wiring layer provides an implementation backed by
// the Kinesis storage. A failure that no retry can fix is a *DeliveryError; any
// other is retried.
type StreamPublisher interface {
	PutRecord(ctx context.Context, streamARN string, data []byte, partitionKey string) error
}

// SetStreamPublisher installs the publisher that delivers events to Kinesis
// stream targets. It is called by the server wiring layer after all services
// have been registered; without it stream targets are only recorded.
func (s *MemoryStorage) SetStreamPublisher(p StreamPublisher) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.streamPublisher = p
}

// isKinesisStreamArn reports whether arn is a Kinesis stream ARN.
func isKinesisStreamArn(arn string) bool {
	return strings.Contains(arn, ":kinesis:") && strings.Contains(arn, ":stream/")
}

// deliverToKinesis puts payload on a stream target. event is the matched event,
// in which the partition key is looked up.
func (s *MemoryStorage) deliverToKinesis(streams StreamPublisher, target *Target, event, payload []byte) error {
	key, err := partitionKey(target.KinesisParameters, event)
	if err != nil {
		return err
	}

	if err := streams.PutRecord(s.deliveryCtx, target.Arn, payload, key); err != nil {
		return fmt.Errorf("failed to deliver event to Kinesis: %w", err)
	}

	s.logger.Info("delivered event to Kinesis", "stream", target.Arn)

	return nil
}

// partitionKey returns the partition key of the record of an event: the string
// or number at the path of the target, or else the ID of the event.
func partitionKey(params *KinesisParameters, event []byte) (string, error) {
	path := eventIDPath
	if params != nil {
		path = params.PartitionKeyPath
	}

	switch value := extractJSONPathBytes(event, path).(type) {
	case string:
		if value != "" {
			return value, nil
		}
	case json.Number:
		return value.String(), nil
	}

	return "", &DeliveryError{
		Code:    ErrorCodeInvalidParameter,
		Message: "PartitionKeyPath does not match a string or number in the event: " + path,
	}
}

// validateKinesisParameters checks that a partition key path is a JSON path.
func validateKinesisParameters(p *KinesisParameters) error {
	if p == nil {
		return nil
	}

	if !strings.HasPrefix(p.PartitionKeyPath, "$") || len(p.PartitionKeyPath) > maxPartitionKeyPathLength {
		return fmt.Errorf("KinesisParameters.PartitionKeyPath (a JSON path of at most %d characters)", maxPartitionKeyPathLength)
	}

	return nil
}
