package lambda

import (
	"cmp"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
)

// The batch sizes a mapping starts with: SQS has a smaller one than every
// other source.
// https://docs.aws.amazon.com/lambda/latest/api/API_CreateEventSourceMapping.html
const (
	defaultSQSBatchSize = 10
	defaultBatchSize    = 100
)

// streamMode is the ConsumptionMode of a Kafka mapping that names none.
const streamMode = "Stream"

// defaultBatchSizeOf returns the batch size of a new mapping that names none.
// sourceARN is empty for self-managed Apache Kafka.
func defaultBatchSizeOf(sourceARN string) int {
	source, err := arn.Parse(sourceARN)
	if err == nil && source.Service == "sqs" {
		return defaultSQSBatchSize
	}

	return defaultBatchSize
}

// newEventSourceMapping returns the mapping req asks for, with defaults
// applied.
func newEventSourceMapping(functionARN string, req *CreateEventSourceMappingRequest) *EventSourceMapping {
	enabled := req.Enabled == nil || *req.Enabled

	state := "Enabled"
	if !enabled {
		state = "Disabled"
	}

	return &EventSourceMapping{
		UUID:                           generateUUID(),
		FunctionArn:                    functionARN,
		EventSourceArn:                 req.EventSourceArn,
		State:                          state,
		BatchSize:                      cmp.Or(req.BatchSize, defaultBatchSizeOf(req.EventSourceArn)),
		MaximumBatchingWindowInSeconds: req.MaximumBatchingWindowInSeconds,
		Enabled:                        &enabled,
		LastModified:                   toUnixTimestamp(time.Now().UTC()),
		LastProcessingResult:           "No records processed",
		EventSourceSettings:            req.EventSourceSettings,
	}
}

// consumerGroup returns the consumer group ID c names, if any. c may be nil.
func (c *SelfManagedKafkaEventSourceConfig) consumerGroup() string {
	if c == nil {
		return ""
	}

	return c.ConsumerGroupID
}

// consumerGroupConflictLocked refuses a consumer group ID that another mapping
// has: it must be unique among all Kafka event sources. The caller must hold
// s.mu.
// https://docs.aws.amazon.com/lambda/latest/dg/kafka-consumer-group-id.html
func (s *MemoryStorage) consumerGroupConflictLocked(group string) error {
	if group == "" {
		return nil
	}

	for id, m := range s.EventSourceMappings {
		if m.SelfManagedKafkaEventSourceConfig.consumerGroup() == group {
			return &FunctionError{
				Type: ErrResourceConflict,
				Message: fmt.Sprintf("The consumer group ID %q is already used by the event source mapping with UUID %s",
					group, id),
			}
		}
	}

	return nil
}

// checkKafkaUpdate refuses to change the consumer group ID or the consumption
// mode of m: a mapping keeps both for life.
func (m *EventSourceMapping) checkKafkaUpdate(config *SelfManagedKafkaEventSourceConfig) error {
	if config == nil {
		return nil
	}

	var current SelfManagedKafkaEventSourceConfig
	if m.SelfManagedKafkaEventSourceConfig != nil {
		current = *m.SelfManagedKafkaEventSourceConfig
	}

	var changed string

	switch {
	case current.ConsumerGroupID != "" && config.ConsumerGroupID != "" && config.ConsumerGroupID != current.ConsumerGroupID:
		changed = "ConsumerGroupId"
	case config.ConsumptionMode != "" && config.ConsumptionMode != cmp.Or(current.ConsumptionMode, streamMode):
		changed = "ConsumptionMode"
	default:
		return nil
	}

	return &FunctionError{Type: ErrInvalidParameterValue, Message: changed + " cannot be updated"}
}

// applyKafkaUpdate replaces the source access configurations and the schema
// registry of m that are present in req.
func (m *EventSourceMapping) applyKafkaUpdate(req *UpdateEventSourceMappingRequest) {
	if req.SourceAccessConfigurations != nil {
		m.SourceAccessConfigurations = req.SourceAccessConfigurations
	}

	config := req.SelfManagedKafkaEventSourceConfig
	if config == nil || config.SchemaRegistryConfig == nil {
		return
	}

	// Copies of the mapping share the old config, so it is replaced, not changed.
	var updated SelfManagedKafkaEventSourceConfig
	if m.SelfManagedKafkaEventSourceConfig != nil {
		updated = *m.SelfManagedKafkaEventSourceConfig
	}

	updated.SchemaRegistryConfig = config.SchemaRegistryConfig
	m.SelfManagedKafkaEventSourceConfig = &updated
}
