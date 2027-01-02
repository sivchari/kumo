package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/sivchari/kumo/internal/awsname"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/firehose"
	"github.com/sivchari/kumo/internal/service/lambda"
	"github.com/sivchari/kumo/internal/service/s3"
)

// wireFirehose gives the delivery streams of Firehose what they deliver to: the
// buckets of the S3 service, and the functions that transform records.
func wireFirehose(registry *service.Registry) {
	firehoseSvc, ok := registry.Get("firehose")
	if !ok {
		return
	}

	s3Svc, ok := registry.Get("s3")
	if !ok {
		return
	}

	delivery, ok := firehoseSvc.(*firehose.Service)
	if !ok {
		return
	}

	buckets, ok := s3Svc.(*s3.Service)
	if !ok {
		return
	}

	targets := firehose.Targets{Objects: buckets}

	if svc, ok := registry.Get("lambda"); ok {
		if functions, ok := svc.(*lambda.Service); ok {
			targets.Functions = &firehoseFunctions{lambda: functions}
		}
	}

	delivery.SetTargets(targets)
}

// firehoseFunctions invokes the function that a processor names by its ARN.
type firehoseFunctions struct {
	lambda *lambda.Service
}

// InvokeFunction invokes the function synchronously.
func (f *firehoseFunctions) InvokeFunction(ctx context.Context, functionARN string, payload []byte) (result []byte, functionError string, err error) {
	result, functionError, err = f.lambda.InvokeSync(ctx, awsname.LambdaFunctionName(functionARN), payload)

	var refused *lambda.FunctionError

	switch {
	case errors.As(err, &refused) && refused.Type == lambda.ErrResourceNotFound:
		return nil, "", fmt.Errorf("%w: %w", firehose.ErrFunctionNotFound, err)
	case err != nil:
		return nil, "", fmt.Errorf("invocation failed: %w", err)
	default:
		return result, functionError, nil
	}
}
