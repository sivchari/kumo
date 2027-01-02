package kinesis

import (
	"regexp"
	"time"
)

// The types of a ListShards ShardFilter.
const (
	shardFilterAfterShardID    = "AFTER_SHARD_ID"
	shardFilterAtTrimHorizon   = "AT_TRIM_HORIZON"
	shardFilterFromTrimHorizon = "FROM_TRIM_HORIZON"
	shardFilterAtLatest        = "AT_LATEST"
	shardFilterAtTimestamp     = "AT_TIMESTAMP"
	shardFilterFromTimestamp   = "FROM_TIMESTAMP"
)

// keeps reports whether the filter lists the shard. horizon is the oldest time
// the stream still holds records of. A filter lists the shards that were open
// at a time, or at any time since. A time before horizon counts as horizon,
// that of a stream's creation included: AWS does not specify it, and the Kinesis
// Client Library sends one for a new stream and fails on an empty list.
func (f ShardFilter) keeps(shard *Shard, horizon time.Time) bool {
	from := horizon

	if f.Timestamp != nil {
		if at := time.UnixMilli(int64(*f.Timestamp)); at.After(horizon) {
			from = at
		}
	}

	// A shard without a parent is one the stream was created with.
	opened := shard.ParentShardID == "" || !shard.OpenedAt.After(from)
	notClosed := shard.open() || shard.ClosedAt.After(from)

	switch f.Type {
	case shardFilterAtTrimHorizon, shardFilterAtTimestamp:
		return opened && notClosed
	case shardFilterFromTrimHorizon, shardFilterFromTimestamp:
		return notClosed
	case shardFilterAtLatest:
		return shard.open()
	default:
		return true
	}
}

// filterShardIDPattern is the documented form of ShardFilter.ShardId.
var filterShardIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,128}$`)

// validate refuses a filter whose type is unknown, or whose ShardId or
// Timestamp is missing for a type that takes it or given for one that does not.
func (f *ShardFilter) validate() error {
	var takesShardID, takesTimestamp bool

	switch f.Type {
	case shardFilterAfterShardID:
		takesShardID = true
	case shardFilterAtTimestamp, shardFilterFromTimestamp:
		takesTimestamp = true
	case shardFilterAtTrimHorizon, shardFilterFromTrimHorizon, shardFilterAtLatest:
	default:
		return &ServiceError{Code: errInvalidArgument, Message: "Invalid ShardFilter Type"}
	}

	if takesShardID != (f.ShardID != "") || (takesShardID && !filterShardIDPattern.MatchString(f.ShardID)) {
		return &ServiceError{Code: errInvalidArgument, Message: "A valid ShardFilter ShardId goes with AFTER_SHARD_ID only"}
	}

	if takesTimestamp != (f.Timestamp != nil) {
		return &ServiceError{
			Code:    errInvalidArgument,
			Message: "A ShardFilter Timestamp goes with AT_TIMESTAMP and FROM_TIMESTAMP only",
		}
	}

	return nil
}
