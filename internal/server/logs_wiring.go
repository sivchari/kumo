package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sivchari/kumo/internal/awsname"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/cloudwatchlogs"
	"github.com/sivchari/kumo/internal/service/firehose"
	"github.com/sivchari/kumo/internal/service/kinesis"
	"github.com/sivchari/kumo/internal/service/lambda"
)

// errNoDestination is what a subscription filter gets of an ARN that names
// nothing kumo delivers to.
var errNoDestination = errors.New("server: no such destination")

// wireLogsFilters connects the filters of CloudWatch Logs: metric filters to
// CloudWatch, and subscription filters to Lambda, Kinesis and Firehose.
func wireLogsFilters(registry *service.Registry) {
	logsSvc, ok := registry.Get("logs")
	if !ok {
		return
	}

	logs, ok := logsSvc.(*cloudwatchlogs.Service)
	if !ok {
		return
	}

	// CloudWatch is reached by interface, as its package imports this one.
	if cwSvc, ok := registry.Get("monitoring"); ok {
		if publisher, ok := cwSvc.(cloudwatchlogs.MetricPublisher); ok {
			logs.SetMetricPublisher(publisher)
		}
	}

	destinations := &logsDestinations{}

	if svc, ok := registry.Get("lambda"); ok {
		destinations.lambda, _ = svc.(*lambda.Service)
	}

	if svc, ok := registry.Get("kinesis"); ok {
		if typed, ok := svc.(*kinesis.Service); ok {
			destinations.kinesis = typed.Storage()
		}
	}

	if svc, ok := registry.Get("firehose"); ok {
		if typed, ok := svc.(*firehose.Service); ok {
			destinations.firehose = typed.Storage()
		}
	}

	logs.SetDestinations(destinations)
}

// logsDestinations reaches the destinations of subscription filters. A service
// that is not there is nil.
type logsDestinations struct {
	lambda   *lambda.Service
	kinesis  kinesis.Storage
	firehose firehose.Storage
}

// Exists reports whether the ARN names a function, a stream or a delivery stream.
func (d *logsDestinations) Exists(ctx context.Context, arn string) bool {
	if name, ok := kinesisStreamName(arn); ok && d.kinesis != nil {
		_, _, _, err := d.kinesis.DescribeStream(ctx, name, 1, "")

		return err == nil
	}

	if name, ok := deliveryStreamName(arn); ok && d.firehose != nil {
		_, err := d.firehose.DescribeDeliveryStream(ctx, name, 1, "")

		return err == nil
	}

	if isFunctionARN(arn) && d.lambda != nil {
		_, err := d.lambda.Storage().ResolveFunction(ctx, awsname.LambdaFunctionName(arn), 0)

		return err == nil
	}

	return false
}

// Deliver hands data to the destination the ARN names.
func (d *logsDestinations) Deliver(ctx context.Context, arn, partitionKey string, data []byte) error {
	var err error

	if name, ok := kinesisStreamName(arn); ok && d.kinesis != nil {
		_, _, err = d.kinesis.PutRecord(ctx, name, data, partitionKey, "")
	} else if name, ok := deliveryStreamName(arn); ok && d.firehose != nil {
		_, err = d.firehose.PutRecord(ctx, name, firehose.Record{Data: data})
	} else if isFunctionARN(arn) && d.lambda != nil {
		err = d.lambda.InvokeAsync(ctx, awsname.LambdaFunctionName(arn), data)
	} else {
		err = errNoDestination
	}

	if err != nil {
		return fmt.Errorf("delivery failed: %w", err)
	}

	return nil
}

func kinesisStreamName(arn string) (string, bool) {
	return resourceName(arn, "kinesis", "stream/")
}

func deliveryStreamName(arn string) (string, bool) {
	return resourceName(arn, "firehose", "deliverystream/")
}

func isFunctionARN(arn string) bool {
	_, ok := resourceName(arn, "lambda", "function:")

	return ok
}

// resourceName returns what follows kind in the resource of an ARN of the
// service.
func resourceName(arn, serviceName, kind string) (string, bool) {
	// arn:partition:service:region:account:resource
	parts := strings.SplitN(arn, ":", 6)
	if len(parts) != 6 || parts[0] != "arn" || parts[2] != serviceName {
		return "", false
	}

	name, ok := strings.CutPrefix(parts[5], kind)

	return name, ok && name != ""
}
