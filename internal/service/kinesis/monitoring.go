package kinesis

import (
	"context"
	"fmt"
	"net/http"
	"slices"
)

// allShardLevelMetrics stands for every shard level metric.
const allShardLevelMetrics = "ALL"

// shardLevelMetrics lists the metrics that enhanced monitoring can report, in
// the order the responses have them.
var shardLevelMetrics = []string{
	"IncomingBytes",
	"IncomingRecords",
	"OutgoingBytes",
	"OutgoingRecords",
	"WriteProvisionedThroughputExceeded",
	"ReadProvisionedThroughputExceeded",
	"IteratorAgeMilliseconds",
}

// UpdateEnhancedMonitoring turns shard level metrics of a stream on or off and
// returns those that were on before and are on after. kumo keeps the setting
// and publishes no metrics.
func (s *MemoryStorage) UpdateEnhancedMonitoring(_ context.Context, streamName string, metrics []string, enable bool) ([]string, []string, error) {
	if len(metrics) == 0 {
		return nil, nil, &ServiceError{Code: errValidation, Message: "ShardLevelMetrics must not be empty"}
	}

	for _, metric := range metrics {
		if metric != allShardLevelMetrics && !slices.Contains(shardLevelMetrics, metric) {
			return nil, nil, &ServiceError{Code: errValidation, Message: "Invalid shard level metric: " + metric}
		}
	}

	all := slices.Contains(metrics, allShardLevelMetrics)

	var current, desired []string

	err := s.updateStream(streamName, func(sd *StreamData) error {
		current = []string{}
		if len(sd.Stream.EnhancedMonitoring) > 0 {
			current = append(current, sd.Stream.EnhancedMonitoring[0].ShardLevelMetrics...)
		}

		desired = []string{}

		for _, metric := range shardLevelMetrics {
			on := slices.Contains(current, metric)
			if all || slices.Contains(metrics, metric) {
				on = enable
			}

			if on {
				desired = append(desired, metric)
			}
		}

		sd.Stream.EnhancedMonitoring = []EnhancedMetrics{{ShardLevelMetrics: desired}}

		return nil
	})

	return current, desired, err
}

// EnableEnhancedMonitoring handles the EnableEnhancedMonitoring API.
func (s *Service) EnableEnhancedMonitoring(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.enableEnhancedMonitoring)
}

func (s *Service) enableEnhancedMonitoring(ctx context.Context, req *EnhancedMonitoringRequest) (*EnhancedMonitoringResponse, error) {
	return s.updateEnhancedMonitoring(ctx, req, true)
}

// DisableEnhancedMonitoring handles the DisableEnhancedMonitoring API.
func (s *Service) DisableEnhancedMonitoring(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.disableEnhancedMonitoring)
}

func (s *Service) disableEnhancedMonitoring(ctx context.Context, req *EnhancedMonitoringRequest) (*EnhancedMonitoringResponse, error) {
	return s.updateEnhancedMonitoring(ctx, req, false)
}

func (s *Service) updateEnhancedMonitoring(ctx context.Context, req *EnhancedMonitoringRequest, enable bool) (*EnhancedMonitoringResponse, error) {
	stream, err := s.requestedStream(ctx, req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	current, desired, err := s.storage.UpdateEnhancedMonitoring(ctx, stream.StreamName, req.ShardLevelMetrics, enable)
	if err != nil {
		return nil, fmt.Errorf("failed to update enhanced monitoring: %w", err)
	}

	return &EnhancedMonitoringResponse{
		StreamName:               stream.StreamName,
		StreamARN:                stream.StreamARN,
		CurrentShardLevelMetrics: current,
		DesiredShardLevelMetrics: desired,
	}, nil
}
