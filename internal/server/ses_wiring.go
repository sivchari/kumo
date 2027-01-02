package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/eventbridge"
	"github.com/sivchari/kumo/internal/service/firehose"
	"github.com/sivchari/kumo/internal/service/sesv2"
	"github.com/sivchari/kumo/internal/service/sns"
)

// metricPublisher records datapoints. It stands for the CloudWatch service,
// which this package cannot import.
type metricPublisher interface {
	PublishMetricData(ctx context.Context, namespace string, data []service.MetricDatapoint) error
}

// wireSESEvents lets the event destinations of SES configuration sets receive
// the events of messages: SNS topics, EventBridge buses, Firehose delivery
// streams and CloudWatch metrics.
//
// Without this wiring the destinations are only recorded.
func wireSESEvents(registry *service.Registry) {
	sesSvc, ok := registry.Get("sesv2")
	if !ok {
		return
	}

	sesTyped, ok := sesSvc.(*sesv2.Service)
	if !ok {
		return
	}

	publisher := &sesEventPublisher{}

	if svc, ok := registry.Get("sns"); ok {
		if typed, ok := svc.(*sns.Service); ok {
			publisher.topics = typed.Storage()
		}
	}

	if svc, ok := registry.Get("events"); ok {
		if typed, ok := svc.(*eventbridge.Service); ok {
			publisher.buses = typed.Storage()
		}
	}

	if svc, ok := registry.Get("firehose"); ok {
		if typed, ok := svc.(*firehose.Service); ok {
			publisher.streams = typed.Storage()
		}
	}

	if svc, ok := registry.Get("monitoring"); ok {
		publisher.metrics, _ = svc.(metricPublisher)
	}

	sesTyped.Storage().SetEventPublisher(publisher)
}

// sesEventPublisher delivers SES events to the services that are registered.
type sesEventPublisher struct {
	topics  sns.Storage
	buses   eventbridge.Storage
	streams firehose.Storage
	metrics metricPublisher
}

// PublishEvent delivers event to the place that destination names.
func (p *sesEventPublisher) PublishEvent(ctx context.Context, destination *sesv2.EventDestination, event *sesv2.MessageEvent) error {
	record, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to encode the event: %w", err)
	}

	switch {
	case destination.SnsDestination != nil && p.topics != nil:
		return p.publishToTopic(ctx, destination.SnsDestination.TopicArn, record)
	case destination.EventBridgeDestination != nil && p.buses != nil:
		return p.putOnBus(ctx, destination.EventBridgeDestination.EventBusArn, event.Mail.SourceArn, record)
	case destination.KinesisFirehoseDestination != nil && p.streams != nil:
		return p.putRecord(ctx, destination.KinesisFirehoseDestination.DeliveryStreamArn, record)
	case destination.CloudWatchDestination != nil && p.metrics != nil:
		return p.countEvent(ctx, destination.CloudWatchDestination.DimensionValues(event), event.EventType)
	}

	return nil
}

// countEvent adds one to the SES metric of the event type.
func (p *sesEventPublisher) countEvent(ctx context.Context, dimensions map[string]string, eventType string) error {
	point := service.MetricDatapoint{
		MetricName: eventType, Value: 1, Timestamp: time.Now(), Unit: "Count", Dimensions: dimensions,
	}
	if err := p.metrics.PublishMetricData(ctx, "AWS/SES", []service.MetricDatapoint{point}); err != nil {
		return fmt.Errorf("failed to count the event: %w", err)
	}

	return nil
}

func (p *sesEventPublisher) publishToTopic(ctx context.Context, topicARN string, record []byte) error {
	if _, err := p.topics.Publish(ctx, topicARN, string(record), "", "", "", "", nil); err != nil {
		return fmt.Errorf("failed to publish the event: %w", err)
	}

	return nil
}

func (p *sesEventPublisher) putOnBus(ctx context.Context, busARN, identityARN string, record []byte) error {
	_, bus, _ := strings.Cut(busARN, ":event-bus/")

	results, err := p.buses.PutEvents(ctx, []eventbridge.PutEventsRequestEntry{{
		Source:       "aws.ses",
		DetailType:   "Email Sent",
		Detail:       string(record),
		EventBusName: bus,
		Resources:    []string{identityARN},
	}})
	if err != nil {
		return fmt.Errorf("failed to put the event: %w", err)
	}

	for _, result := range results {
		if result.ErrorCode != "" {
			return fmt.Errorf("%w: %s: %s", errEventRejected, result.ErrorCode, result.ErrorMessage)
		}
	}

	return nil
}

func (p *sesEventPublisher) putRecord(ctx context.Context, streamARN string, record []byte) error {
	_, stream, _ := strings.Cut(streamARN, ":deliverystream/")

	if _, err := p.streams.PutRecord(ctx, stream, firehose.Record{Data: append(record, '\n')}); err != nil {
		return fmt.Errorf("failed to put the record: %w", err)
	}

	return nil
}
