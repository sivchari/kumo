package server

import (
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/firehose"
	"github.com/sivchari/kumo/internal/service/s3"
)

// wireFirehose gives the delivery streams of Firehose what they deliver to: the
// buckets of the S3 service.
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

	delivery.SetTargets(firehose.Targets{Objects: buckets})
}
