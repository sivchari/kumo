package cloudwatchlogs

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/cloudwatchlogs/filterpattern"
)

const (
	// maxMetricDataBatch is how many datapoints one call publishes, which is
	// what PutMetricData takes.
	maxMetricDataBatch = 1000
	// maxMetricMagnitude is the largest value CloudWatch takes, and its
	// negation the smallest.
	maxMetricMagnitude = 0x1p360
	// maxPartitionKeyLength is how long a Kinesis partition key can be.
	maxPartitionKeyLength = 256
	// distributionByLogStream and distributionRandom are how a subscription
	// filter groups what it sends to Kinesis.
	distributionByLogStream = "ByLogStream"
	distributionRandom      = "Random"
)

// MetricPublisher publishes the datapoints of metric filters to CloudWatch.
type MetricPublisher interface {
	PublishMetricData(ctx context.Context, namespace string, data []service.MetricDatapoint) error
}

// Destinations reaches the resources that subscription filters name by ARN.
type Destinations interface {
	// Exists reports whether there is a resource at the ARN to deliver to.
	Exists(ctx context.Context, arn string) bool
	// Deliver hands data to the resource. The partition key counts for a
	// Kinesis stream only.
	Deliver(ctx context.Context, arn, partitionKey string, data []byte) error
}

// ingestion is the events one PutLogEvents stored, and the filters their log
// group had then.
type ingestion struct {
	logGroup      string
	logStream     string
	events        []subscriptionEvent
	metrics       []*MetricFilter
	subscriptions []*SubscriptionFilter
}

// subscriptionEvent is a log event as a subscription delivers it.
type subscriptionEvent struct {
	ID              string            `json:"id"`
	Timestamp       int64             `json:"timestamp"`
	Message         string            `json:"message"`
	ExtractedFields map[string]string `json:"extractedFields,omitempty"`
}

// subscriptionData is what a subscription delivers, before it is compressed.
type subscriptionData struct {
	MessageType         string              `json:"messageType"`
	Owner               string              `json:"owner"`
	LogGroup            string              `json:"logGroup"`
	LogStream           string              `json:"logStream"`
	SubscriptionFilters []string            `json:"subscriptionFilters"`
	LogEvents           []subscriptionEvent `json:"logEvents"`
}

// lambdaSubscriptionEvent is what a subscribed Lambda function is invoked with.
type lambdaSubscriptionEvent struct {
	AWSLogs struct {
		// Data is the compressed subscriptionData, which JSON holds in base64.
		Data []byte `json:"data"`
	} `json:"awslogs"`
}

// publishMetrics publishes what the metric filters read in the events. A failure
// does not undo the ingestion, so it is only logged.
func (s *Service) publishMetrics(ctx context.Context, in *ingestion) {
	if s.metrics == nil {
		return
	}

	for _, filter := range in.metrics {
		matches, err := filterpattern.Parse(*filter.FilterPattern)
		if err != nil {
			slog.Error("metric filter has an unreadable pattern", "logGroup", in.logGroup, "filter", filter.FilterName, "error", err)

			continue
		}

		for _, transformation := range filter.MetricTransformations {
			data := metricData(&transformation, *filter.FilterPattern, matches, in.events)

			for batch := range slices.Chunk(data, maxMetricDataBatch) {
				if err := s.metrics.PublishMetricData(ctx, transformation.MetricNamespace, batch); err != nil {
					slog.Error("failed to publish the metric of a metric filter", "logGroup", in.logGroup, "filter", filter.FilterName, "error", err)
				}
			}
		}
	}
}

// metricData returns the datapoints of the events, each at the time of its
// event: the value of an event the pattern selects, and the default value, if
// there is one, for any other.
func metricData(t *MetricTransformation, pattern string, matches filterpattern.Matcher, events []subscriptionEvent) []service.MetricDatapoint {
	fields := filterpattern.Fields(pattern)

	var data []service.MetricDatapoint

	for _, event := range events {
		datum := service.MetricDatapoint{MetricName: t.MetricName, Timestamp: time.UnixMilli(event.Timestamp), Unit: t.Unit}

		if !matches(event.Message) {
			if t.DefaultValue != nil {
				datum.Value = *t.DefaultValue
				data = append(data, datum)
			}

			continue
		}

		var extracted map[string]string
		if fields != nil {
			extracted = fields(event.Message)
		}

		resolve := func(written string) (string, bool) {
			if !strings.HasPrefix(written, "$") {
				return written, true
			}

			if value, ok := extracted[written]; ok {
				return value, true
			}

			return filterpattern.Select(written, event.Message)
		}

		value, ok := resolve(t.MetricValue)
		if !ok {
			continue
		}

		// One value CloudWatch refuses would lose the whole batch.
		number, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(number) || math.Abs(number) > maxMetricMagnitude {
			continue
		}

		datum.Value = number

		if datum.Dimensions, ok = dimensionValues(t.Dimensions, resolve); ok {
			data = append(data, datum)
		}
	}

	return data
}

// dimensionValues returns the dimensions of a datapoint, and false when the
// event lacks one of them.
func dimensionValues(declared map[string]string, resolve func(string) (string, bool)) (map[string]string, bool) {
	values := make(map[string]string, len(declared))

	for _, name := range slices.Sorted(maps.Keys(declared)) {
		value, ok := resolve(declared[name])
		if !ok || value == "" {
			return nil, false
		}

		values[name] = value
	}

	return values, true
}

// deliverSubscriptions sends each subscription filter the events it selects. A
// failure does not undo the ingestion, so it is only logged.
func (s *Service) deliverSubscriptions(ctx context.Context, in *ingestion) {
	if s.destinations == nil {
		return
	}

	for _, filter := range in.subscriptions {
		events := selectedEvents(*filter.FilterPattern, in.events)
		if len(events) == 0 {
			continue
		}

		if err := s.deliver(ctx, filter, in, events); err != nil {
			slog.Error("failed to deliver to the destination of a subscription filter", "logGroup", in.logGroup, "filter", filter.FilterName, "error", err)
		}
	}
}

// selectedEvents returns the events the pattern selects, with the fields a
// space-delimited one reads in them.
func selectedEvents(pattern string, events []subscriptionEvent) []subscriptionEvent {
	matches, err := filterpattern.Parse(pattern)
	if err != nil {
		slog.Error("subscription filter has an unreadable pattern", "error", err)

		return nil
	}

	fields := filterpattern.Fields(pattern)

	var selected []subscriptionEvent

	for _, event := range events {
		if !matches(event.Message) {
			continue
		}

		if fields != nil {
			event.ExtractedFields = map[string]string{}
			for name, value := range fields(event.Message) {
				event.ExtractedFields[strings.TrimPrefix(name, "$")] = value
			}
		}

		selected = append(selected, event)
	}

	return selected
}

// deliver sends the events to the destination of the filter, compressed with
// gzip, and for a Lambda function inside the awslogs document.
func (s *Service) deliver(ctx context.Context, filter *SubscriptionFilter, in *ingestion, events []subscriptionEvent) error {
	data, err := compress(&subscriptionData{
		MessageType:         "DATA_MESSAGE",
		Owner:               service.AccountID(),
		LogGroup:            in.logGroup,
		LogStream:           in.logStream,
		SubscriptionFilters: []string{filter.FilterName},
		LogEvents:           events,
	})
	if err != nil {
		return err
	}

	if destinationService(filter.DestinationARN) == serviceLambda {
		var event lambdaSubscriptionEvent

		event.AWSLogs.Data = data

		if data, err = json.Marshal(&event); err != nil {
			return fmt.Errorf("failed to encode the Lambda event: %w", err)
		}
	}

	if err := s.destinations.Deliver(ctx, filter.DestinationARN, partitionKey(filter.Distribution, in.logStream), data); err != nil {
		return fmt.Errorf("failed to deliver to %s: %w", filter.DestinationARN, err)
	}

	return nil
}

func compress(data *subscriptionData) ([]byte, error) {
	var compressed bytes.Buffer

	writer := gzip.NewWriter(&compressed)
	if err := json.NewEncoder(writer).Encode(data); err != nil {
		return nil, fmt.Errorf("failed to compress the log events: %w", err)
	}

	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("failed to compress the log events: %w", err)
	}

	return compressed.Bytes(), nil
}

// partitionKey returns the key of a Kinesis record: the log stream unless the
// filter spreads the records.
func partitionKey(distribution, logStream string) string {
	switch {
	case distribution == distributionRandom:
		return uuid.NewString()
	case len(logStream) > maxPartitionKeyLength:
		return namesHash(logStream)
	default:
		return logStream
	}
}
