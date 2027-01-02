//go:build integration

package integration

import (
	"math/big"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/sivchari/golden"
)

// kinesisLineage is a shard, where it came from and whether it still takes
// records.
type kinesisLineage struct {
	ID, Parent, Adjacent string
	Start, End           string
	Open                 bool
}

func kinesisShardLineage(shards []types.Shard) []kinesisLineage {
	lineage := make([]kinesisLineage, 0, len(shards))
	for _, shard := range shards {
		lineage = append(lineage, kinesisLineage{
			ID:       aws.ToString(shard.ShardId),
			Parent:   aws.ToString(shard.ParentShardId),
			Adjacent: aws.ToString(shard.AdjacentParentShardId),
			Start:    aws.ToString(shard.HashKeyRange.StartingHashKey),
			End:      aws.ToString(shard.HashKeyRange.EndingHashKey),
			Open:     shard.SequenceNumberRange.EndingSequenceNumber == nil,
		})
	}

	return lineage
}

// kinesisShardEnd is what reading a shard to its end returns.
type kinesisShardEnd struct {
	Data     []string
	Ended    bool
	Children []string
}

// readKinesisShardEnd reads what a shard holds and what comes after it.
func readKinesisShardEnd(t *testing.T, client *kinesis.Client, stream, shardID string) kinesisShardEnd {
	t.Helper()

	iterator := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamName:        aws.String(stream),
		ShardId:           aws.String(shardID),
		ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})
	out := getKinesisRecords(t, client, iterator, nil)
	end := kinesisShardEnd{Data: kinesisData(out.Records), Ended: out.NextShardIterator == nil}

	for _, child := range out.ChildShards {
		end.Children = append(end.Children, aws.ToString(child.ShardId))
	}

	return end
}

// putKinesisAt writes a record to the shard of a hash key.
func putKinesisAt(t *testing.T, client *kinesis.Client, stream, data, hashKey string) {
	t.Helper()

	_, err := client.PutRecord(t.Context(), &kinesis.PutRecordInput{
		StreamName:      aws.String(stream),
		Data:            []byte(data),
		PartitionKey:    aws.String("key"),
		ExplicitHashKey: aws.String(hashKey),
	})
	if err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
}

// A consumer reads a shard that was split or merged to its end, learns its
// children there and goes on with them.
func TestKinesis_SplitAndMergeShards(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-reshard-stream"
	createKinesisStream(t, client, name, 1)

	const first, lower, upper, merged = "shardId-000000000000", "shardId-000000000001", "shardId-000000000002", "shardId-000000000003"

	// The last hash key, and the one in the middle.
	last := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1)).String()
	middle := new(big.Int).Lsh(big.NewInt(1), 127).String()

	putKinesisAt(t, client, name, "before", "0")

	split := func(shard, at string) error {
		_, err := client.SplitShard(ctx, &kinesis.SplitShardInput{
			StreamName:         aws.String(name),
			ShardToSplit:       aws.String(shard),
			NewStartingHashKey: aws.String(at),
		})

		return err
	}
	merge := func(shard, adjacent string) error {
		_, err := client.MergeShards(ctx, &kinesis.MergeShardsInput{
			StreamName:           aws.String(name),
			ShardToMerge:         aws.String(shard),
			AdjacentShardToMerge: aws.String(adjacent),
		})

		return err
	}

	expectKinesisError(t, "SplitShard at the start of the range", split(first, "1"), "InvalidArgumentException")
	expectKinesisError(t, "SplitShard of no shard", split(merged, middle), "ResourceNotFoundException")

	if err := split(first, middle); err != nil {
		t.Fatalf("SplitShard: %v", err)
	}

	expectKinesisError(t, "SplitShard of a closed shard", split(first, middle), "InvalidArgumentException")

	putKinesisAt(t, client, name, "low", "0")
	putKinesisAt(t, client, name, "high", last)

	afterSplit := map[string]kinesisShardEnd{
		first: readKinesisShardEnd(t, client, name, first),
		lower: readKinesisShardEnd(t, client, name, lower),
		upper: readKinesisShardEnd(t, client, name, upper),
	}

	if err := merge(lower, upper); err != nil {
		t.Fatalf("MergeShards: %v", err)
	}

	expectKinesisError(t, "MergeShards of closed shards", merge(lower, upper), "InvalidArgumentException")
	putKinesisAt(t, client, name, "after", last)

	golden.New(t).Assert(t.Name(), map[string]any{
		"afterSplit": afterSplit,
		"upper":      readKinesisShardEnd(t, client, name, upper),
		"merged":     readKinesisShardEnd(t, client, name, merged),
		"shards":     kinesisShardLineage(listKinesisShards(t, client, name)),
	})
}

// UpdateShardCount leaves the asked number of open shards, and refuses more
// than double or less than half of what there is.
func TestKinesis_UpdateShardCount(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-shard-count-stream"
	createKinesisStream(t, client, name, 2)

	update := func(target int32) (*kinesis.UpdateShardCountOutput, error) {
		return client.UpdateShardCount(ctx, &kinesis.UpdateShardCountInput{
			StreamName:       aws.String(name),
			TargetShardCount: aws.Int32(target),
			ScalingType:      types.ScalingTypeUniformScaling,
		})
	}

	_, err := update(5)
	expectKinesisError(t, "UpdateShardCount to over double", err, "InvalidArgumentException")

	out, err := update(3)
	if err != nil {
		t.Fatalf("UpdateShardCount: %v", err)
	}

	if aws.ToInt32(out.CurrentShardCount) != 2 || aws.ToInt32(out.TargetShardCount) != 3 {
		t.Errorf("got %d to %d shards, want 2 to 3", aws.ToInt32(out.CurrentShardCount), aws.ToInt32(out.TargetShardCount))
	}

	summary, err := client.DescribeStreamSummary(ctx, &kinesis.DescribeStreamSummaryInput{StreamName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if open := aws.ToInt32(summary.StreamDescriptionSummary.OpenShardCount); open != 3 {
		t.Errorf("OpenShardCount is %d, want 3", open)
	}

	latest, err := client.ListShards(ctx, &kinesis.ListShardsInput{
		StreamName:  aws.String(name),
		ShardFilter: &types.ShardFilter{Type: types.ShardFilterTypeAtLatest},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), kinesisShardLineage(latest.Shards))

	_, err = update(1)
	expectKinesisError(t, "UpdateShardCount to under half", err, "InvalidArgumentException")
}
