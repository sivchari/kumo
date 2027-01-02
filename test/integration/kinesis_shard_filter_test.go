//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/sivchari/golden"
)

// kumo does not reshard, so every shard is open from the creation of its stream.
func TestKinesis_ListShards_ShardFilter(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-shard-filter-stream"
	createKinesisStream(t, client, name, 3)

	// list names the shards of each page, or the error of the first one.
	list := func(input *kinesis.ListShardsInput) any {
		pages := [][]string{}

		// A NextToken that does not advance would page for ever.
		for range 10 {
			out, err := client.ListShards(ctx, input)
			if err != nil {
				return apiErrorOf(t, err)
			}

			ids := []string{}
			for _, shard := range out.Shards {
				ids = append(ids, aws.ToString(shard.ShardId))
			}

			pages = append(pages, ids)

			if out.NextToken == nil {
				return pages
			}

			input = &kinesis.ListShardsInput{NextToken: out.NextToken, MaxResults: input.MaxResults}
		}

		return append(pages, []string{"more pages"})
	}
	filtered := func(filter types.ShardFilter) any {
		return list(&kinesis.ListShardsInput{StreamName: aws.String(name), ShardFilter: &filter})
	}

	const second = "shardId-000000000001"

	hourAgo, inAnHour := aws.Time(time.Now().Add(-time.Hour)), aws.Time(time.Now().Add(time.Hour))

	golden.New(t).Assert(t.Name(), map[string]any{
		"AT_TRIM_HORIZON":              filtered(types.ShardFilter{Type: types.ShardFilterTypeAtTrimHorizon}),
		"FROM_TRIM_HORIZON":            filtered(types.ShardFilter{Type: types.ShardFilterTypeFromTrimHorizon}),
		"AT_LATEST":                    filtered(types.ShardFilter{Type: types.ShardFilterTypeAtLatest}),
		"FROM_TIMESTAMP before stream": filtered(types.ShardFilter{Type: types.ShardFilterTypeFromTimestamp, Timestamp: hourAgo}),
		"AT_TIMESTAMP before stream":   filtered(types.ShardFilter{Type: types.ShardFilterTypeAtTimestamp, Timestamp: hourAgo}),
		"AT_TIMESTAMP after creation":  filtered(types.ShardFilter{Type: types.ShardFilterTypeAtTimestamp, Timestamp: inAnHour}),
		"AFTER_SHARD_ID": filtered(types.ShardFilter{
			Type: types.ShardFilterTypeAfterShardId, ShardId: aws.String("shardId-000000000000"),
		}),
		"AFTER_SHARD_ID in pages": list(&kinesis.ListShardsInput{
			StreamName:  aws.String(name),
			MaxResults:  aws.Int32(1),
			ShardFilter: &types.ShardFilter{Type: types.ShardFilterTypeAfterShardId, ShardId: aws.String("shardId-000000000000")},
		}),
		"AFTER_SHARD_ID behind ExclusiveStartShardId": list(&kinesis.ListShardsInput{
			StreamName:            aws.String(name),
			ExclusiveStartShardId: aws.String(second),
			ShardFilter:           &types.ShardFilter{Type: types.ShardFilterTypeAfterShardId, ShardId: aws.String("shardId-000000000000")},
		}),
		"refusal unknown type":  filtered(types.ShardFilter{Type: "AT_END"}),
		"refusal without shard": filtered(types.ShardFilter{Type: types.ShardFilterTypeAfterShardId}),
		"refusal shard out of pattern": filtered(types.ShardFilter{
			Type: types.ShardFilterTypeAfterShardId, ShardId: aws.String("shard 0"),
		}),
		"refusal without timestamp": filtered(types.ShardFilter{Type: types.ShardFilterTypeAtTimestamp}),
		"refusal unused shard":      filtered(types.ShardFilter{Type: types.ShardFilterTypeAtLatest, ShardId: aws.String(second)}),
		"refusal unused timestamp":  filtered(types.ShardFilter{Type: types.ShardFilterTypeAtLatest, Timestamp: hourAgo}),
	})
}
