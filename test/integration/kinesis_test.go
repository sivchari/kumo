//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/sivchari/golden"
)

func newKinesisClient(t *testing.T) *kinesis.Client {
	t.Helper()

	return kinesis.NewFromConfig(awsConfig(t), func(o *kinesis.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestKinesis_CreateAndDescribeStream(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	streamName := "test-stream"

	// Create stream.
	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Describe stream.
	describeOutput, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{
		StreamName: aws.String(streamName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "StreamARN", "StreamCreationTimestamp", "StartingSequenceNumber")).Assert(t.Name()+"_describe", describeOutput)
}

func TestKinesis_ListStreams(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	// Create a stream first.
	streamName := "test-list-stream"

	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	// List streams.
	listOutput, err := client.ListStreams(ctx, &kinesis.ListStreamsInput{
		Limit: aws.Int32(100),
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, name := range listOutput.StreamNames {
		if name == streamName {
			found = true

			break
		}
	}

	if !found {
		t.Error("created stream not found in list")
	}
}

func TestKinesis_ListShards(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	streamName := "test-shards-stream"

	// Create a stream with multiple shards.
	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(2),
	})
	if err != nil {
		t.Fatal(err)
	}

	// List shards.
	listOutput, err := client.ListShards(ctx, &kinesis.ListShardsInput{
		StreamName: aws.String(streamName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "StartingSequenceNumber")).Assert(t.Name()+"_list", listOutput)
}

func TestKinesis_PutAndGetRecords(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	streamName := "test-records-stream"

	// Create stream.
	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put record.
	putOutput, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName:   aws.String(streamName),
		Data:         []byte("test data"),
		PartitionKey: aws.String("partition-1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "SequenceNumber")).Assert(t.Name()+"_put", putOutput)

	// Get shard iterator.
	iteratorOutput, err := client.GetShardIterator(ctx, &kinesis.GetShardIteratorInput{
		StreamName:        aws.String(streamName),
		ShardId:           putOutput.ShardId,
		ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Get records.
	getOutput, err := client.GetRecords(ctx, &kinesis.GetRecordsInput{
		ShardIterator: iteratorOutput.ShardIterator,
		Limit:         aws.Int32(100),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "NextShardIterator", "SequenceNumber", "ApproximateArrivalTimestamp")).Assert(t.Name()+"_get", getOutput)
}

func TestKinesis_PutRecords(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	streamName := "test-put-records-stream"

	// Create stream.
	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put multiple records.
	putOutput, err := client.PutRecords(ctx, &kinesis.PutRecordsInput{
		StreamName: aws.String(streamName),
		Records: []types.PutRecordsRequestEntry{
			{
				Data:         []byte("record 1"),
				PartitionKey: aws.String("partition-1"),
			},
			{
				Data:         []byte("record 2"),
				PartitionKey: aws.String("partition-2"),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "SequenceNumber")).Assert(t.Name()+"_put", putOutput)
}

func TestKinesis_DeleteStream(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	streamName := "test-delete-stream"

	// Create stream.
	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Delete stream.
	_, err = client.DeleteStream(ctx, &kinesis.DeleteStreamInput{
		StreamName: aws.String(streamName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify deletion.
	_, err = client.DescribeStream(ctx, &kinesis.DescribeStreamInput{
		StreamName: aws.String(streamName),
	})
	if err == nil {
		t.Fatal("expected error for deleted stream")
	}
}

func TestKinesis_StreamNotFound(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	// Try to describe a non-existent stream.
	_, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{
		StreamName: aws.String("nonexistent-stream"),
	})
	if err == nil {
		t.Fatal("expected error for non-existent stream")
	}
}

func TestKinesis_GetShardIteratorTypes(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	streamName := "test-iterator-types-stream"

	// Create stream.
	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put a record to get shard ID.
	putOutput, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName:   aws.String(streamName),
		Data:         []byte("test"),
		PartitionKey: aws.String("key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name         string
		iteratorType types.ShardIteratorType
	}{
		{"TRIM_HORIZON", types.ShardIteratorTypeTrimHorizon},
		{"LATEST", types.ShardIteratorTypeLatest},
		{"AT_SEQUENCE_NUMBER", types.ShardIteratorTypeAtSequenceNumber},
		{"AFTER_SEQUENCE_NUMBER", types.ShardIteratorTypeAfterSequenceNumber},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := &kinesis.GetShardIteratorInput{
				StreamName:        aws.String(streamName),
				ShardId:           putOutput.ShardId,
				ShardIteratorType: tt.iteratorType,
			}

			if tt.iteratorType == types.ShardIteratorTypeAtSequenceNumber ||
				tt.iteratorType == types.ShardIteratorTypeAfterSequenceNumber {
				input.StartingSequenceNumber = putOutput.SequenceNumber
			}

			output, err := client.GetShardIterator(ctx, input)
			if err != nil {
				t.Fatal(err)
			}

			golden.New(t, golden.WithIgnoreFields("ResultMetadata", "ShardIterator")).Assert(t.Name()+"_iterator", output)
		})
	}
}

func TestKinesis_DescribeStreamSummary(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	streamName := "test-stream-summary"

	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: aws.String(streamName),
		ShardCount: aws.Int32(1),
		StreamModeDetails: &types.StreamModeDetails{
			StreamMode: types.StreamModeProvisioned,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteStream(t.Context(), &kinesis.DeleteStreamInput{
			StreamName: aws.String(streamName),
		})
	})

	output, err := client.DescribeStreamSummary(ctx, &kinesis.DescribeStreamSummaryInput{
		StreamName: aws.String(streamName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(
		"ResultMetadata", "StreamARN", "StreamCreationTimestamp",
	)).Assert(t.Name(), output)
}

// createPagingStreams creates the streams and deletes them when the test ends.
func createPagingStreams(t *testing.T, client *kinesis.Client, names ...string) {
	t.Helper()

	for _, name := range names {
		_, err := client.CreateStream(t.Context(), &kinesis.CreateStreamInput{
			StreamName: aws.String(name),
			ShardCount: aws.Int32(2),
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteStream(context.Background(), &kinesis.DeleteStreamInput{StreamName: aws.String(name)})
		})
	}
}

func TestKinesis_ListPagingAfterDeletion(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	names := []string{"test-paging-stream-a", "test-paging-stream-b", "test-paging-stream-c", "test-paging-stream-d"}
	createPagingStreams(t, client, names...)

	streams := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListStreams(t.Context(), &kinesis.ListStreamsInput{Limit: aws.Int32(1), NextToken: token})
		if err != nil {
			t.Fatal(err)
		}

		return out.StreamNames, out.NextToken
	}, lastOfPage, names, func(name string) error {
		_, err := client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: aws.String(name)})

		return err
	})

	// A shard ID that no shard reaches is a position after every shard.
	described, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{
		StreamName:            aws.String("test-paging-stream-d"),
		ExclusiveStartShardId: aws.String("shardId-999999999999"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"listStreams":      streams,
		"shardsAfterEvery": len(described.StreamDescription.Shards),
	})
}

// kinesisPage is what one page of a Kinesis list call reported.
type kinesisPage struct {
	Items     int    `json:"items"`
	First     string `json:"first,omitempty"`
	More      bool   `json:"more"`
	NextToken bool   `json:"nextToken"`
}

func kinesisStreamPage(out *kinesis.ListStreamsOutput) kinesisPage {
	page := kinesisPage{Items: len(out.StreamNames), More: aws.ToBool(out.HasMoreStreams), NextToken: out.NextToken != nil}
	if page.Items > 0 {
		page.First = out.StreamNames[0]
	}

	return page
}

func kinesisShardPage(shards []types.Shard, more, nextToken bool) kinesisPage {
	page := kinesisPage{Items: len(shards), More: more, NextToken: nextToken}
	if page.Items > 0 {
		page.First = aws.ToString(shards[0].ShardId)
	}

	return page
}

func createShardPagingStream(t *testing.T, client *kinesis.Client, name string, shardCount int32) {
	t.Helper()

	_, err := client.CreateStream(t.Context(), &kinesis.CreateStreamInput{
		StreamName: aws.String(name),
		ShardCount: aws.Int32(shardCount),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteStream(context.Background(), &kinesis.DeleteStreamInput{StreamName: aws.String(name)})
	})
}

func TestKinesis_ListStreamsPageBoundary(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	// The names sort after those of every other test, so the pages hold only them.
	createPagingStreams(t, client, "zz-boundary-a", "zz-boundary-b")

	list := func(input *kinesis.ListStreamsInput) *kinesis.ListStreamsOutput {
		out, err := client.ListStreams(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	start := aws.String("zz-boundary")

	full := list(&kinesis.ListStreamsInput{ExclusiveStartStreamName: start, Limit: aws.Int32(2)})
	first := list(&kinesis.ListStreamsInput{ExclusiveStartStreamName: start, Limit: aws.Int32(1)})
	last := list(&kinesis.ListStreamsInput{NextToken: first.NextToken, Limit: aws.Int32(1)})

	golden.New(t).Assert(t.Name(), map[string]any{
		"full":  kinesisStreamPage(full),
		"first": kinesisStreamPage(first),
		"last":  kinesisStreamPage(last),
	})

	for _, limit := range []int32{0, 10001} {
		_, err := client.ListStreams(ctx, &kinesis.ListStreamsInput{Limit: aws.Int32(limit)})
		assertAPIErrorCode(t, err, "InvalidArgumentException")
	}
}

func TestKinesis_ListStreamsPageCap(t *testing.T) {
	client := newKinesisClient(t)

	for i := range 101 {
		createShardPagingStream(t, client, fmt.Sprintf("zz-cap-%03d", i), 1)
	}

	out, err := client.ListStreams(t.Context(), &kinesis.ListStreamsInput{
		ExclusiveStartStreamName: aws.String("zz-cap"),
		Limit:                    aws.Int32(10000),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), kinesisStreamPage(out))
}

func TestKinesis_DescribeStreamPaging(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-describe-paging-stream"
	createShardPagingStream(t, client, name, 101)

	describe := func(after *string, limit *int32) kinesisPage {
		out, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{
			StreamName:            aws.String(name),
			ExclusiveStartShardId: after,
			Limit:                 limit,
		})
		if err != nil {
			t.Fatal(err)
		}

		return kinesisShardPage(out.StreamDescription.Shards, aws.ToBool(out.StreamDescription.HasMoreShards), false)
	}
	firstShard := aws.String("shardId-000000000000")

	golden.New(t).Assert(t.Name(), map[string]any{
		"default":        describe(nil, nil),
		"overCap":        describe(nil, aws.Int32(10000)),
		"exactRest":      describe(firstShard, aws.Int32(100)),
		"oneShortOfRest": describe(firstShard, aws.Int32(99)),
	})

	_, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{StreamName: aws.String(name), Limit: aws.Int32(0)})
	assertAPIErrorCode(t, err, "InvalidArgumentException")
}

func TestKinesis_ListShardsPaging(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-list-shards-paging-stream"
	createShardPagingStream(t, client, name, 4)

	list := func(input *kinesis.ListShardsInput) *kinesis.ListShardsOutput {
		out, err := client.ListShards(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	page := func(out *kinesis.ListShardsOutput) kinesisPage {
		return kinesisShardPage(out.Shards, out.NextToken != nil, out.NextToken != nil)
	}
	stream := aws.String(name)

	full := list(&kinesis.ListShardsInput{StreamName: stream, MaxResults: aws.Int32(4)})
	first := list(&kinesis.ListShardsInput{StreamName: stream, MaxResults: aws.Int32(2)})
	last := list(&kinesis.ListShardsInput{NextToken: first.NextToken, MaxResults: aws.Int32(2)})
	after := list(&kinesis.ListShardsInput{StreamName: stream, ExclusiveStartShardId: aws.String("shardId-000000000001")})

	golden.New(t).Assert(t.Name(), map[string]any{
		"full":  page(full),
		"first": page(first),
		"last":  page(last),
		"after": page(after),
	})

	for _, input := range []*kinesis.ListShardsInput{
		{NextToken: first.NextToken, StreamName: stream},
		{NextToken: first.NextToken, ExclusiveStartShardId: aws.String("shardId-000000000001")},
		{NextToken: aws.String("not-a-token")},
		{StreamName: stream, MaxResults: aws.Int32(0)},
		{StreamName: stream, MaxResults: aws.Int32(10001)},
	} {
		_, err := client.ListShards(ctx, input)
		assertAPIErrorCode(t, err, "InvalidArgumentException")
	}

	if _, err := client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: stream}); err != nil {
		t.Fatal(err)
	}

	_, goneErr := client.ListShards(ctx, &kinesis.ListShardsInput{NextToken: first.NextToken})
	assertAPIErrorCode(t, goneErr, "ResourceNotFoundException")
}

func TestKinesis_ListShardsPageCap(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-list-shards-cap-stream"
	createShardPagingStream(t, client, name, 1001)

	pages := map[string]any{}

	for label, maxResults := range map[string]*int32{"default": nil, "overCap": aws.Int32(10000)} {
		out, err := client.ListShards(ctx, &kinesis.ListShardsInput{StreamName: aws.String(name), MaxResults: maxResults})
		if err != nil {
			t.Fatal(err)
		}

		rest, err := client.ListShards(ctx, &kinesis.ListShardsInput{NextToken: out.NextToken})
		if err != nil {
			t.Fatal(err)
		}

		pages[label] = kinesisShardPage(out.Shards, out.NextToken != nil, out.NextToken != nil)
		pages[label+"Rest"] = kinesisShardPage(rest.Shards, rest.NextToken != nil, rest.NextToken != nil)
	}

	golden.New(t).Assert(t.Name(), pages)
}
