package kinesis

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// The range of a stream's retention period in hours. A stream starts with the
// shortest.
const (
	minRetentionHours = 24
	maxRetentionHours = 8760
)

// retention is how long the stream keeps a record.
func (s *Stream) retention() time.Duration {
	return time.Duration(s.RetentionPeriodHours) * time.Hour
}

// firstRetained returns the position of the first record that did not arrive
// before horizon.
func firstRetained(records []*Record, horizon time.Time) int {
	i := 0
	for i < len(records) && records[i].ApproximateArrivalTimestamp.Before(horizon) {
		i++
	}

	return i
}

// trimExpired drops the records of the shard that arrived before horizon.
func trimExpired(shard *ShardData, horizon time.Time) {
	shard.Records = slices.Delete(shard.Records, 0, firstRetained(shard.Records, horizon))
}

// IncreaseStreamRetentionPeriod keeps records longer. The current period is
// accepted, as Terraform asks for it when it creates a stream.
func (s *MemoryStorage) IncreaseStreamRetentionPeriod(_ context.Context, streamName string, hours int32) error {
	return s.setRetention(streamName, hours, func(current int32) bool { return hours >= current })
}

// DecreaseStreamRetentionPeriod keeps records for a shorter time.
func (s *MemoryStorage) DecreaseStreamRetentionPeriod(_ context.Context, streamName string, hours int32) error {
	return s.setRetention(streamName, hours, func(current int32) bool { return hours <= current })
}

func (s *MemoryStorage) setRetention(streamName string, hours int32, allowed func(current int32) bool) error {
	return s.updateStream(streamName, func(sd *StreamData) error {
		current := sd.Stream.RetentionPeriodHours
		if hours < minRetentionHours || hours > maxRetentionHours || !allowed(current) {
			return &ServiceError{
				Code: errInvalidArgument,
				Message: fmt.Sprintf("Requested retention period %d hours is not valid for a stream that keeps %d hours, between %d and %d",
					hours, current, minRetentionHours, maxRetentionHours),
			}
		}

		// Records that have expired stay gone when the period grows.
		horizon := time.Now().Add(-time.Duration(min(current, hours)) * time.Hour)
		for _, shard := range sd.Shards {
			trimExpired(shard, horizon)
		}

		sd.Stream.RetentionPeriodHours = hours

		return nil
	})
}

// IncreaseStreamRetentionPeriod handles the IncreaseStreamRetentionPeriod API.
func (s *Service) IncreaseStreamRetentionPeriod(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.increaseStreamRetentionPeriod)
}

func (s *Service) increaseStreamRetentionPeriod(ctx context.Context, req *StreamRetentionPeriodRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.IncreaseStreamRetentionPeriod(ctx, name, req.RetentionPeriodHours))
}

// DecreaseStreamRetentionPeriod handles the DecreaseStreamRetentionPeriod API.
func (s *Service) DecreaseStreamRetentionPeriod(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.decreaseStreamRetentionPeriod)
}

func (s *Service) decreaseStreamRetentionPeriod(ctx context.Context, req *StreamRetentionPeriodRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.DecreaseStreamRetentionPeriod(ctx, name, req.RetentionPeriodHours))
}
