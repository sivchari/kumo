package lambda

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
)

// sourceKind is a kind of event source, as a bit so that a setting can name all
// the kinds that have it.
type sourceKind uint

// The kinds of event source.
const (
	sqsSource sourceKind = 1 << iota
	kinesisSource
	dynamoDBSource
	mskSource
	selfManagedKafkaSource
	mqSource
	documentDBSource

	streamSources = kinesisSource | dynamoDBSource
	kafkaSources  = mskSource | selfManagedKafkaSource
	// failedBatchSources are those whose failed records Lambda keeps itself.
	failedBatchSources = streamSources | kafkaSources
)

// The documented limits of the settings.
// https://docs.aws.amazon.com/lambda/latest/api/API_CreateEventSourceMapping.html
const (
	// infinite is how a record age and a number of retries say there is no
	// limit.
	infinite = -1
	// minRecordAge is the smallest finite age.
	// https://docs.aws.amazon.com/lambda/latest/dg/kafka-retry-configurations.html
	minRecordAge = 60
	maxRecordAge = 604800

	maxBatchSize      = 10000
	maxBatchingWindow = 300
	// maxUnwindowedBatchSize is the largest batch an SQS mapping may have without
	// a batching window, and any mapping of a FIFO queue in on-demand mode.
	maxUnwindowedBatchSize = 10

	maxRetryAttempts       = 10000
	maxParallelization     = 10
	maxTumblingWindow      = 900
	minConcurrency         = 2
	maxConcurrency         = 1000
	maxMinimumPollers      = 200
	minSQSPollers          = 2
	maxMaximumPollers      = 10000
	maxKafkaPollers        = 2000
	maxPollerGroupName     = 128
	maxMetrics             = 3
	maxPatternLength       = 4096
	maxFilters             = 5 // the default quota
	defaultParallelization = 1
)

// sourceKind returns the kind of m's event source, or zero if kumo does not know
// it.
func (m *EventSourceMapping) sourceKind() sourceKind {
	if m.EventSourceArn == "" {
		if m.SelfManagedEventSource != nil {
			return selfManagedKafkaSource
		}

		return 0
	}

	source, err := arn.Parse(m.EventSourceArn)
	if err != nil {
		return 0
	}

	return map[string]sourceKind{
		sqsService: sqsSource,
		"kinesis":  kinesisSource,
		"dynamodb": dynamoDBSource,
		"kafka":    mskSource,
		"mq":       mqSource,
		"rds":      documentDBSource,
	}[source.Service]
}

// applyStreamDefaults gives a mapping of a Kinesis or DynamoDB stream the values
// of the settings it was not given.
// https://docs.aws.amazon.com/lambda/latest/dg/services-kinesis-parameters.html
func (m *EventSourceMapping) applyStreamDefaults() {
	if m.sourceKind()&streamSources == 0 {
		return
	}

	m.BisectBatchOnFunctionError = cmp.Or(m.BisectBatchOnFunctionError, new(false))
	m.MaximumRecordAgeInSeconds = cmp.Or(m.MaximumRecordAgeInSeconds, new(infinite))
	m.MaximumRetryAttempts = cmp.Or(m.MaximumRetryAttempts, new(infinite))
	m.ParallelizationFactor = cmp.Or(m.ParallelizationFactor, new(defaultParallelization))
}

// merge replaces the settings of s with those that update has.
func (s *ProcessingSettings) merge(update *ProcessingSettings) {
	s.BisectBatchOnFunctionError = cmp.Or(update.BisectBatchOnFunctionError, s.BisectBatchOnFunctionError)
	s.DestinationConfig = cmp.Or(update.DestinationConfig, s.DestinationConfig)
	s.DocumentDBEventSourceConfig = cmp.Or(update.DocumentDBEventSourceConfig, s.DocumentDBEventSourceConfig)
	s.FilterCriteria = cmp.Or(update.FilterCriteria, s.FilterCriteria)
	s.KMSKeyArn = cmp.Or(update.KMSKeyArn, s.KMSKeyArn)
	s.MaximumRecordAgeInSeconds = cmp.Or(update.MaximumRecordAgeInSeconds, s.MaximumRecordAgeInSeconds)
	s.MaximumRetryAttempts = cmp.Or(update.MaximumRetryAttempts, s.MaximumRetryAttempts)
	s.MetricsConfig = cmp.Or(update.MetricsConfig, s.MetricsConfig)
	s.ParallelizationFactor = cmp.Or(update.ParallelizationFactor, s.ParallelizationFactor)
	s.ProvisionedPollerConfig = cmp.Or(update.ProvisionedPollerConfig, s.ProvisionedPollerConfig)
	s.ScalingConfig = cmp.Or(update.ScalingConfig, s.ScalingConfig)
	s.TumblingWindowInSeconds = cmp.Or(update.TumblingWindowInSeconds, s.TumblingWindowInSeconds)

	if update.FunctionResponseTypes != nil {
		s.FunctionResponseTypes = update.FunctionResponseTypes
	}

	if update.LoggingConfig != nil {
		s.LoggingConfig = update.LoggingConfig
	}
}

// dropEmpty removes the settings that are given empty.
func (s *ProcessingSettings) dropEmpty() {
	if d := s.DestinationConfig; d != nil && d.OnSuccess == nil && (d.OnFailure == nil || d.OnFailure.Destination == "") {
		s.DestinationConfig = nil
	}

	if f := s.FilterCriteria; f != nil && len(f.Filters) == 0 {
		s.FilterCriteria = nil
	}

	if m := s.MetricsConfig; m != nil && len(m.Metrics) == 0 {
		s.MetricsConfig = nil
	}

	if p := s.ProvisionedPollerConfig; p != nil && *p == (ProvisionedPollerConfig{}) {
		s.ProvisionedPollerConfig = nil
	}

	if c := s.ScalingConfig; c != nil && c.MaximumConcurrency == nil {
		s.ScalingConfig = nil
	}

	s.dropEmptyValues()
}

// dropEmptyValues is dropEmpty for the settings that have no type of their own.
func (s *ProcessingSettings) dropEmptyValues() {
	if s.KMSKeyArn != nil && *s.KMSKeyArn == "" {
		s.KMSKeyArn = nil
	}

	var logging map[string]any
	if json.Unmarshal(s.LoggingConfig, &logging) == nil && logging != nil && len(logging) == 0 {
		s.LoggingConfig = nil
	}
}

// setsBatching reports whether the request has a setting that checkBatch is
// about.
func (r *UpdateEventSourceMappingRequest) setsBatching() bool {
	return r.BatchSize != 0 || r.MaximumBatchingWindowInSeconds != nil || r.ProvisionedPollerConfig != nil
}

// checkSettings refuses a setting that m's event source does not have, and a
// value outside what is documented. The batch settings are left to checkBatch.
func (m *EventSourceMapping) checkSettings() error {
	for _, check := range []func() error{m.checkSources, m.checkRanges, m.checkValues, m.checkQueueMode} {
		if err := check(); err != nil {
			return err
		}
	}

	return nil
}

// checkSources refuses a setting that m's kind of event source does not have. A
// source kumo does not know may have any.
func (m *EventSourceMapping) checkSources() error {
	kind := m.sourceKind()
	if kind == 0 {
		return nil
	}

	for _, setting := range []struct {
		name    string
		set     bool
		sources sourceKind
	}{
		{"BisectBatchOnFunctionError", m.BisectBatchOnFunctionError != nil && *m.BisectBatchOnFunctionError, failedBatchSources},
		{"DestinationConfig", m.DestinationConfig != nil, failedBatchSources},
		{"MaximumRecordAgeInSeconds", m.MaximumRecordAgeInSeconds != nil, failedBatchSources},
		{"MaximumRetryAttempts", m.MaximumRetryAttempts != nil, failedBatchSources},
		{"ParallelizationFactor", m.ParallelizationFactor != nil, streamSources},
		{"TumblingWindowInSeconds", m.TumblingWindowInSeconds != nil, streamSources},
		{"FunctionResponseTypes", len(m.FunctionResponseTypes) > 0, failedBatchSources | sqsSource},
		{"FilterCriteria", m.FilterCriteria != nil, failedBatchSources | sqsSource | mqSource},
		{"ScalingConfig", m.ScalingConfig != nil, sqsSource},
		{"ProvisionedPollerConfig", m.ProvisionedPollerConfig != nil, kafkaSources | sqsSource},
		{"PollerGroupName", m.ProvisionedPollerConfig != nil && m.ProvisionedPollerConfig.PollerGroupName != "", kafkaSources},
		{"LoggingConfig", m.LoggingConfig != nil, kafkaSources},
		{"DocumentDBEventSourceConfig", m.DocumentDBEventSourceConfig != nil, documentDBSource},
		{"AmazonManagedKafkaEventSourceConfig", m.AmazonManagedKafkaEventSourceConfig != nil, mskSource},
		{"Queues", len(m.Queues) > 0, mqSource},
	} {
		if setting.set && setting.sources&kind == 0 {
			return invalidSetting("%s is not supported for this event source", setting.name)
		}
	}

	return nil
}

// checkRanges refuses a number outside its documented range.
func (m *EventSourceMapping) checkRanges() error {
	var concurrency, minPollers, maxPollers *int
	if m.ScalingConfig != nil {
		concurrency = m.ScalingConfig.MaximumConcurrency
	}

	if m.ProvisionedPollerConfig != nil {
		minPollers, maxPollers = m.ProvisionedPollerConfig.MinimumPollers, m.ProvisionedPollerConfig.MaximumPollers
	}

	fewest, most := m.sourceKind().pollerLimits()

	if age := m.MaximumRecordAgeInSeconds; age != nil && *age != infinite && (*age < minRecordAge || *age > maxRecordAge) {
		return invalidSetting("MaximumRecordAgeInSeconds must be %d or between %d and %d", infinite, minRecordAge, maxRecordAge)
	}

	for _, number := range []struct {
		name        string
		value       *int
		least, most int
	}{
		{"MaximumRetryAttempts", m.MaximumRetryAttempts, infinite, maxRetryAttempts},
		{"ParallelizationFactor", m.ParallelizationFactor, 1, maxParallelization},
		{"TumblingWindowInSeconds", m.TumblingWindowInSeconds, 0, maxTumblingWindow},
		{"MaximumConcurrency", concurrency, minConcurrency, maxConcurrency},
		{"MinimumPollers", minPollers, fewest, maxMinimumPollers},
		{"MaximumPollers", maxPollers, fewest, most},
	} {
		if v := number.value; v != nil && (*v < number.least || *v > number.most) {
			return invalidSetting("%s must be between %d and %d", number.name, number.least, number.most)
		}
	}

	if minPollers != nil && maxPollers != nil && *minPollers > *maxPollers {
		return invalidSetting("MinimumPollers must not be greater than MaximumPollers")
	}

	return nil
}

// checkValues refuses the other values that are not documented.
func (m *EventSourceMapping) checkValues() error {
	if d := m.DestinationConfig; d != nil {
		if d.OnSuccess != nil {
			return invalidSetting("OnSuccess is not supported for event source mappings")
		}

		if to := d.OnFailure.Destination; !strings.HasPrefix(to, "arn:") && !strings.HasPrefix(to, "kafka://") {
			return invalidSetting("%q is not a destination", to)
		}
	}

	if types := m.FunctionResponseTypes; len(types) > 1 || (len(types) == 1 && types[0] != "ReportBatchItemFailures") {
		return invalidSetting("FunctionResponseTypes takes ReportBatchItemFailures only")
	}

	if p := m.ProvisionedPollerConfig; p != nil && len(p.PollerGroupName) > maxPollerGroupName {
		return invalidSetting("PollerGroupName is longer than %d characters", maxPollerGroupName)
	}

	if c := m.DocumentDBEventSourceConfig; c != nil && !slices.Contains([]string{"", "Default", "UpdateLookup"}, c.FullDocument) {
		return invalidSetting("FullDocument must be UpdateLookup or Default")
	}

	if err := m.checkFilters(); err != nil {
		return err
	}

	return m.checkMetrics()
}

// checkBatch refuses a batch size or a batching window outside what m's event
// source takes.
//
// The reference asks streams, as it does SQS, for a window with a batch of more
// than 10. kumo does not: the CDK gives its stream mappings a batch of 100 and no
// window.
// https://docs.aws.amazon.com/lambda/latest/api/API_CreateEventSourceMapping.html
func (m *EventSourceMapping) checkBatch() error {
	size, window := m.BatchSize, m.MaximumBatchingWindowInSeconds

	switch {
	case size < 1 || size > maxBatchSize:
		return invalidSetting("BatchSize must be between 1 and %d", maxBatchSize)
	case window < 0 || window > maxBatchingWindow:
		return invalidSetting("MaximumBatchingWindowInSeconds must be between 0 and %d", maxBatchingWindow)
	case m.sourceKind() != sqsSource:
		return nil
	case strings.HasSuffix(m.EventSourceArn, ".fifo") && m.ProvisionedPollerConfig == nil &&
		(size > maxUnwindowedBatchSize || window > 0):
		return invalidSetting("A FIFO queue takes a BatchSize of at most %d and no batching window", maxUnwindowedBatchSize)
	case size > maxUnwindowedBatchSize && window == 0:
		return invalidSetting("MaximumBatchingWindowInSeconds must be at least 1 for a BatchSize over %d",
			maxUnwindowedBatchSize)
	}

	return nil
}

// checkQueueMode refuses what a Kafka mapping that consumes as a share group does
// not have.
func (m *EventSourceMapping) checkQueueMode() error {
	config := m.SelfManagedKafkaEventSourceConfig
	if config == nil || config.ConsumptionMode != "Queue" {
		return nil
	}

	if m.MaximumBatchingWindowInSeconds > 0 {
		return invalidSetting("MaximumBatchingWindowInSeconds is not supported in Queue consumption mode")
	}

	if retries := m.MaximumRetryAttempts; retries != nil && *retries == infinite {
		return invalidSetting("MaximumRetryAttempts %d is not supported in Queue consumption mode", infinite)
	}

	return nil
}

// pollerLimits returns the fewest event pollers a mapping of the kind may have
// and the most it may scale up to.
// https://docs.aws.amazon.com/lambda/latest/api/API_ProvisionedPollerConfig.html
func (k sourceKind) pollerLimits() (fewest, most int) {
	switch {
	case k == sqsSource:
		return minSQSPollers, maxMaximumPollers
	case k&kafkaSources != 0:
		return 1, maxKafkaPollers
	default:
		return 1, maxMaximumPollers
	}
}

// checkFilters refuses more filters than the quota and a pattern that is not a
// JSON object.
// https://docs.aws.amazon.com/lambda/latest/dg/invocation-eventfiltering.html
func (m *EventSourceMapping) checkFilters() error {
	if m.FilterCriteria == nil {
		return nil
	}

	if len(m.FilterCriteria.Filters) > maxFilters {
		return invalidSetting("FilterCriteria takes %d filters at most", maxFilters)
	}

	for _, filter := range m.FilterCriteria.Filters {
		var pattern map[string]any

		if len(filter.Pattern) > maxPatternLength || json.Unmarshal([]byte(filter.Pattern), &pattern) != nil || pattern == nil {
			return invalidSetting("Invalid filter pattern definition")
		}
	}

	return nil
}

// checkMetrics refuses a metric that does not exist or that only Kafka sources
// have.
func (m *EventSourceMapping) checkMetrics() error {
	if m.MetricsConfig == nil {
		return nil
	}

	if len(m.MetricsConfig.Metrics) > maxMetrics {
		return invalidSetting("Metrics takes %d values at most", maxMetrics)
	}

	kind := m.sourceKind()

	for _, metric := range m.MetricsConfig.Metrics {
		switch {
		case metric == "EventCount":
		case metric != "ErrorCount" && metric != "KafkaMetrics":
			return invalidSetting("%q is not a metric", metric)
		case kind != 0 && kind&kafkaSources == 0:
			return invalidSetting("%s is not supported for this event source", metric)
		}
	}

	return nil
}

func invalidSetting(format string, args ...any) error {
	return &FunctionError{Type: ErrInvalidParameterValue, Message: fmt.Sprintf(format, args...)}
}
