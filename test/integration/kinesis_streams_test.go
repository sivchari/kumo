//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
)

func kinesisSummary(t *testing.T, client *kinesis.Client, stream string) *types.StreamDescriptionSummary {
	t.Helper()

	out, err := client.DescribeStreamSummary(t.Context(),
		&kinesis.DescribeStreamSummaryInput{StreamName: aws.String(stream)})
	if err != nil {
		t.Fatalf("DescribeStreamSummary: %v", err)
	}

	return out.StreamDescriptionSummary
}

// kinesisTags returns tags as "key=value" in the order they came in.
func kinesisTags(tags []types.Tag) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		out = append(out, aws.ToString(tag.Key)+"="+aws.ToString(tag.Value))
	}

	return out
}

func TestKinesis_RetentionPeriod(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-retention"

	createKinesisStream(t, client, stream, 1)

	increase := func(hours int32) error {
		_, err := client.IncreaseStreamRetentionPeriod(ctx, &kinesis.IncreaseStreamRetentionPeriodInput{
			StreamName: aws.String(stream), RetentionPeriodHours: aws.Int32(hours),
		})

		return err
	}
	decrease := func(hours int32) error {
		_, err := client.DecreaseStreamRetentionPeriod(ctx, &kinesis.DecreaseStreamRetentionPeriodInput{
			StreamName: aws.String(stream), RetentionPeriodHours: aws.Int32(hours),
		})

		return err
	}
	expect := func(step string, err error, hours int32) {
		t.Helper()

		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		if got := aws.ToInt32(kinesisSummary(t, client, stream).RetentionPeriodHours); got != hours {
			t.Errorf("%s: %d hours, want %d", step, got, hours)
		}
	}

	// Terraform asks for the period a new stream has.
	expect("increase to the current period", increase(24), 24)
	expect("increase", increase(72), 72)
	expectKinesisError(t, "increase to a shorter period", increase(48), "InvalidArgumentException")
	expectKinesisError(t, "increase past 8760 hours", increase(8761), "InvalidArgumentException")
	expectKinesisError(t, "decrease to a longer period", decrease(96), "InvalidArgumentException")
	expectKinesisError(t, "decrease below 24 hours", decrease(23), "InvalidArgumentException")
	expect("decrease", decrease(48), 48)
}

func TestKinesis_StreamTags(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-tags"
	name := aws.String(stream)
	arn := aws.String(kinesisARNPrefix + stream)

	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName: name, ShardCount: aws.Int32(1), Tags: map[string]string{"b": "2", "a": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteStreamOnCleanup(t, client, stream)

	list := func(input *kinesis.ListTagsForStreamInput, more bool, want ...string) {
		t.Helper()

		input.StreamName = name

		out, err := client.ListTagsForStream(ctx, input)
		if err != nil {
			t.Fatalf("ListTagsForStream: %v", err)
		}

		if got := kinesisTags(out.Tags); !slices.Equal(got, want) || aws.ToBool(out.HasMoreTags) != more {
			t.Errorf("ListTagsForStream: %q more=%t, want %q more=%t", got, aws.ToBool(out.HasMoreTags), want, more)
		}
	}

	list(&kinesis.ListTagsForStreamInput{}, false, "a=1", "b=2")

	_, err = client.AddTagsToStream(ctx, &kinesis.AddTagsToStreamInput{
		StreamName: name, Tags: map[string]string{"a": "one", "c": ""},
	})
	if err != nil {
		t.Fatalf("AddTagsToStream: %v", err)
	}

	list(&kinesis.ListTagsForStreamInput{Limit: aws.Int32(2)}, true, "a=one", "b=2")
	list(&kinesis.ListTagsForStreamInput{ExclusiveStartTagKey: aws.String("b")}, false, "c=")

	_, err = client.RemoveTagsFromStream(ctx, &kinesis.RemoveTagsFromStreamInput{
		StreamName: name, TagKeys: []string{"b", "absent"},
	})
	if err != nil {
		t.Fatalf("RemoveTagsFromStream: %v", err)
	}

	list(&kinesis.ListTagsForStreamInput{}, false, "a=one", "c=")

	_, err = client.TagResource(ctx, &kinesis.TagResourceInput{ResourceARN: arn, Tags: map[string]string{"d": "4"}})
	if err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	_, err = client.UntagResource(ctx, &kinesis.UntagResourceInput{ResourceARN: arn, TagKeys: []string{"c"}})
	if err != nil {
		t.Fatalf("UntagResource: %v", err)
	}

	resource, err := client.ListTagsForResource(ctx, &kinesis.ListTagsForResourceInput{ResourceARN: arn})
	if err != nil {
		t.Fatalf("ListTagsForResource: %v", err)
	}

	if got := kinesisTags(resource.Tags); !slices.Equal(got, []string{"a=one", "d=4"}) {
		t.Errorf("ListTagsForResource: %q", got)
	}

	// A stream holds 50 tags, and a request that would pass that adds none.
	many := make(map[string]string, 49)
	for i := range 49 {
		many[fmt.Sprintf("many-%02d", i)] = ""
	}

	_, err = client.AddTagsToStream(ctx, &kinesis.AddTagsToStreamInput{StreamName: name, Tags: many})
	expectKinesisError(t, "51st tag", err, "InvalidArgumentException")
	list(&kinesis.ListTagsForStreamInput{}, false, "a=one", "d=4")
}

func TestKinesis_StreamEncryption(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-encryption"
	name := aws.String(stream)
	shardID := aws.String("shardId-000000000000")

	createKinesisStream(t, client, stream, 1)

	expect := func(step string, encryption types.EncryptionType, keyID string) {
		t.Helper()

		summary := kinesisSummary(t, client, stream)
		if summary.EncryptionType != encryption || aws.ToString(summary.KeyId) != keyID {
			t.Errorf("%s: %s %q, want %s %q", step, summary.EncryptionType, aws.ToString(summary.KeyId), encryption, keyID)
		}
	}
	put := func(want types.EncryptionType) {
		t.Helper()

		out, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
			StreamName: name, Data: []byte("d"), PartitionKey: aws.String("pk"),
		})
		if err != nil {
			t.Fatalf("PutRecord: %v", err)
		}

		if out.EncryptionType != want {
			t.Errorf("PutRecord: encryption %s, want %s", out.EncryptionType, want)
		}
	}

	expect("new stream", types.EncryptionTypeNone, "")
	put(types.EncryptionTypeNone)

	_, err := client.StartStreamEncryption(ctx, &kinesis.StartStreamEncryptionInput{
		StreamName: name, EncryptionType: types.EncryptionTypeKms, KeyId: aws.String("alias/aws/kinesis"),
	})
	if err != nil {
		t.Fatalf("StartStreamEncryption: %v", err)
	}

	expect("started", types.EncryptionTypeKms, "alias/aws/kinesis")
	put(types.EncryptionTypeKms)

	_, err = client.StopStreamEncryption(ctx, &kinesis.StopStreamEncryptionInput{
		StreamName: name, EncryptionType: types.EncryptionTypeNone, KeyId: aws.String("alias/aws/kinesis"),
	})
	expectKinesisError(t, "StopStreamEncryption of type NONE", err, "InvalidArgumentException")

	_, err = client.StopStreamEncryption(ctx, &kinesis.StopStreamEncryptionInput{
		StreamName: name, EncryptionType: types.EncryptionTypeKms, KeyId: aws.String("alias/aws/kinesis"),
	})
	if err != nil {
		t.Fatalf("StopStreamEncryption: %v", err)
	}

	expect("stopped", types.EncryptionTypeNone, "")

	// Records keep the encryption they were put with.
	var got []types.EncryptionType
	for _, r := range readShard(t, client, stream, shardID) {
		got = append(got, r.EncryptionType)
	}

	want := []types.EncryptionType{types.EncryptionTypeNone, types.EncryptionTypeKms}
	if !slices.Equal(got, want) {
		t.Errorf("records: %v, want %v", got, want)
	}
}

func TestKinesis_CreateStreamSettings(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()

	create := func(input *kinesis.CreateStreamInput) error {
		_, err := client.CreateStream(ctx, input)
		if err == nil {
			deleteStreamOnCleanup(t, client, aws.ToString(input.StreamName))
		}

		return err
	}
	mode := func(m types.StreamMode) *types.StreamModeDetails { return &types.StreamModeDetails{StreamMode: m} }

	// A request that names neither a mode nor a shard count is on demand.
	if err := create(&kinesis.CreateStreamInput{StreamName: aws.String("test-create-bare")}); err != nil {
		t.Fatal(err)
	}

	bare := kinesisSummary(t, client, "test-create-bare")
	if bare.StreamModeDetails.StreamMode != types.StreamModeOnDemand || aws.ToInt32(bare.OpenShardCount) != 4 ||
		aws.ToInt32(bare.MaxRecordSizeInKiB) != 1024 {
		t.Errorf("bare create: %s, %d shards, %d KiB, want ON_DEMAND, 4 shards, 1024 KiB",
			bare.StreamModeDetails.StreamMode, aws.ToInt32(bare.OpenShardCount), aws.ToInt32(bare.MaxRecordSizeInKiB))
	}

	large := aws.String("test-create-large")

	err := create(&kinesis.CreateStreamInput{
		StreamName: large, StreamModeDetails: mode(types.StreamModeOnDemand),
		MaxRecordSizeInKiB: aws.Int32(2048), WarmThroughputMiBps: aws.Int32(10),
	})
	if err != nil {
		t.Fatal(err)
	}

	summary := kinesisSummary(t, client, *large)
	if aws.ToInt32(summary.MaxRecordSizeInKiB) != 2048 || summary.WarmThroughput == nil ||
		aws.ToInt32(summary.WarmThroughput.TargetMiBps) != 10 {
		t.Errorf("settings: %d KiB, warm throughput %+v", aws.ToInt32(summary.MaxRecordSizeInKiB), summary.WarmThroughput)
	}

	_, err = client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName: large, Data: make([]byte, 2048*1024), PartitionKey: aws.String("pk"),
	})
	if err != nil {
		t.Errorf("record of the stream's maximum size: %v", err)
	}

	refused := aws.String("test-create-refused")
	expectKinesisError(t, "PROVISIONED without ShardCount", create(&kinesis.CreateStreamInput{
		StreamName: refused, StreamModeDetails: mode(types.StreamModeProvisioned),
	}), "InvalidArgumentException")
	expectKinesisError(t, "ON_DEMAND with ShardCount", create(&kinesis.CreateStreamInput{
		StreamName: refused, ShardCount: aws.Int32(1), StreamModeDetails: mode(types.StreamModeOnDemand),
	}), "InvalidArgumentException")
	expectKinesisError(t, "MaxRecordSizeInKiB below 1024", create(&kinesis.CreateStreamInput{
		StreamName: refused, MaxRecordSizeInKiB: aws.Int32(1023),
	}), "ValidationException")
}

func TestKinesis_PutLimits(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-put-limits"
	name := aws.String(stream)

	createKinesisStream(t, client, stream, 1)

	entries := func(count, size int) []types.PutRecordsRequestEntry {
		out := make([]types.PutRecordsRequestEntry, count)
		for i := range out {
			out[i] = types.PutRecordsRequestEntry{Data: make([]byte, size), PartitionKey: aws.String("pk")}
		}

		return out
	}
	putRecords := func(records []types.PutRecordsRequestEntry) error {
		_, err := client.PutRecords(ctx, &kinesis.PutRecordsInput{StreamName: name, Records: records})

		return err
	}

	expectKinesisError(t, "501 records", putRecords(entries(501, 1)), "ValidationException")
	expectKinesisError(t, "record above 1 MiB", putRecords(entries(1, 1024*1024+1)), "ValidationException")
	// Eleven records of 1 MiB are each allowed, and together are above 10 MiB.
	expectKinesisError(t, "request above 10 MiB", putRecords(entries(11, 1024*1024)), "InvalidArgumentException")

	_, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName: name, Data: make([]byte, 1024*1024+1), PartitionKey: aws.String("pk"),
	})
	expectKinesisError(t, "PutRecord above 1 MiB", err, "ValidationException")

	if got := readShard(t, client, stream, aws.String("shardId-000000000000")); len(got) != 0 {
		t.Fatalf("%d records stored by refused requests", len(got))
	}

	// A partition key is measured in characters, not bytes.
	_, err = client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName: name, Data: []byte("d"), PartitionKey: aws.String(strings.Repeat("é", 256)),
	})
	if err != nil {
		t.Errorf("partition key of 256 characters: %v", err)
	}

	if err := putRecords(entries(500, 1)); err != nil {
		t.Errorf("500 records: %v", err)
	}
}

func TestKinesis_IteratorReuse(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-iterator-reuse"
	name := aws.String(stream)
	shardID := aws.String("shardId-000000000000")

	createKinesisStream(t, client, stream, 1)

	before := time.Now().Truncate(time.Millisecond)

	for _, data := range []string{"first", "second"} {
		_, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
			StreamName: name, Data: []byte(data), PartitionKey: aws.String("pk"),
		})
		if err != nil {
			t.Fatalf("PutRecord: %v", err)
		}
	}

	iterator := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamName: name, ShardId: shardID, ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})

	// A consumer that failed to process a page asks for it again.
	for range 2 {
		page := getKinesisRecords(t, client, iterator, aws.Int32(1))
		if got := kinesisData(page.Records); !slices.Equal(got, []string{"first"}) {
			t.Fatalf("page %q, want first", got)
		}

		if behind := aws.ToInt64(page.MillisBehindLatest); behind <= 0 {
			t.Errorf("%d behind with a record left", behind)
		}

		// The SDK gives milliseconds, which a timestamp in whole seconds loses.
		arrived := aws.ToTime(page.Records[0].ApproximateArrivalTimestamp)
		if arrived.Before(before) || arrived.After(time.Now()) {
			t.Errorf("arrived at %s, put after %s", arrived, before)
		}
	}

	since := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamName: name, ShardId: shardID, ShardIteratorType: types.ShardIteratorTypeAtTimestamp, Timestamp: &before,
	})

	page := getKinesisRecords(t, client, since, nil)
	if got := kinesisData(page.Records); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("AT_TIMESTAMP: %q", got)
	}

	if behind := aws.ToInt64(page.MillisBehindLatest); behind != 0 {
		t.Errorf("%d behind at the latest record", behind)
	}

	_, err := client.GetShardIterator(ctx, &kinesis.GetShardIteratorInput{
		StreamName: name, ShardId: shardID, ShardIteratorType: types.ShardIteratorTypeAtTimestamp,
	})
	expectKinesisError(t, "AT_TIMESTAMP without a Timestamp", err, "InvalidArgumentException")
}

// TestKinesis_ForeignPositions checks that a sequence number or iterator is
// good for the shard it came from only.
func TestKinesis_ForeignPositions(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream, other := "test-positions", "test-positions-other"

	createKinesisStream(t, client, stream, 2)
	createKinesisStream(t, client, other, 1)

	put, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName: aws.String(stream), Data: []byte("d"), PartitionKey: aws.String("pk"), ExplicitHashKey: aws.String("0"),
	})
	if err != nil {
		t.Fatalf("PutRecord: %v", err)
	}

	for target, shardID := range map[string]string{stream: "shardId-000000000001", other: "shardId-000000000000"} {
		_, err := client.GetShardIterator(ctx, &kinesis.GetShardIteratorInput{
			StreamName: aws.String(target), ShardId: aws.String(shardID),
			ShardIteratorType:      types.ShardIteratorTypeAfterSequenceNumber,
			StartingSequenceNumber: put.SequenceNumber,
		})
		expectKinesisError(t, "sequence number of another shard in "+target, err, "InvalidArgumentException")
	}

	iterator := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamName: aws.String(stream), ShardId: aws.String("shardId-000000000000"),
		ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})

	_, err = client.GetRecords(ctx, &kinesis.GetRecordsInput{
		ShardIterator: iterator, StreamARN: aws.String(kinesisARNPrefix + other),
	})
	expectKinesisError(t, "GetRecords with the ARN of another stream", err, "InvalidArgumentException")

	if _, err := client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: aws.String(stream)}); err != nil {
		t.Fatalf("DeleteStream: %v", err)
	}

	createKinesisStream(t, client, stream, 2)

	_, err = client.GetRecords(ctx, &kinesis.GetRecordsInput{ShardIterator: iterator})
	expectKinesisError(t, "iterator of a stream that was recreated", err, "ResourceNotFoundException")
}

func TestKinesis_StreamIdentifiers(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-identifiers"

	createKinesisStream(t, client, stream, 1)

	describe := func(name, arn *string) error {
		_, err := client.DescribeStreamSummary(ctx,
			&kinesis.DescribeStreamSummaryInput{StreamName: name, StreamARN: arn})

		return err
	}

	// kumo holds the streams of all regions together.
	if err := describe(nil, aws.String("arn:aws:kinesis:eu-west-1:000000000000:stream/"+stream)); err != nil {
		t.Errorf("ARN of another region: %v", err)
	}

	expectKinesisError(t, "neither name nor ARN", describe(nil, nil), "InvalidArgumentException")
	expectKinesisError(t, "not an ARN", describe(nil, aws.String("stream/"+stream)), "InvalidArgumentException")
	expectKinesisError(t, "ARN of another account",
		describe(nil, aws.String("arn:aws:kinesis:us-east-1:111111111111:stream/"+stream)), "ResourceNotFoundException")
	expectKinesisError(t, "name and ARN of two streams",
		describe(aws.String("another"), aws.String(kinesisARNPrefix+stream)), "InvalidArgumentException")

	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{StreamName: aws.String(stream), ShardCount: aws.Int32(1)})
	expectKinesisError(t, "stream that exists", err, "ResourceInUseException")
}
