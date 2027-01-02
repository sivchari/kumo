package kinesis

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// actionHandlers returns the handler of each action the service implements.
func (s *Service) actionHandlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"AddTagsToStream":               s.AddTagsToStream,
		"CreateStream":                  s.CreateStream,
		"DecreaseStreamRetentionPeriod": s.DecreaseStreamRetentionPeriod,
		"DeleteResourcePolicy":          s.DeleteResourcePolicy,
		"DeleteStream":                  s.DeleteStream,
		"DeregisterStreamConsumer":      s.DeregisterStreamConsumer,
		"DescribeAccountSettings":       s.DescribeAccountSettings,
		"DescribeLimits":                s.DescribeLimits,
		"DescribeStream":                s.DescribeStream,
		"DescribeStreamConsumer":        s.DescribeStreamConsumer,
		"DescribeStreamSummary":         s.DescribeStreamSummary,
		"DisableEnhancedMonitoring":     s.DisableEnhancedMonitoring,
		"EnableEnhancedMonitoring":      s.EnableEnhancedMonitoring,
		"GetRecords":                    s.GetRecords,
		"GetResourcePolicy":             s.GetResourcePolicy,
		"GetShardIterator":              s.GetShardIterator,
		"IncreaseStreamRetentionPeriod": s.IncreaseStreamRetentionPeriod,
		"ListShards":                    s.ListShards,
		"ListStreamConsumers":           s.ListStreamConsumers,
		"ListStreams":                   s.ListStreams,
		"ListTagsForResource":           s.ListTagsForResource,
		"ListTagsForStream":             s.ListTagsForStream,
		"MergeShards":                   s.MergeShards,
		"PutRecord":                     s.PutRecord,
		"PutRecords":                    s.PutRecords,
		"PutResourcePolicy":             s.PutResourcePolicy,
		"RegisterStreamConsumer":        s.RegisterStreamConsumer,
		"RemoveTagsFromStream":          s.RemoveTagsFromStream,
		"SplitShard":                    s.SplitShard,
		"StartStreamEncryption":         s.StartStreamEncryption,
		"SubscribeToShard":              s.SubscribeToShard,
		"StopStreamEncryption":          s.StopStreamEncryption,
		"TagResource":                   s.TagResource,
		"UntagResource":                 s.UntagResource,
		"UpdateAccountSettings":         s.UpdateAccountSettings,
		"UpdateMaxRecordSize":           s.UpdateMaxRecordSize,
		"UpdateShardCount":              s.UpdateShardCount,
		"UpdateStreamMode":              s.UpdateStreamMode,
		"UpdateStreamWarmThroughput":    s.UpdateStreamWarmThroughput,
	}
}

// DispatchAction dispatches the request to the appropriate handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.Header.Get("X-Amz-Target"), s.TargetPrefix()+".")

	if handler, ok := s.handlers[action]; ok {
		handler(w, r)

		return
	}

	writeError(w, r, "InvalidAction", "The action "+action+" is not valid for this endpoint.", http.StatusBadRequest)
}

// CreateStream handles the CreateStream API.
func (s *Service) CreateStream(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.createStream)
}

func (s *Service) createStream(ctx context.Context, req *CreateStreamRequest) (*EmptyResponse, error) {
	return done(s.storage.CreateStream(ctx, req))
}

// done is the result of an operation that returns nothing.
func done(err error) (*EmptyResponse, error) {
	if err != nil {
		return nil, fmt.Errorf("failed to update stream: %w", err)
	}

	return &EmptyResponse{}, nil
}

// DeleteStream handles the DeleteStream API.
func (s *Service) DeleteStream(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.deleteStream)
}

func (s *Service) deleteStream(ctx context.Context, req *DeleteStreamRequest) (*EmptyResponse, error) {
	stream, err := s.requestedStream(ctx, req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	if stream.ConsumerCount > 0 && !req.EnforceConsumerDeletion {
		return nil, &ServiceError{
			Code:    errResourceInUse,
			Message: "Stream " + stream.StreamName + " has registered consumers; set EnforceConsumerDeletion to delete them",
		}
	}

	return done(s.storage.DeleteStream(ctx, stream.StreamName))
}

// DescribeStream handles the DescribeStream API.
func (s *Service) DescribeStream(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.describeStream)
}

func (s *Service) describeStream(ctx context.Context, req *DescribeStreamRequest) (*DescribeStreamResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	limit, err := requestedPageSize("Limit", req.Limit)
	if err != nil {
		return nil, err
	}

	stream, shards, hasMoreShards, err := s.storage.DescribeStream(ctx, name, limit, req.ExclusiveStartShardID)
	if err != nil {
		return nil, fmt.Errorf("failed to describe stream: %w", err)
	}

	return &DescribeStreamResponse{
		StreamDescription: StreamDescription{
			StreamName:              stream.StreamName,
			StreamARN:               stream.StreamARN,
			StreamStatus:            string(stream.StreamStatus),
			StreamModeDetails:       stream.StreamModeDetails,
			Shards:                  shardOutputs(shards),
			HasMoreShards:           hasMoreShards,
			RetentionPeriodHours:    stream.RetentionPeriodHours,
			StreamCreationTimestamp: newTimestamp(stream.StreamCreationTimestamp),
			EnhancedMonitoring:      stream.EnhancedMonitoring,
			EncryptionType:          stream.EncryptionType,
			KeyID:                   stream.KeyID,
			OpenShardCount:          stream.OpenShardCount,
			ConsumerCount:           stream.ConsumerCount,
		},
	}, nil
}

func shardOutputs(shards []*Shard) []ShardOutput {
	outputs := make([]ShardOutput, len(shards))
	for i, shard := range shards {
		outputs[i] = ShardOutput{
			ShardID:               shard.ShardID,
			ParentShardID:         shard.ParentShardID,
			AdjacentParentShardID: shard.AdjacentParentShardID,
			HashKeyRange:          shard.HashKeyRange,
			SequenceNumberRange:   shard.SequenceNumberRange,
		}
	}

	return outputs
}

// DescribeStreamSummary handles the DescribeStreamSummary API.
func (s *Service) DescribeStreamSummary(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.describeStreamSummary)
}

func (s *Service) describeStreamSummary(ctx context.Context, req *DescribeStreamSummaryRequest) (*DescribeStreamSummaryResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	stream, err := s.storage.Stream(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("failed to describe stream: %w", err)
	}

	summary := StreamDescriptionSummary{
		StreamName:              stream.StreamName,
		StreamARN:               stream.StreamARN,
		StreamStatus:            string(stream.StreamStatus),
		StreamModeDetails:       stream.StreamModeDetails,
		RetentionPeriodHours:    stream.RetentionPeriodHours,
		StreamCreationTimestamp: newTimestamp(stream.StreamCreationTimestamp),
		EnhancedMonitoring:      stream.EnhancedMonitoring,
		EncryptionType:          stream.EncryptionType,
		KeyID:                   stream.KeyID,
		OpenShardCount:          stream.OpenShardCount,
		ConsumerCount:           stream.ConsumerCount,
		MaxRecordSizeInKiB:      stream.MaxRecordSizeInKiB,
	}

	if stream.WarmThroughputMiBps != nil {
		summary.WarmThroughput = &WarmThroughput{
			TargetMiBps:  *stream.WarmThroughputMiBps,
			CurrentMiBps: *stream.WarmThroughputMiBps,
		}
	}

	if stream.StreamModeDetails != nil && stream.StreamModeDetails.StreamMode == streamModeOnDemand {
		summary.RecordDistributionStrategy = distributionUserPartitionKey
		if stream.RecordDistributionStrategy != "" {
			summary.RecordDistributionStrategy = stream.RecordDistributionStrategy
		}
	}

	return &DescribeStreamSummaryResponse{StreamDescriptionSummary: summary}, nil
}

// ListStreams handles the ListStreams API.
func (s *Service) ListStreams(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.listStreams)
}

func (s *Service) listStreams(ctx context.Context, req *ListStreamsRequest) (*ListStreamsResponse, error) {
	// Use NextToken as ExclusiveStartStreamName if provided.
	// NextToken takes precedence over ExclusiveStartStreamName per AWS API behavior.
	exclusiveStartStreamName := req.ExclusiveStartStreamName
	if req.NextToken != "" {
		exclusiveStartStreamName = req.NextToken
	}

	limit, err := requestedPageSize("Limit", req.Limit)
	if err != nil {
		return nil, err
	}

	streams, hasMoreStreams, err := s.storage.ListStreams(ctx, exclusiveStartStreamName, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list streams: %w", err)
	}

	streamNames := make([]string, len(streams))
	streamSummaries := make([]StreamSummary, len(streams))

	for i, stream := range streams {
		streamNames[i] = stream.StreamName
		streamSummaries[i] = StreamSummary{
			StreamName:              stream.StreamName,
			StreamARN:               stream.StreamARN,
			StreamStatus:            string(stream.StreamStatus),
			StreamModeDetails:       stream.StreamModeDetails,
			StreamCreationTimestamp: newTimestamp(stream.StreamCreationTimestamp),
		}
	}

	resp := &ListStreamsResponse{
		StreamNames:     streamNames,
		HasMoreStreams:  hasMoreStreams,
		StreamSummaries: streamSummaries,
	}

	if hasMoreStreams && len(streamNames) > 0 {
		resp.NextToken = streamNames[len(streamNames)-1]
	}

	return resp, nil
}

// ListShards handles the ListShards API.
func (s *Service) ListShards(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.listShards)
}

func (s *Service) listShards(ctx context.Context, req *ListShardsRequest) (*ListShardsResponse, error) {
	maxResults, err := requestedPageSize("MaxResults", req.MaxResults)
	if err != nil {
		return nil, err
	}

	// A NextToken names the stream, so the request need not.
	var streamName string
	if req.NextToken == "" || req.StreamARN != "" {
		streamName, err = resolveStreamName(req.StreamName, req.StreamARN)
		if err != nil {
			return nil, err
		}
	}

	now := time.Now()

	position, err := shardPosition(req, streamName, now)
	if err != nil {
		return nil, err
	}

	if req.ShardFilter != nil {
		if err := req.ShardFilter.validate(); err != nil {
			return nil, err
		}

		position.Filter = req.ShardFilter
	}

	var filter ShardFilter
	if position.Filter != nil {
		filter = *position.Filter
	}

	// Only AFTER_SHARD_ID carries a ShardId.
	position.After = max(position.After, filter.ShardID)

	shards, after, err := s.storage.ListFilteredShards(ctx, position.Stream, position.After, maxResults, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to list shards: %w", err)
	}

	resp := &ListShardsResponse{Shards: shardOutputs(shards)}
	if after == "" {
		return resp, nil
	}

	resp.NextToken, err = shardPageToken{Stream: position.Stream, After: after, Filter: position.Filter, Issued: now}.encode()
	if err != nil {
		return nil, err
	}

	return resp, nil
}

// PutRecord handles the PutRecord API.
func (s *Service) PutRecord(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.putRecord)
}

func (s *Service) putRecord(ctx context.Context, req *PutRecordRequest) (*PutRecordResponse, error) {
	stream, err := s.requestedStream(ctx, req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	shardID, seqNum, err := s.storage.PutRecord(ctx, stream.StreamName, req.Data, req.PartitionKey, req.ExplicitHashKey)
	if err != nil {
		return nil, fmt.Errorf("failed to put record: %w", err)
	}

	return &PutRecordResponse{ShardID: shardID, SequenceNumber: seqNum, EncryptionType: stream.EncryptionType}, nil
}

// requestedStream returns the stream that a request names.
func (s *Service) requestedStream(ctx context.Context, name, arn string) (*Stream, error) {
	name, err := resolveStreamName(name, arn)
	if err != nil {
		return nil, err
	}

	stream, err := s.storage.Stream(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("failed to get stream: %w", err)
	}

	return stream, nil
}

// PutRecords handles the PutRecords API.
func (s *Service) PutRecords(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.putRecords)
}

func (s *Service) putRecords(ctx context.Context, req *PutRecordsRequest) (*PutRecordsResponse, error) {
	stream, err := s.requestedStream(ctx, req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	results, failedCount, err := s.storage.PutRecords(ctx, stream.StreamName, req.Records)
	if err != nil {
		return nil, fmt.Errorf("failed to put records: %w", err)
	}

	return &PutRecordsResponse{FailedRecordCount: failedCount, Records: results, EncryptionType: stream.EncryptionType}, nil
}

// GetShardIterator handles the GetShardIterator API.
func (s *Service) GetShardIterator(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.getShardIterator)
}

func (s *Service) getShardIterator(ctx context.Context, req *GetShardIteratorRequest) (*GetShardIteratorResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	seconds, err := startingSeconds(req.ShardIteratorType, req.Timestamp)
	if err != nil {
		return nil, err
	}

	iterator, err := s.storage.GetShardIterator(ctx, name, req.ShardID, req.ShardIteratorType, req.StartingSequenceNumber, seconds)
	if err != nil {
		return nil, fmt.Errorf("failed to get shard iterator: %w", err)
	}

	return &GetShardIteratorResponse{ShardIterator: iterator}, nil
}

// startingSeconds returns the time that an AT_TIMESTAMP position starts at, in
// seconds since the Unix epoch. The other positions have none.
func startingSeconds(positionType string, at *timestamp) (float64, error) {
	if ShardIteratorType(positionType) != ShardIteratorTypeAtTimestamp {
		return 0, nil
	}

	if at == nil {
		return 0, &ServiceError{Code: errInvalidArgument, Message: "AT_TIMESTAMP requires a Timestamp"}
	}

	return at.seconds(), nil
}

// GetRecords handles the GetRecords API.
func (s *Service) GetRecords(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.getRecords)
}

func (s *Service) getRecords(ctx context.Context, req *GetRecordsRequest) (*GetRecordsResponse, error) {
	var limit int32

	if req.Limit != nil {
		limit = *req.Limit
		if limit < 1 || limit > maxRecordsPerGet {
			return nil, &ServiceError{
				Code:    errInvalidArgument,
				Message: fmt.Sprintf("Limit must be between 1 and %d", maxRecordsPerGet),
			}
		}
	}

	if req.StreamARN != "" {
		if err := checkIteratorStream(req.ShardIterator, req.StreamARN); err != nil {
			return nil, err
		}
	}

	records, next, millisBehind, err := s.storage.GetRecords(ctx, req.ShardIterator, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to get records: %w", err)
	}

	resp := &GetRecordsResponse{Records: recordOutputs(records), NextShardIterator: next, MillisBehindLatest: millisBehind}
	if next != "" {
		return resp, nil
	}

	it, err := decodeShardIterator(req.ShardIterator, time.Now())
	if err != nil {
		return nil, err
	}

	resp.ChildShards, err = s.storage.ChildShards(ctx, it.Stream, it.Shard)
	if err != nil {
		return nil, fmt.Errorf("failed to get child shards: %w", err)
	}

	return resp, nil
}

func recordOutputs(records []*Record) []RecordOutput {
	outputs := make([]RecordOutput, len(records))
	for i, record := range records {
		outputs[i] = RecordOutput{
			Data:                        record.Data,
			PartitionKey:                record.PartitionKey,
			SequenceNumber:              record.SequenceNumber,
			ApproximateArrivalTimestamp: newTimestamp(record.ApproximateArrivalTimestamp),
			EncryptionType:              record.EncryptionType,
		}
	}

	return outputs
}

// checkIteratorStream refuses an iterator of another stream than the ARN names.
func checkIteratorStream(iterator, arn string) error {
	it, err := decodeShardIterator(iterator, time.Now())
	if err != nil {
		return err
	}

	_, err = resolveStreamName(it.Stream, arn)

	return err
}
