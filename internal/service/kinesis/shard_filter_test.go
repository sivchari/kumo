package kinesis

import (
	"strings"
	"testing"
)

func TestShardFilter_Validate(t *testing.T) {
	t.Parallel()

	at := 1459799926.48

	tests := map[string]struct {
		filter ShardFilter
		want   bool
	}{
		"AT_TRIM_HORIZON":               {ShardFilter{Type: shardFilterAtTrimHorizon}, true},
		"FROM_TRIM_HORIZON":             {ShardFilter{Type: shardFilterFromTrimHorizon}, true},
		"AT_LATEST":                     {ShardFilter{Type: shardFilterAtLatest}, true},
		"AFTER_SHARD_ID":                {ShardFilter{Type: shardFilterAfterShardID, ShardID: "shardId-000000000001"}, true},
		"AT_TIMESTAMP":                  {ShardFilter{Type: shardFilterAtTimestamp, Timestamp: &at}, true},
		"FROM_TIMESTAMP":                {ShardFilter{Type: shardFilterFromTimestamp, Timestamp: &at}, true},
		"no type":                       {ShardFilter{}, false},
		"unknown type":                  {ShardFilter{Type: "AT_END"}, false},
		"no shard":                      {ShardFilter{Type: shardFilterAfterShardID}, false},
		"long shard":                    {ShardFilter{Type: shardFilterAfterShardID, ShardID: strings.Repeat("s", 129)}, false},
		"shard out of pattern":          {ShardFilter{Type: shardFilterAfterShardID, ShardID: "a b"}, false},
		"no timestamp":                  {ShardFilter{Type: shardFilterAtTimestamp}, false},
		"shard with another type":       {ShardFilter{Type: shardFilterAtLatest, ShardID: "s"}, false},
		"timestamp with another type":   {ShardFilter{Type: shardFilterAtLatest, Timestamp: &at}, false},
		"timestamp with AFTER_SHARD_ID": {ShardFilter{Type: shardFilterAfterShardID, ShardID: "s", Timestamp: &at}, false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := tt.filter.validate(); (err == nil) != tt.want {
				t.Errorf("validate() = %v, want valid %t", err, tt.want)
			}
		})
	}
}
