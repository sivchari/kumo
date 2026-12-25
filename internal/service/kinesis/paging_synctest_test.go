package kinesis

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestShardPosition_NextTokenLifetime verifies a ListShards NextToken is
// accepted for 300 seconds and rejected after that.
func TestShardPosition_NextTokenLifetime(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		age      time.Duration
		wantCode string
	}{
		{name: "at the end of the lifetime", age: shardPageTokenLifetime},
		{name: "past the lifetime", age: shardPageTokenLifetime + time.Nanosecond, wantCode: errExpiredNextToken},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				token, err := shardPageToken{Stream: testStreamName, After: "shardId-000000000000", Issued: time.Now()}.encode()
				if err != nil {
					t.Fatalf("encode: %v", err)
				}

				time.Sleep(tt.age)

				position, err := shardPosition(&ListShardsRequest{NextToken: token}, time.Now())
				if tt.wantCode != "" {
					expectKinesisErrorCode(t, err, tt.wantCode)

					return
				}

				if err != nil {
					t.Fatalf("shardPosition: %v", err)
				}

				if position.Stream != testStreamName || position.After != "shardId-000000000000" {
					t.Fatalf("got position %+v", position)
				}
			})
		})
	}
}
