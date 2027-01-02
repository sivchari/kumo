package lambda

import (
	"cmp"
	"fmt"
	"maps"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/google/uuid"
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

// sqsService is the service of the ARN of an SQS queue.
const sqsService = "sqs"

// defaultBatchSizeOf returns the batch size of a new mapping that names none.
// sourceARN is empty for self-managed Apache Kafka.
func defaultBatchSizeOf(sourceARN string) int {
	source, err := arn.Parse(sourceARN)
	if err == nil && source.Service == sqsService {
		return defaultSQSBatchSize
	}

	return defaultBatchSize
}

// newEventSourceMapping returns the mapping req asks for, with defaults
// applied, or an error if a setting is not valid.
func newEventSourceMapping(functionARN string, req *CreateEventSourceMappingRequest) (*EventSourceMapping, error) {
	id := uuid.NewString()
	m := &EventSourceMapping{
		UUID:                           id,
		EventSourceMappingArn:          mappingARN(functionARN, id),
		Tags:                           maps.Clone(req.Tags),
		FunctionArn:                    functionARN,
		EventSourceArn:                 req.EventSourceArn,
		BatchSize:                      cmp.Or(req.BatchSize, defaultBatchSizeOf(req.EventSourceArn)),
		MaximumBatchingWindowInSeconds: req.MaximumBatchingWindowInSeconds,
		LastModified:                   toUnixTimestamp(time.Now().UTC()),
		LastProcessingResult:           "No records processed",
		EventSourceSettings:            req.EventSourceSettings,
	}
	m.setEnabled(req.Enabled == nil || *req.Enabled)
	m.dropEmpty()

	if err := m.checkSettings(); err != nil {
		return nil, err
	}

	if err := m.checkBatch(); err != nil {
		return nil, err
	}

	if err := m.checkStartingPosition(); err != nil {
		return nil, err
	}

	m.applyStreamDefaults()

	return m, nil
}

// updated returns m with the changes req asks for, or an error if one is not
// valid. m is not changed.
func (m *EventSourceMapping) updated(req *UpdateEventSourceMappingRequest) (*EventSourceMapping, error) {
	if err := m.checkKafkaUpdate(req); err != nil {
		return nil, err
	}

	// Not clone, which leaves out the tags.
	copied := *m
	out := &copied
	out.BatchSize = cmp.Or(req.BatchSize, m.BatchSize)

	if window := req.MaximumBatchingWindowInSeconds; window != nil {
		out.MaximumBatchingWindowInSeconds = *window
	}

	if req.Enabled != nil {
		out.setEnabled(*req.Enabled)
	}

	out.merge(&req.ProcessingSettings)
	out.dropEmpty()
	out.applyKafkaUpdate(req)
	out.LastModified = toUnixTimestamp(time.Now().UTC())

	if err := out.checkSettings(); err != nil {
		return nil, err
	}

	// A mapping saved by kumo v0.35.0 or earlier may break the batch rules, which
	// must not stop an update that leaves its batching alone.
	if req.setsBatching() {
		if err := out.checkBatch(); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// mappingARN returns the ARN of the mapping with the UUID, which is in the
// partition, region and account of the function it invokes.
func mappingARN(functionARN, uuid string) string {
	parsed, err := arn.Parse(functionARN)
	if err != nil {
		return ""
	}

	parsed.Resource = "event-source-mapping:" + uuid

	return parsed.String()
}

// setEnabled turns the mapping on or off.
func (m *EventSourceMapping) setEnabled(enabled bool) {
	m.Enabled = &enabled
	m.State = "Disabled"

	if enabled {
		m.State = "Enabled"
	}
}

// consumerGroup returns the consumer group ID of a mapping of either kind of
// Kafka cluster, if it names one.
func (s *EventSourceSettings) consumerGroup() string {
	switch {
	case s.SelfManagedKafkaEventSourceConfig != nil:
		return s.SelfManagedKafkaEventSourceConfig.ConsumerGroupID
	case s.AmazonManagedKafkaEventSourceConfig != nil:
		return s.AmazonManagedKafkaEventSourceConfig.ConsumerGroupID
	default:
		return ""
	}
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
		if m.consumerGroup() == group {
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
func (m *EventSourceMapping) checkKafkaUpdate(req *UpdateEventSourceMappingRequest) error {
	if msk := req.AmazonManagedKafkaEventSourceConfig; msk != nil &&
		msk.ConsumerGroupID != "" && msk.ConsumerGroupID != m.consumerGroup() {
		return invalidSetting("ConsumerGroupId cannot be updated")
	}

	config := req.SelfManagedKafkaEventSourceConfig
	if config == nil {
		return nil
	}

	var current SelfManagedKafkaEventSourceConfig
	if m.SelfManagedKafkaEventSourceConfig != nil {
		current = *m.SelfManagedKafkaEventSourceConfig
	}

	var changed string

	switch {
	case config.ConsumerGroupID != "" && config.ConsumerGroupID != current.ConsumerGroupID:
		changed = "ConsumerGroupId"
	case config.ConsumptionMode != "" && config.ConsumptionMode != cmp.Or(current.ConsumptionMode, streamMode):
		changed = "ConsumptionMode"
	default:
		return nil
	}

	return invalidSetting("%s cannot be updated", changed)
}

// applyKafkaUpdate replaces the source access configurations and the schema
// registry of m that are present in req.
func (m *EventSourceMapping) applyKafkaUpdate(req *UpdateEventSourceMappingRequest) {
	if req.SourceAccessConfigurations != nil {
		m.SourceAccessConfigurations = req.SourceAccessConfigurations
	}

	// Copies of the mapping share the old configs, so one is replaced, not
	// changed.
	if msk := req.AmazonManagedKafkaEventSourceConfig; msk != nil && msk.SchemaRegistryConfig != nil {
		var updated AmazonManagedKafkaEventSourceConfig
		if m.AmazonManagedKafkaEventSourceConfig != nil {
			updated = *m.AmazonManagedKafkaEventSourceConfig
		}

		updated.SchemaRegistryConfig = msk.SchemaRegistryConfig
		m.AmazonManagedKafkaEventSourceConfig = &updated
	}

	config := req.SelfManagedKafkaEventSourceConfig
	if config == nil || config.SchemaRegistryConfig == nil {
		return
	}

	var updated SelfManagedKafkaEventSourceConfig
	if m.SelfManagedKafkaEventSourceConfig != nil {
		updated = *m.SelfManagedKafkaEventSourceConfig
	}

	updated.SchemaRegistryConfig = config.SchemaRegistryConfig
	m.SelfManagedKafkaEventSourceConfig = &updated
}
