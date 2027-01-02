//go:build integration

package integration

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// kinesisARNPrefix is the ARN of a stream of the default region and account,
// less its name.
const kinesisARNPrefix = "arn:aws:kinesis:us-east-1:000000000000:stream/"

func newKinesisClient(t *testing.T) *kinesis.Client {
	t.Helper()

	return kinesis.NewFromConfig(awsConfig(t), func(o *kinesis.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// createKinesisStream creates a stream and deletes it when the test ends.
func createKinesisStream(t *testing.T, client *kinesis.Client, name string, shardCount int32) {
	t.Helper()

	_, err := client.CreateStream(t.Context(), &kinesis.CreateStreamInput{
		StreamName: aws.String(name),
		ShardCount: aws.Int32(shardCount),
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteStreamOnCleanup(t, client, name)
}

func deleteStreamOnCleanup(t *testing.T, client *kinesis.Client, name string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteStream(context.Background(), &kinesis.DeleteStreamInput{StreamName: aws.String(name)})
	})
}

// kinesisRecord is what a record is expected to be read back as.
type kinesisRecord struct {
	Data, PartitionKey, SequenceNumber string
}

func kinesisRecords(records []types.Record) []kinesisRecord {
	out := make([]kinesisRecord, 0, len(records))
	for _, r := range records {
		out = append(out, kinesisRecord{string(r.Data), aws.ToString(r.PartitionKey), aws.ToString(r.SequenceNumber)})
	}

	return out
}

func kinesisData(records []types.Record) []string {
	out := make([]string, 0, len(records))
	for _, r := range records {
		out = append(out, string(r.Data))
	}

	return out
}

func kinesisIterator(t *testing.T, client *kinesis.Client, input *kinesis.GetShardIteratorInput) *string {
	t.Helper()

	out, err := client.GetShardIterator(t.Context(), input)
	if err != nil {
		t.Fatalf("GetShardIterator %s: %v", input.ShardIteratorType, err)
	}

	return out.ShardIterator
}

func getKinesisRecords(t *testing.T, client *kinesis.Client, iterator *string, limit *int32) *kinesis.GetRecordsOutput {
	t.Helper()

	out, err := client.GetRecords(t.Context(), &kinesis.GetRecordsInput{ShardIterator: iterator, Limit: limit})
	if err != nil {
		t.Fatalf("GetRecords: %v", err)
	}

	return out
}

// readShard returns the records a shard holds.
func readShard(t *testing.T, client *kinesis.Client, stream string, shardID *string) []types.Record {
	t.Helper()

	iterator := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamName:        aws.String(stream),
		ShardId:           shardID,
		ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})

	return getKinesisRecords(t, client, iterator, nil).Records
}

func listKinesisShards(t *testing.T, client *kinesis.Client, stream string) []types.Shard {
	t.Helper()

	out, err := client.ListShards(t.Context(), &kinesis.ListShardsInput{StreamName: aws.String(stream)})
	if err != nil {
		t.Fatalf("ListShards: %v", err)
	}

	return out.Shards
}

// parseDecimal returns a hash key or sequence number as a number.
func parseDecimal(t *testing.T, s string) *big.Int {
	t.Helper()

	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		t.Fatalf("%q is not a decimal number", s)
	}

	return n
}

// checkHashKeyRanges fails unless the shards, in ID order, divide the 128 bit
// hash keys into adjoining ranges of about the same size.
func checkHashKeyRanges(t *testing.T, shards []types.Shard) {
	t.Helper()

	keys := new(big.Int).Lsh(big.NewInt(1), 128)
	share := new(big.Int).Div(keys, big.NewInt(int64(len(shards))))
	next := big.NewInt(0)

	for i, shard := range shards {
		if want := fmt.Sprintf("shardId-%012d", i); aws.ToString(shard.ShardId) != want {
			t.Errorf("shard %d: ID %s, want %s", i, aws.ToString(shard.ShardId), want)
		}

		start := parseDecimal(t, aws.ToString(shard.HashKeyRange.StartingHashKey))
		end := parseDecimal(t, aws.ToString(shard.HashKeyRange.EndingHashKey))

		if start.Cmp(next) != 0 {
			t.Errorf("shard %d starts at %s, want %s", i, start, next)
		}

		next.Add(end, big.NewInt(1))

		size := new(big.Int).Sub(next, start)
		if size.Sub(size, share).CmpAbs(big.NewInt(int64(len(shards)))) > 0 {
			t.Errorf("shard %d holds %s keys more than an equal share", i, size)
		}
	}

	if next.Cmp(keys) != 0 {
		t.Errorf("the ranges end before %s, want %s", next, keys)
	}
}

// expectKinesisError fails unless err is the API error code with HTTP status
// 400 that AWS documents, which the SDK does not retry.
func expectKinesisError(t *testing.T, operation string, err error, code string) {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Errorf("%s: got %v, want %s", operation, err, code)

		return
	}

	var response *awshttp.ResponseError
	if apiErr.ErrorCode() != code || apiErr.ErrorMessage() == "" {
		t.Errorf("%s: got %s %q, want %s with a message", operation, apiErr.ErrorCode(), apiErr.ErrorMessage(), code)
	} else if !errors.As(err, &response) || response.HTTPStatusCode() != 400 {
		t.Errorf("%s: got %v, want HTTP status 400", operation, err)
	}
}

// kinesisStreamView is the settings of a stream that do not change per run.
type kinesisStreamView struct {
	ARN        string `json:"arn"`
	Status     string `json:"status"`
	Mode       string `json:"mode"`
	Retention  int32  `json:"retention,omitempty"`
	Monitoring int    `json:"monitoring,omitempty"`
}

// TestKinesis_StreamSettingsReadBack reads a new stream through every call that
// describes one.
func TestKinesis_StreamSettingsReadBack(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	// The names sort after those of every other test, so ListStreams starts at them.
	provisioned, onDemand := "zz-settings-a", "zz-settings-b"
	before := time.Now().Add(-time.Second)

	createKinesisStream(t, client, provisioned, 3)

	_, err := client.CreateStream(ctx, &kinesis.CreateStreamInput{
		StreamName:        aws.String(onDemand),
		StreamModeDetails: &types.StreamModeDetails{StreamMode: types.StreamModeOnDemand},
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteStreamOnCleanup(t, client, onDemand)

	createdNow := func(operation string, at *time.Time) {
		if at == nil || at.Before(before) || at.After(time.Now().Add(time.Second)) {
			t.Errorf("%s: StreamCreationTimestamp %v, want the time of creation", operation, at)
		}
	}
	views := map[string]any{}

	for _, name := range []string{provisioned, onDemand} {
		described, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{StreamName: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		summarized, err := client.DescribeStreamSummary(ctx, &kinesis.DescribeStreamSummaryInput{StreamName: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		description, summary := described.StreamDescription, summarized.StreamDescriptionSummary
		createdNow("DescribeStream", description.StreamCreationTimestamp)
		createdNow("DescribeStreamSummary", summary.StreamCreationTimestamp)

		views["describe "+name] = kinesisStreamView{
			ARN:        aws.ToString(description.StreamARN),
			Status:     string(description.StreamStatus),
			Mode:       kinesisMode(description.StreamModeDetails),
			Retention:  aws.ToInt32(description.RetentionPeriodHours),
			Monitoring: len(description.EnhancedMonitoring),
		}
		views["summary "+name] = kinesisStreamView{
			ARN:        aws.ToString(summary.StreamARN),
			Status:     string(summary.StreamStatus),
			Mode:       kinesisMode(summary.StreamModeDetails),
			Retention:  aws.ToInt32(summary.RetentionPeriodHours),
			Monitoring: len(summary.EnhancedMonitoring),
		}

		shards := listKinesisShards(t, client, name)
		checkHashKeyRanges(t, shards)

		if got := int(aws.ToInt32(summary.OpenShardCount)); got != len(shards) || got == 0 {
			t.Errorf("%s: OpenShardCount %d, ListShards returns %d", name, got, len(shards))
		}

		if got, want := shardSummaries(description.Shards), shardSummaries(shards); !slices.Equal(got, want) {
			t.Errorf("%s: DescribeStream shards %v, ListShards %v", name, got, want)
		}

		if name == provisioned && len(shards) != 3 {
			t.Errorf("%s: %d shards, want 3", name, len(shards))
		}
	}

	listed, err := client.ListStreams(ctx, &kinesis.ListStreamsInput{ExclusiveStartStreamName: aws.String("zz-settings")})
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range listed.StreamSummaries {
		createdNow("ListStreams", s.StreamCreationTimestamp)

		views["list "+aws.ToString(s.StreamName)] = kinesisStreamView{
			ARN:    aws.ToString(s.StreamARN),
			Status: string(s.StreamStatus),
			Mode:   kinesisMode(s.StreamModeDetails),
		}
	}

	golden.New(t).Assert(t.Name(), views)
}

// kinesisMode returns the capacity mode a response names, if it names one.
func kinesisMode(details *types.StreamModeDetails) string {
	if details == nil {
		return ""
	}

	return string(details.StreamMode)
}

// shardSummaries names each shard with its ranges.
func shardSummaries(shards []types.Shard) []string {
	out := make([]string, 0, len(shards))
	for _, s := range shards {
		out = append(out, strings.Join([]string{
			aws.ToString(s.ShardId),
			aws.ToString(s.HashKeyRange.StartingHashKey),
			aws.ToString(s.HashKeyRange.EndingHashKey),
			aws.ToString(s.SequenceNumberRange.StartingSequenceNumber),
		}, " "))
	}

	return out
}

func TestKinesis_CreateStreamRefusals(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	longest := "zz-longest.name_" + strings.Repeat("a", 112)

	createKinesisStream(t, client, longest, 2)

	create := func(input *kinesis.CreateStreamInput) error {
		_, err := client.CreateStream(ctx, input)
		if err == nil && aws.ToString(input.StreamName) != longest {
			deleteStreamOnCleanup(t, client, aws.ToString(input.StreamName))
		}

		return err
	}

	for _, name := range []string{"", "tenant/stream", "tenant:stream", "tenant stream", longest + "a"} {
		err := create(&kinesis.CreateStreamInput{StreamName: aws.String(name), ShardCount: aws.Int32(1)})
		expectKinesisError(t, "name "+name, err, "ValidationException")
	}

	err := create(&kinesis.CreateStreamInput{StreamName: aws.String("zz-no-shards"), ShardCount: aws.Int32(0)})
	expectKinesisError(t, "no shards", err, "ValidationException")

	err = create(&kinesis.CreateStreamInput{
		StreamName:        aws.String("zz-unknown-mode"),
		ShardCount:        aws.Int32(1),
		StreamModeDetails: &types.StreamModeDetails{StreamMode: "BURSTING"},
	})
	expectKinesisError(t, "unknown mode", err, "ValidationException")

	err = create(&kinesis.CreateStreamInput{StreamName: aws.String(longest), ShardCount: aws.Int32(5)})
	expectKinesisError(t, "existing name", err, "ResourceInUseException")

	if got := len(listKinesisShards(t, client, longest)); got != 2 {
		t.Errorf("the refused CreateStream left %d shards, want 2", got)
	}
}

// TestKinesis_ShardOfRecord checks that records go to the shard whose range
// holds the MD5 of the partition key, or the ExplicitHashKey, and are read back
// from it in the order written.
func TestKinesis_ShardOfRecord(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-shard-of-record"
	before := time.Now().Add(-time.Second)

	createKinesisStream(t, client, stream, 4)

	shards := listKinesisShards(t, client, stream)
	shardFor := func(hashKey *big.Int) string {
		for _, s := range shards {
			if hashKey.Cmp(parseDecimal(t, aws.ToString(s.HashKeyRange.StartingHashKey))) >= 0 &&
				hashKey.Cmp(parseDecimal(t, aws.ToString(s.HashKeyRange.EndingHashKey))) <= 0 {
				return aws.ToString(s.ShardId)
			}
		}

		t.Fatalf("no shard holds the hash key %s", hashKey)

		return ""
	}

	type put struct{ key, explicit string }

	var puts []put

	for i := range 16 {
		puts = append(puts, put{key: fmt.Sprintf("key-%d", i)})
	}

	// The first and last hash key of every shard, which the partition key
	// would send elsewhere.
	for _, s := range shards {
		puts = append(puts,
			put{key: "first", explicit: aws.ToString(s.HashKeyRange.StartingHashKey)},
			put{key: "last", explicit: aws.ToString(s.HashKeyRange.EndingHashKey)})
	}

	want := map[string][]kinesisRecord{}
	record := func(data string, p put, shardID, seq *string) {
		hashKey := new(big.Int)
		if p.explicit == "" {
			sum := md5.Sum([]byte(p.key))
			hashKey.SetBytes(sum[:])
		} else {
			hashKey = parseDecimal(t, p.explicit)
		}

		if got, want := aws.ToString(shardID), shardFor(hashKey); got != want {
			t.Errorf("%s (key %s, explicit %q): shard %s, want %s", data, p.key, p.explicit, got, want)
		}

		want[aws.ToString(shardID)] = append(want[aws.ToString(shardID)], kinesisRecord{data, p.key, aws.ToString(seq)})
	}
	explicit := func(p put) *string {
		if p.explicit == "" {
			return nil
		}

		return aws.String(p.explicit)
	}

	for i, p := range puts {
		data := fmt.Sprintf("single-%d", i)

		out, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
			StreamName: aws.String(stream), Data: []byte(data), PartitionKey: aws.String(p.key), ExplicitHashKey: explicit(p),
		})
		if err != nil {
			t.Fatal(err)
		}

		record(data, p, out.ShardId, out.SequenceNumber)
	}

	entries := make([]types.PutRecordsRequestEntry, 0, len(puts))
	for i, p := range puts {
		entries = append(entries, types.PutRecordsRequestEntry{
			Data: fmt.Appendf(nil, "batch-%d", i), PartitionKey: aws.String(p.key), ExplicitHashKey: explicit(p),
		})
	}

	out, err := client.PutRecords(ctx, &kinesis.PutRecordsInput{StreamName: aws.String(stream), Records: entries})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Records) != len(puts) || aws.ToInt32(out.FailedRecordCount) != 0 {
		t.Fatalf("PutRecords: %d results, %d failed", len(out.Records), aws.ToInt32(out.FailedRecordCount))
	}

	for i, result := range out.Records {
		record(fmt.Sprintf("batch-%d", i), puts[i], result.ShardId, result.SequenceNumber)
	}

	for _, s := range shards {
		records := readShard(t, client, stream, s.ShardId)
		if got := kinesisRecords(records); !slices.Equal(got, want[aws.ToString(s.ShardId)]) {
			t.Errorf("%s holds %v, want %v", aws.ToString(s.ShardId), got, want[aws.ToString(s.ShardId)])
		}

		checkArrival(t, records, before)
		checkSequenceOrder(t, records)
	}
}

func checkArrival(t *testing.T, records []types.Record, before time.Time) {
	t.Helper()

	for _, r := range records {
		at := r.ApproximateArrivalTimestamp
		if at == nil || at.Before(before) || at.After(time.Now().Add(time.Second)) {
			t.Errorf("%s: ApproximateArrivalTimestamp %v, want the time of the put", r.Data, at)
		}
	}
}

// checkSequenceOrder fails unless the sequence numbers increase as numbers,
// which is how consumers compare them.
func checkSequenceOrder(t *testing.T, records []types.Record) {
	t.Helper()

	last := big.NewInt(-1)

	for _, r := range records {
		n := parseDecimal(t, aws.ToString(r.SequenceNumber))
		if n.Cmp(last) <= 0 {
			t.Errorf("sequence number %s does not follow %s", n, last)
		}

		last = n
	}
}

func TestKinesis_PutRefusals(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-put-refusals"

	createKinesisStream(t, client, stream, 1)

	put := func(key string, explicit *string) error {
		_, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
			StreamName: aws.String(stream), Data: []byte("refused"), PartitionKey: aws.String(key), ExplicitHashKey: explicit,
		})

		return err
	}

	expectKinesisError(t, "empty partition key", put("", nil), "InvalidArgumentException")
	expectKinesisError(t, "257 character partition key", put(strings.Repeat("k", 257), nil), "InvalidArgumentException")

	// 2^128 is one above the last hash key.
	badHashKeys := []string{"one", "-1", "+1", "340282366920938463463374607431768211456"}
	for _, hashKey := range badHashKeys {
		expectKinesisError(t, "explicit hash key "+hashKey, put("pk", aws.String(hashKey)), "InvalidArgumentException")
	}

	// A PutRecords request with one entry that is not valid is refused as a
	// whole, so its other entry is not stored either.
	valid := types.PutRecordsRequestEntry{Data: []byte("refused"), PartitionKey: aws.String("pk")}
	invalid := []types.PutRecordsRequestEntry{{Data: []byte("refused"), PartitionKey: aws.String("")}}

	for _, hashKey := range badHashKeys {
		invalid = append(invalid, types.PutRecordsRequestEntry{
			Data: []byte("refused"), PartitionKey: aws.String("pk"), ExplicitHashKey: aws.String(hashKey),
		})
	}

	for _, entry := range invalid {
		_, err := client.PutRecords(ctx, &kinesis.PutRecordsInput{
			StreamName: aws.String(stream), Records: []types.PutRecordsRequestEntry{valid, entry},
		})
		expectKinesisError(t, "PutRecords with an entry that is not valid", err, "InvalidArgumentException")
	}

	_, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName: aws.String(stream), Data: []byte("accepted"), PartitionKey: aws.String(strings.Repeat("k", 256)),
	})
	if err != nil {
		t.Fatalf("256 character partition key: %v", err)
	}

	got := kinesisData(readShard(t, client, stream, aws.String("shardId-000000000000")))
	if !slices.Equal(got, []string{"accepted"}) {
		t.Errorf("the shard holds %q, want only the accepted record", got)
	}
}

func TestKinesis_ShardIteratorTypes(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-iterator-types"
	shardID := aws.String("shardId-000000000000")

	createKinesisStream(t, client, stream, 1)

	start := listKinesisShards(t, client, stream)[0].SequenceNumberRange.StartingSequenceNumber
	iterator := func(iteratorType types.ShardIteratorType, seq *string) *string {
		return kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
			StreamName: aws.String(stream), ShardId: shardID, ShardIteratorType: iteratorType, StartingSequenceNumber: seq,
		})
	}
	put := func(data string) *string {
		out, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
			StreamName: aws.String(stream), Data: []byte(data), PartitionKey: aws.String("pk"),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.SequenceNumber
	}
	expect := func(name string, from *string, want ...string) {
		if got := kinesisData(getKinesisRecords(t, client, from, nil).Records); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}

	expect("AT_SEQUENCE_NUMBER of an empty shard", iterator(types.ShardIteratorTypeAtSequenceNumber, start))
	put("old")

	latest := iterator(types.ShardIteratorTypeLatest, nil)
	middle := put("middle")

	put("new")

	expect("LATEST", latest, "middle", "new")
	expect("TRIM_HORIZON", iterator(types.ShardIteratorTypeTrimHorizon, nil), "old", "middle", "new")
	expect("AT_SEQUENCE_NUMBER", iterator(types.ShardIteratorTypeAtSequenceNumber, middle), "middle", "new")
	expect("AFTER_SEQUENCE_NUMBER", iterator(types.ShardIteratorTypeAfterSequenceNumber, middle), "new")
	expect("AT_SEQUENCE_NUMBER of the shard", iterator(types.ShardIteratorTypeAtSequenceNumber, start), "old", "middle", "new")
	expect("AFTER_SEQUENCE_NUMBER of the shard", iterator(types.ShardIteratorTypeAfterSequenceNumber, start), "old", "middle", "new")

	refused := func(name, code string, input kinesis.GetShardIteratorInput) {
		input.StreamName = aws.String(stream)
		_, err := client.GetShardIterator(ctx, &input)
		expectKinesisError(t, name, err, code)
	}

	// The last one is a number that kumo has not issued.
	for _, seq := range []string{"", "first", "000000000099999999999"} {
		refused("sequence number "+seq, "InvalidArgumentException", kinesis.GetShardIteratorInput{
			ShardId: shardID, ShardIteratorType: types.ShardIteratorTypeAtSequenceNumber, StartingSequenceNumber: aws.String(seq),
		})
	}

	refused("unknown type", "InvalidArgumentException", kinesis.GetShardIteratorInput{
		ShardId: shardID, ShardIteratorType: "SOMEWHERE",
	})
	refused("unknown shard", "ResourceNotFoundException", kinesis.GetShardIteratorInput{
		ShardId: aws.String("shardId-000000000009"), ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})
}

// TestKinesis_PollShard reads a shard the way a consumer does, following
// NextShardIterator.
func TestKinesis_PollShard(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-poll-shard"

	createKinesisStream(t, client, stream, 1)

	put := func(data string) {
		_, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
			StreamName: aws.String(stream), Data: []byte(data), PartitionKey: aws.String("pk"),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, data := range []string{"0", "1", "2", "3", "4"} {
		put(data)
	}

	next := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamName:        aws.String(stream),
		ShardId:           aws.String("shardId-000000000000"),
		ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})
	poll := func(atTip bool, want ...string) {
		out := getKinesisRecords(t, client, next, aws.Int32(2))
		if got := kinesisData(out.Records); !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}

		if behind := aws.ToInt64(out.MillisBehindLatest); atTip && behind != 0 {
			t.Errorf("%q: MillisBehindLatest %d at the tip of the shard", want, behind)
		}

		next = out.NextShardIterator
		if next == nil {
			t.Fatalf("%q: no NextShardIterator for an open shard", want)
		}
	}

	poll(false, "0", "1")
	poll(false, "2", "3")
	poll(true, "4")
	poll(true)
	put("5")
	poll(true, "5")
}

func TestKinesis_ByStreamARN(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	stream := "test-by-arn"
	streamARN := aws.String(kinesisARNPrefix + stream)
	shardID := aws.String("shardId-000000000000")

	createKinesisStream(t, client, stream, 1)

	_, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamARN: streamARN, Data: []byte("single"), PartitionKey: aws.String("pk"),
	})
	if err != nil {
		t.Fatalf("PutRecord: %v", err)
	}

	_, err = client.PutRecords(ctx, &kinesis.PutRecordsInput{
		StreamARN: streamARN,
		Records:   []types.PutRecordsRequestEntry{{Data: []byte("batch"), PartitionKey: aws.String("pk")}},
	})
	if err != nil {
		t.Fatalf("PutRecords: %v", err)
	}

	iterator := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamARN: streamARN, ShardId: shardID, ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	})
	if got := kinesisData(getKinesisRecords(t, client, iterator, nil).Records); !slices.Equal(got, []string{"single", "batch"}) {
		t.Errorf("GetRecords: got %q", got)
	}

	described, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{StreamARN: streamARN})
	if err != nil {
		t.Fatalf("DescribeStream: %v", err)
	}

	summarized, err := client.DescribeStreamSummary(ctx, &kinesis.DescribeStreamSummaryInput{StreamARN: streamARN})
	if err != nil {
		t.Fatalf("DescribeStreamSummary: %v", err)
	}

	listed, err := client.ListShards(ctx, &kinesis.ListShardsInput{StreamARN: streamARN})
	if err != nil {
		t.Fatalf("ListShards: %v", err)
	}

	names := []string{
		aws.ToString(described.StreamDescription.StreamName),
		aws.ToString(summarized.StreamDescriptionSummary.StreamName),
	}
	if !slices.Equal(names, []string{stream, stream}) || len(listed.Shards) != 1 {
		t.Errorf("described %q with %d shards", names, len(listed.Shards))
	}

	if _, err := client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamARN: streamARN}); err != nil {
		t.Fatalf("DeleteStream: %v", err)
	}

	_, err = client.DescribeStream(ctx, &kinesis.DescribeStreamInput{StreamName: aws.String(stream)})
	expectKinesisError(t, "DescribeStream after DeleteStream", err, "ResourceNotFoundException")
}

// TestKinesis_DeletedStream calls every operation on a stream that was deleted.
func TestKinesis_DeletedStream(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := aws.String("zz-deleted")
	shardID := aws.String("shardId-000000000000")

	createKinesisStream(t, client, *name, 1)

	iteratorInput := &kinesis.GetShardIteratorInput{
		StreamName: name, ShardId: shardID, ShardIteratorType: types.ShardIteratorTypeTrimHorizon,
	}
	iterator := kinesisIterator(t, client, iteratorInput)

	if _, err := client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: name}); err != nil {
		t.Fatal(err)
	}

	listed, err := client.ListStreams(ctx, &kinesis.ListStreamsInput{ExclusiveStartStreamName: aws.String("zz-delete")})
	if err != nil {
		t.Fatal(err)
	}

	if slices.Contains(listed.StreamNames, *name) {
		t.Error("ListStreams still returns the deleted stream")
	}

	notFound := func(operation string, err error) {
		expectKinesisError(t, operation, err, "ResourceNotFoundException")
	}

	_, err = client.DescribeStream(ctx, &kinesis.DescribeStreamInput{StreamName: name})
	notFound("DescribeStream", err)
	_, err = client.DescribeStreamSummary(ctx, &kinesis.DescribeStreamSummaryInput{StreamName: name})
	notFound("DescribeStreamSummary", err)
	_, err = client.ListShards(ctx, &kinesis.ListShardsInput{StreamName: name})
	notFound("ListShards", err)
	_, err = client.PutRecord(ctx, &kinesis.PutRecordInput{StreamName: name, Data: []byte("d"), PartitionKey: aws.String("pk")})
	notFound("PutRecord", err)
	_, err = client.PutRecords(ctx, &kinesis.PutRecordsInput{
		StreamName: name,
		Records:    []types.PutRecordsRequestEntry{{Data: []byte("d"), PartitionKey: aws.String("pk")}},
	})
	notFound("PutRecords", err)
	_, err = client.GetShardIterator(ctx, iteratorInput)
	notFound("GetShardIterator", err)
	_, err = client.GetRecords(ctx, &kinesis.GetRecordsInput{ShardIterator: iterator})
	notFound("GetRecords", err)
	_, err = client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: name})
	notFound("DeleteStream", err)

	_, err = client.GetRecords(ctx, &kinesis.GetRecordsInput{ShardIterator: aws.String("not-an-iterator")})
	expectKinesisError(t, "GetRecords with a forged iterator", err, "InvalidArgumentException")
}

// TestKinesis_ListStreamsPaging lists one stream more than a page holds.
func TestKinesis_ListStreamsPaging(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	// The names sort after those of every other test, so the pages hold only them.
	names := make([]string, 101)
	for i := range names {
		names[i] = fmt.Sprintf("zz-cap-%03d", i)
		createKinesisStream(t, client, names[i], 1)
	}

	expect := func(page string, input *kinesis.ListStreamsInput, want []string, more bool) *string {
		out, err := client.ListStreams(ctx, input)
		if err != nil {
			t.Fatalf("%s: %v", page, err)
		}

		summarized := make([]string, 0, len(out.StreamSummaries))
		for _, s := range out.StreamSummaries {
			summarized = append(summarized, aws.ToString(s.StreamName))
		}

		if !slices.Equal(out.StreamNames, want) || !slices.Equal(summarized, want) {
			t.Errorf("%s: names %q, summaries %q, want %q", page, out.StreamNames, summarized, want)
		}

		if aws.ToBool(out.HasMoreStreams) != more || (out.NextToken != nil) != more {
			t.Errorf("%s: HasMoreStreams %t, NextToken %v, want more %t",
				page, aws.ToBool(out.HasMoreStreams), out.NextToken, more)
		}

		return out.NextToken
	}
	start := aws.String("zz-cap")

	token := expect("default", &kinesis.ListStreamsInput{ExclusiveStartStreamName: start}, names[:100], true)
	expect("largest Limit", &kinesis.ListStreamsInput{ExclusiveStartStreamName: start, Limit: aws.Int32(10000)}, names[:100], true)
	expect("next page", &kinesis.ListStreamsInput{NextToken: token}, names[100:], false)
	expect("full last page", &kinesis.ListStreamsInput{
		ExclusiveStartStreamName: aws.String(names[98]), Limit: aws.Int32(2),
	}, names[99:], false)
	expect("Limit 1", &kinesis.ListStreamsInput{ExclusiveStartStreamName: start, Limit: aws.Int32(1)}, names[:1], true)

	for _, limit := range []int32{0, 10001} {
		_, err := client.ListStreams(ctx, &kinesis.ListStreamsInput{Limit: aws.Int32(limit)})
		expectKinesisError(t, fmt.Sprintf("Limit %d", limit), err, "InvalidArgumentException")
	}
}

func TestKinesis_ListPagingAfterDeletion(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	names := []string{"test-paging-stream-a", "test-paging-stream-b", "test-paging-stream-c", "test-paging-stream-d"}

	for _, name := range names {
		createKinesisStream(t, client, name, 2)
	}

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

func kinesisShardPage(t *testing.T, shards []types.Shard, more, nextToken bool) kinesisPage {
	t.Helper()

	if !slices.IsSortedFunc(shards, func(a, b types.Shard) int {
		return strings.Compare(aws.ToString(a.ShardId), aws.ToString(b.ShardId))
	}) {
		t.Error("the shards of a page are not in ID order")
	}

	page := kinesisPage{Items: len(shards), More: more, NextToken: nextToken}
	if page.Items > 0 {
		page.First = aws.ToString(shards[0].ShardId)
	}

	return page
}

func TestKinesis_DescribeStreamPaging(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-describe-paging-stream"
	createKinesisStream(t, client, name, 101)

	describe := func(after *string, limit *int32) kinesisPage {
		out, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{
			StreamName:            aws.String(name),
			ExclusiveStartShardId: after,
			Limit:                 limit,
		})
		if err != nil {
			t.Fatal(err)
		}

		return kinesisShardPage(t, out.StreamDescription.Shards, aws.ToBool(out.StreamDescription.HasMoreShards), false)
	}
	firstShard := aws.String("shardId-000000000000")

	golden.New(t).Assert(t.Name(), map[string]any{
		"default":        describe(nil, nil),
		"overCap":        describe(nil, aws.Int32(10000)),
		"exactRest":      describe(firstShard, aws.Int32(100)),
		"oneShortOfRest": describe(firstShard, aws.Int32(99)),
	})

	_, err := client.DescribeStream(ctx, &kinesis.DescribeStreamInput{StreamName: aws.String(name), Limit: aws.Int32(0)})
	expectKinesisError(t, "Limit 0", err, "InvalidArgumentException")
}

func TestKinesis_ListShardsPaging(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name, other := "test-list-shards-paging-stream", "test-list-shards-other-stream"
	createKinesisStream(t, client, name, 4)
	createKinesisStream(t, client, other, 1)

	list := func(input *kinesis.ListShardsInput) *kinesis.ListShardsOutput {
		out, err := client.ListShards(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	page := func(out *kinesis.ListShardsOutput) kinesisPage {
		return kinesisShardPage(t, out.Shards, out.NextToken != nil, out.NextToken != nil)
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

	// Every page of one shard gives the token of the next.
	var walked []string

	input := &kinesis.ListShardsInput{StreamName: stream, MaxResults: aws.Int32(1)}
	for range len(full.Shards) + 1 {
		out := list(input)
		for _, s := range out.Shards {
			walked = append(walked, aws.ToString(s.ShardId))
		}

		if out.NextToken == nil {
			break
		}

		input = &kinesis.ListShardsInput{NextToken: out.NextToken, MaxResults: aws.Int32(1)}
	}

	if len(walked) != 4 || len(slices.Compact(walked)) != 4 {
		t.Errorf("reading one shard at a time returned %q", walked)
	}

	for label, input := range map[string]*kinesis.ListShardsInput{
		"NextToken with StreamName":              {NextToken: first.NextToken, StreamName: stream},
		"NextToken with ExclusiveStartShardId":   {NextToken: first.NextToken, ExclusiveStartShardId: aws.String("shardId-000000000001")},
		"NextToken with StreamCreationTimestamp": {NextToken: first.NextToken, StreamCreationTimestamp: aws.Time(time.Now())},
		"NextToken of another stream":            {NextToken: first.NextToken, StreamARN: aws.String(kinesisARNPrefix + other)},
		"forged NextToken":                       {NextToken: aws.String("not-a-token")},
		"MaxResults 0":                           {StreamName: stream, MaxResults: aws.Int32(0)},
		"MaxResults 10001":                       {StreamName: stream, MaxResults: aws.Int32(10001)},
	} {
		_, err := client.ListShards(ctx, input)
		expectKinesisError(t, label, err, "InvalidArgumentException")
	}

	if _, err := client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: stream}); err != nil {
		t.Fatal(err)
	}

	_, goneErr := client.ListShards(ctx, &kinesis.ListShardsInput{NextToken: first.NextToken})
	expectKinesisError(t, "NextToken of a deleted stream", goneErr, "ResourceNotFoundException")
}

func TestKinesis_ListShardsPageCap(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-list-shards-cap-stream"
	createKinesisStream(t, client, name, 1001)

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

		pages[label] = kinesisShardPage(t, out.Shards, out.NextToken != nil, out.NextToken != nil)
		pages[label+"Rest"] = kinesisShardPage(t, rest.Shards, rest.NextToken != nil, rest.NextToken != nil)
	}

	golden.New(t).Assert(t.Name(), pages)
}
