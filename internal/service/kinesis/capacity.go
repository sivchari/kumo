package kinesis

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

const (
	// The default quotas of an account in us-east-1. kumo reports them and
	// does not refuse what goes beyond them.
	shardLimit          = 20000
	onDemandStreamLimit = 50

	maxWarmThroughputMiBps = 10240
	msgInvalidWarm         = "Invalid WarmThroughputMiBps"
)

// UpdateStreamMode changes the capacity mode of a stream, which keeps its
// shards and records. A warm throughput can come with a change to on-demand.
func (s *MemoryStorage) UpdateStreamMode(_ context.Context, streamName, mode string, warm *int32) error {
	switch {
	case !isValidStreamMode(mode):
		return &ServiceError{Code: errValidation, Message: "Invalid stream mode"}
	case warm != nil && mode != streamModeOnDemand:
		return &ServiceError{Code: errInvalidArgument, Message: "WarmThroughputMiBps is only valid for an On-Demand stream"}
	case warm != nil && (*warm < 0 || *warm > maxWarmThroughputMiBps):
		return &ServiceError{Code: errValidation, Message: msgInvalidWarm}
	}

	return s.updateStream(streamName, func(sd *StreamData) error {
		sd.Stream.StreamModeDetails = &StreamModeDetails{StreamMode: mode}

		if mode == streamModeProvisioned {
			sd.Stream.WarmThroughputMiBps, sd.Stream.RecordDistributionStrategy = nil, ""
		} else if warm != nil {
			sd.Stream.WarmThroughputMiBps = warm
		}

		return nil
	})
}

// UpdateMaxRecordSize changes the most data one record of the stream holds.
func (s *MemoryStorage) UpdateMaxRecordSize(_ context.Context, streamName string, kib int32) error {
	if kib < defaultMaxRecordSizeKiB || kib > maxMaxRecordSizeKiB {
		return &ServiceError{
			Code:    errValidation,
			Message: fmt.Sprintf("MaxRecordSizeInKiB must be between %d and %d", defaultMaxRecordSizeKiB, maxMaxRecordSizeKiB),
		}
	}

	return s.updateStream(streamName, func(sd *StreamData) error {
		sd.Stream.MaxRecordSizeInKiB = kib

		return nil
	})
}

// UpdateStreamWarmThroughput sets the throughput an on-demand stream can take
// at once, which needs the account's throughput commitment.
func (s *MemoryStorage) UpdateStreamWarmThroughput(_ context.Context, streamName string, mibps int32) error {
	if mibps < 0 || mibps > maxWarmThroughputMiBps {
		return &ServiceError{Code: errValidation, Message: msgInvalidWarm}
	}

	return s.updateStream(streamName, func(sd *StreamData) error {
		if s.Commitment.status(time.Now()) == commitmentDisabled {
			return &ServiceError{
				Code:    errValidation,
				Message: "The account has not enabled the minimum throughput billing commitment that warm throughput needs",
			}
		}

		if sd.Stream.mode() != streamModeOnDemand {
			return &ServiceError{
				Code:    errValidation,
				Message: "Request is invalid. Stream " + sd.Stream.StreamName + " is in Provisioned mode.",
			}
		}

		sd.Stream.WarmThroughputMiBps = &mibps

		return nil
	})
}

// Limits returns the account's quotas and how much of them is in use.
func (s *MemoryStorage) Limits(_ context.Context) (*DescribeLimitsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	limits := &DescribeLimitsResponse{
		ShardLimit:               shardLimit,
		OpenShardCount:           s.openShardCountLocked(),
		OnDemandStreamCountLimit: onDemandStreamLimit,
	}

	for _, sd := range s.Streams {
		if sd.Stream.mode() == streamModeOnDemand {
			limits.OnDemandStreamCount++
		}
	}

	return limits, nil
}

// openShardCountLocked returns how many shards the account has open.
func (s *MemoryStorage) openShardCountLocked() int32 {
	var count int32

	for _, sd := range s.Streams {
		count += sd.Stream.OpenShardCount
	}

	return count
}

// UpdateStreamMode handles the UpdateStreamMode API.
func (s *Service) UpdateStreamMode(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.updateStreamMode)
}

func (s *Service) updateStreamMode(ctx context.Context, req *UpdateStreamModeRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName("", req.StreamARN)
	if err != nil {
		return nil, err
	}

	if req.StreamModeDetails == nil {
		return nil, &ServiceError{Code: errValidation, Message: "StreamModeDetails is required"}
	}

	return done(s.storage.UpdateStreamMode(ctx, name, req.StreamModeDetails.StreamMode, req.WarmThroughputMiBps))
}

// UpdateMaxRecordSize handles the UpdateMaxRecordSize API.
func (s *Service) UpdateMaxRecordSize(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.updateMaxRecordSize)
}

func (s *Service) updateMaxRecordSize(ctx context.Context, req *UpdateMaxRecordSizeRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName("", req.StreamARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.UpdateMaxRecordSize(ctx, name, req.MaxRecordSizeInKiB))
}

// UpdateStreamWarmThroughput handles the UpdateStreamWarmThroughput API.
func (s *Service) UpdateStreamWarmThroughput(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.updateStreamWarmThroughput)
}

func (s *Service) updateStreamWarmThroughput(ctx context.Context, req *UpdateStreamWarmThroughputRequest) (*UpdateStreamWarmThroughputResponse, error) {
	stream, err := s.requestedStream(ctx, req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	if req.WarmThroughputMiBps == nil {
		return nil, &ServiceError{Code: errValidation, Message: "WarmThroughputMiBps is required"}
	}

	mibps := *req.WarmThroughputMiBps
	if err := s.storage.UpdateStreamWarmThroughput(ctx, stream.StreamName, mibps); err != nil {
		return nil, fmt.Errorf("failed to update warm throughput: %w", err)
	}

	return &UpdateStreamWarmThroughputResponse{
		StreamName:     stream.StreamName,
		StreamARN:      stream.StreamARN,
		WarmThroughput: WarmThroughput{TargetMiBps: mibps, CurrentMiBps: mibps},
	}, nil
}

// DescribeLimits handles the DescribeLimits API.
func (s *Service) DescribeLimits(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.describeLimits)
}

func (s *Service) describeLimits(ctx context.Context, _ *EmptyRequest) (*DescribeLimitsResponse, error) {
	limits, err := s.storage.Limits(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to describe limits: %w", err)
	}

	return limits, nil
}
