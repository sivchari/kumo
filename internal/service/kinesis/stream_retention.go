package kinesis

import (
	"slices"
	"time"
)

// minRetentionHours is the shortest retention period, which a stream starts
// with.
const minRetentionHours = 24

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
