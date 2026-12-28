package kinesis

import "regexp"

// The types of a ListShards ShardFilter.
const (
	shardFilterAfterShardID    = "AFTER_SHARD_ID"
	shardFilterAtTrimHorizon   = "AT_TRIM_HORIZON"
	shardFilterFromTrimHorizon = "FROM_TRIM_HORIZON"
	shardFilterAtLatest        = "AT_LATEST"
	shardFilterAtTimestamp     = "AT_TIMESTAMP"
	shardFilterFromTimestamp   = "FROM_TIMESTAMP"
)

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
