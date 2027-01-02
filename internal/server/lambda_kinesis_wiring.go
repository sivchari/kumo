package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/arn"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/kinesis"
	"github.com/sivchari/kumo/internal/service/lambda"
	"github.com/sivchari/kumo/internal/service/s3"
	"github.com/sivchari/kumo/internal/service/sns"
	"github.com/sivchari/kumo/internal/service/sqs"
)

// maxRecordsPerRead is the most records GetRecords returns at once.
const maxRecordsPerRead = 10000

// errUnknownDestination reports an on-failure destination kumo cannot send to.
var errUnknownDestination = errors.New("server: kumo cannot send to the destination")

// wireKinesisToLambda lets Lambda event source mappings read Kinesis streams,
// in process.
//
// Without this wiring a mapping is stored and invokes nothing.
func wireKinesisToLambda(registry *service.Registry) {
	lambdaSvc, ok := registry.Get("lambda")
	if !ok {
		return
	}

	lambdaTyped, ok := lambdaSvc.(*lambda.Service)
	if !ok {
		return
	}

	storage, ok := kinesisStorage(registry)
	if !ok {
		return
	}

	lambdaTyped.SetStreamSource(&kinesisStreamSource{storage: storage})
	lambdaTyped.SetDestinationSender(&mappingDestinationSender{registry: registry})
}

// kinesisStorage returns the Kinesis in-memory storage, or false when the
// service is not registered or is backed by another implementation.
func kinesisStorage(registry *service.Registry) (*kinesis.MemoryStorage, bool) {
	svc, ok := registry.Get("kinesis")
	if !ok {
		return nil, false
	}

	typed, ok := svc.(*kinesis.Service)
	if !ok {
		return nil, false
	}

	storage, ok := typed.Storage().(*kinesis.MemoryStorage)

	return storage, ok
}

// kinesisStreamSource adapts the Kinesis storage to the Lambda StreamSource
// interface.
type kinesisStreamSource struct {
	storage *kinesis.MemoryStorage
}

// Describe returns the stream that sourceARN names, with all of its shards.
func (s *kinesisStreamSource) Describe(ctx context.Context, sourceARN string) (*lambda.SourceStream, error) {
	stream, err := s.storage.SourceStream(ctx, sourceARN)
	if err != nil {
		return nil, fmt.Errorf("lambda source: %w", err)
	}

	source := &lambda.SourceStream{
		ARN:       stream.StreamARN,
		CreatedAt: stream.StreamCreationTimestamp,
		Retention: time.Duration(stream.RetentionPeriodHours) * time.Hour,
	}

	for after := ""; ; {
		shards, next, err := s.storage.ListShards(ctx, stream.StreamName, after, 0)
		if err != nil {
			return nil, fmt.Errorf("lambda source: %w", err)
		}

		for _, shard := range shards {
			var parents []string

			for _, parent := range []string{shard.ParentShardID, shard.AdjacentParentShardID} {
				if parent != "" {
					parents = append(parents, parent)
				}
			}

			source.Shards = append(source.Shards, lambda.SourceShard{ID: shard.ShardID, Parents: parents})
		}

		if next == "" {
			return source, nil
		}

		after = next
	}
}

// Read returns up to limit records of a shard from the position.
func (s *kinesisStreamSource) Read(ctx context.Context, streamARN, shardID string, from lambda.StreamPosition, limit int) ([]lambda.StreamRecord, bool, error) {
	stream, err := s.storage.SourceStream(ctx, streamARN)
	if err != nil {
		return nil, false, fmt.Errorf("lambda source: %w", err)
	}

	iteratorType, at := kinesis.ShardIteratorTypeTrimHorizon, 0.0

	switch {
	case from.SequenceNumber != "":
		iteratorType = kinesis.ShardIteratorTypeAfterSequenceNumber
	case !from.Since.IsZero():
		iteratorType, at = kinesis.ShardIteratorTypeAtTimestamp, float64(from.Since.UnixMilli())/1000
	}

	iterator, err := s.storage.GetShardIterator(ctx, stream.StreamName, shardID, string(iteratorType), from.SequenceNumber, at)
	if err != nil {
		return nil, false, fmt.Errorf("lambda source: %w", err)
	}

	count := limit
	if count <= 0 || count > maxRecordsPerRead {
		count = maxRecordsPerRead
	}

	read, next, _, err := s.storage.GetRecords(ctx, iterator, int32(count))
	if err != nil {
		return nil, false, fmt.Errorf("lambda source: %w", err)
	}

	records := make([]lambda.StreamRecord, len(read))
	for i, record := range read {
		records[i] = lambda.StreamRecord{
			SequenceNumber: record.SequenceNumber,
			PartitionKey:   record.PartitionKey,
			Data:           record.Data,
			ArrivedAt:      record.ApproximateArrivalTimestamp,
		}
	}

	return records, next == "", nil
}

// mappingDestinationSender sends what Lambda event source mappings gave up on
// to SQS, SNS or S3, in process.
type mappingDestinationSender struct {
	registry *service.Registry
}

// Send sends body to the queue, topic or bucket destinationARN names. The key
// names the object of a bucket.
func (s *mappingDestinationSender) Send(ctx context.Context, destinationARN, key string, body []byte) error {
	parsed, err := arn.Parse(destinationARN)
	if err != nil {
		return fmt.Errorf("%w: %s", errUnknownDestination, destinationARN)
	}

	svc, ok := s.registry.Get(parsed.Service)
	if !ok {
		return fmt.Errorf("%w: %s", errUnknownDestination, destinationARN)
	}

	switch typed := svc.(type) {
	case *sqs.Service:
		queueURL := typed.BaseURL() + "/" + service.AccountID() + "/" + parsed.Resource
		_, err = typed.Storage().SendMessage(ctx, queueURL, string(body), 0, nil, "", "")
	case *sns.Service:
		_, err = typed.Storage().Publish(ctx, destinationARN, string(body), "", "", "", "", nil)
	case *s3.Service:
		err = typed.Deliver(ctx, parsed.Resource, key, body)
	default:
		return fmt.Errorf("%w: %s", errUnknownDestination, destinationARN)
	}

	if err != nil {
		return fmt.Errorf("failed to send to %s: %w", destinationARN, err)
	}

	return nil
}
