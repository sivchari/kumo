//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dynamodbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodbstreams"
	streamtypes "github.com/aws/aws-sdk-go-v2/service/dynamodbstreams/types"
	"github.com/sivchari/golden"
)

func newDynamoDBStreamsClient(t *testing.T) *dynamodbstreams.Client {
	t.Helper()

	return dynamodbstreams.NewFromConfig(awsConfig(t), func(o *dynamodbstreams.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// createStreamTable creates a DynamoDB table with a stream of the given view
// type, deletes it after the test and returns the stream ARN.
func createStreamTable(t *testing.T, tableName string, view dynamodbtypes.StreamViewType) string {
	t.Helper()

	ddbClient := newDynamoDBClient(t)

	createOutput, err := ddbClient.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName:            aws.String(tableName),
		KeySchema:            dynamoDBKeySchema("pk"),
		AttributeDefinitions: dynamoDBStringDefinitions("pk"),
		BillingMode:          dynamodbtypes.BillingModePayPerRequest,
		StreamSpecification: &dynamodbtypes.StreamSpecification{
			StreamEnabled:  aws.Bool(true),
			StreamViewType: view,
		},
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = ddbClient.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	if createOutput.TableDescription.LatestStreamArn == nil {
		t.Fatal("expected LatestStreamArn to be set")
	}

	return *createOutput.TableDescription.LatestStreamArn
}

// shardIterator returns an iterator of the type over the only shard.
func shardIterator(t *testing.T, client *dynamodbstreams.Client, streamArn string, typ streamtypes.ShardIteratorType) *string {
	t.Helper()

	described, err := client.DescribeStream(t.Context(), &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(streamArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(described.StreamDescription.Shards) == 0 {
		t.Fatal("expected at least one shard")
	}

	out, err := client.GetShardIterator(t.Context(), &dynamodbstreams.GetShardIteratorInput{
		StreamArn:         aws.String(streamArn),
		ShardId:           described.StreamDescription.Shards[0].ShardId,
		ShardIteratorType: typ,
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.ShardIterator
}

// readRecords reads from the iterator until it answers at least count records.
func readRecords(t *testing.T, client *dynamodbstreams.Client, iterator *string, count int) *dynamodbstreams.GetRecordsOutput {
	t.Helper()

	var out *dynamodbstreams.GetRecordsOutput

	waitFor(t, 10*time.Second, "stream records propagated", func() bool {
		var err error

		out, err = client.GetRecords(t.Context(), &dynamodbstreams.GetRecordsInput{ShardIterator: iterator})
		if err != nil {
			t.Fatal(err)
		}

		return len(out.Records) >= count
	})

	return out
}

func putStreamItem(t *testing.T, client *dynamodb.Client, tableName, pk string, data dynamodbtypes.AttributeValue) {
	t.Helper()

	putDynamoDBItems(t, client, tableName, dynamoDBItem{"pk": dynamoDBString(pk), "data": data})
}

var streamIgnored = golden.WithIgnoreFields(
	"ResultMetadata", "NextShardIterator", "EventID", "SequenceNumber", "ApproximateCreationDateTime",
)

func TestDynamoDBStreams_DescribeStream(t *testing.T) {
	streamsClient := newDynamoDBStreamsClient(t)
	ctx := t.Context()
	streamArn := createStreamTable(t, "test-streams-describe", dynamodbtypes.StreamViewTypeNewAndOldImages)

	describeOutput, err := streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(streamArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ResultMetadata", "StreamArn", "StreamLabel", "CreationRequestDateTime",
		"StartingSequenceNumber", "ShardId",
	)).Assert(t.Name(), describeOutput)

	assertStreamIdentifiers(t, "test-streams-describe", describeOutput.StreamDescription)

	_, err = streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(streamArn + "-missing"),
	})

	golden.New(t).Assert(t.Name()+"_missing", apiErrorOf(t, err)["Code"])

	// Asking for the shards after the last one ends a paging loop.
	rest, err := streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
		StreamArn:             aws.String(streamArn),
		ExclusiveStartShardId: describeOutput.StreamDescription.Shards[0].ShardId,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(streamArn), Limit: aws.Int32(101),
	})

	golden.New(t).Assert(t.Name()+"_paging", map[string]any{
		"shards after the last": len(rest.StreamDescription.Shards),
		"limit 101":             apiErrorOf(t, err)["Code"],
	})
}

// assertStreamIdentifiers checks what differs from run to run in the
// description of the table's stream.
func assertStreamIdentifiers(t *testing.T, tableName string, stream *streamtypes.StreamDescription) {
	t.Helper()

	table, err := newDynamoDBClient(t).DescribeTable(t.Context(), &dynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}

	other, err := newDynamoDBStreamsClient(t).DescribeStream(t.Context(), &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(createStreamTable(t, tableName+"-other", dynamodbtypes.StreamViewTypeKeysOnly)),
	})
	if err != nil {
		t.Fatal(err)
	}

	label, err := time.Parse("2006-01-02T15:04:05.000", aws.ToString(stream.StreamLabel))
	if err != nil {
		t.Fatal(err)
	}

	shard := aws.ToString(stream.Shards[0].ShardId)

	golden.New(t).Assert(t.Name()+"_identifiers", map[string]any{
		// The API model bounds a shard ID, and botocore refuses to send one
		// outside the bounds.
		"shard ID of 28 to 65 characters": len(shard) >= 28 && len(shard) <= 65,
		"another stream, another shard":   shard != aws.ToString(other.StreamDescription.Shards[0].ShardId),
		"label in UTC":                    time.Since(label).Abs() < time.Minute,
		"label of the table is the same":  aws.ToString(table.Table.LatestStreamLabel) == aws.ToString(stream.StreamLabel),
	})
}

// TestDynamoDBStreams_GetRecordsLimits pages through records by the limits of
// one answer: 1 MB, and the count of Limit.
func TestDynamoDBStreams_GetRecordsLimits(t *testing.T) {
	ddbClient := newDynamoDBClient(t)
	streamsClient := newDynamoDBStreamsClient(t)
	tableName := "test-streams-limits"
	streamArn := createStreamTable(t, tableName, dynamodbtypes.StreamViewTypeNewImage)

	for _, key := range []string{"a", "b", "c"} {
		putStreamItem(t, ddbClient, tableName, key, dynamoDBString(strings.Repeat("x", 390_000)))
	}

	iterator := shardIterator(t, streamsClient, streamArn, streamtypes.ShardIteratorTypeTrimHorizon)
	first := readRecords(t, streamsClient, iterator, 1)
	// The records left may be none, so this read does not wait for any.
	rest, err := streamsClient.GetRecords(t.Context(), &dynamodbstreams.GetRecordsInput{
		ShardIterator: first.NextShardIterator,
	})
	if err != nil {
		t.Fatal(err)
	}

	refused := func(limit int32) map[string]string {
		_, err := streamsClient.GetRecords(t.Context(), &dynamodbstreams.GetRecordsInput{
			ShardIterator: iterator, Limit: aws.Int32(limit),
		})

		return apiErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"records within 1 MB": len(first.Records),
		"records after them":  len(rest.Records),
		"size of a record":    first.Records[0].Dynamodb.SizeBytes,
		"limit 0":             refused(0),
		"limit 1001":          refused(1001),
	})
}

// TestDynamoDBStreams_TransactAndBatchWrites reads what transactions and batches
// changed. A write that changes nothing leaves no record.
func TestDynamoDBStreams_TransactAndBatchWrites(t *testing.T) {
	ddbClient := newDynamoDBClient(t)
	streamsClient := newDynamoDBStreamsClient(t)
	ctx := t.Context()
	tableName := "test-streams-transactions"
	streamArn := createStreamTable(t, tableName, dynamodbtypes.StreamViewTypeNewAndOldImages)
	table := aws.String(tableName)
	key := func(pk string) dynamoDBItem { return dynamoDBItem{"pk": dynamoDBString(pk)} }

	putStreamItem(t, ddbClient, tableName, "kept", dynamoDBString("x"))
	putStreamItem(t, ddbClient, tableName, "kept", dynamoDBString("x"))

	if _, err := ddbClient.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []dynamodbtypes.TransactWriteItem{
			{Put: &dynamodbtypes.Put{TableName: table, Item: key("transacted")}},
			{Update: &dynamodbtypes.Update{
				TableName: table, Key: key("kept"),
				UpdateExpression:          aws.String("SET #d = :v"),
				ExpressionAttributeNames:  map[string]string{"#d": "data"},
				ExpressionAttributeValues: dynamoDBItem{":v": dynamoDBString("y")},
			}},
			{Delete: &dynamodbtypes.Delete{TableName: table, Key: key("never written")}},
			{ConditionCheck: &dynamodbtypes.ConditionCheck{
				TableName: table, Key: key("only checked"),
				ConditionExpression: aws.String("attribute_not_exists(pk)"),
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := ddbClient.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
		RequestItems: map[string][]dynamodbtypes.WriteRequest{tableName: {
			{PutRequest: &dynamodbtypes.PutRequest{Item: key("batched")}},
			{DeleteRequest: &dynamodbtypes.DeleteRequest{Key: key("transacted")}},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	iterator := shardIterator(t, streamsClient, streamArn, streamtypes.ShardIteratorTypeTrimHorizon)

	golden.New(t, streamIgnored).Assert(t.Name(), readRecords(t, streamsClient, iterator, 5))
}

// TestDynamoDBStreams_DeleteTable reads the stream of a deleted table to its
// end, beside the stream of the table that took its name.
func TestDynamoDBStreams_DeleteTable(t *testing.T) {
	ddbClient := newDynamoDBClient(t)
	streamsClient := newDynamoDBStreamsClient(t)
	ctx := t.Context()
	tableName := uniqueName("test-streams-deleted")
	deletedArn := createStreamTable(t, tableName, dynamodbtypes.StreamViewTypeKeysOnly)

	putStreamItem(t, ddbClient, tableName, "a", dynamoDBString("x"))

	iterator := shardIterator(t, streamsClient, deletedArn, streamtypes.ShardIteratorTypeTrimHorizon)

	if _, err := ddbClient.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String(tableName)}); err != nil {
		t.Fatal(err)
	}

	described, err := streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(deletedArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	last, err := streamsClient.GetRecords(ctx, &dynamodbstreams.GetRecordsInput{ShardIterator: iterator})
	if err != nil {
		t.Fatal(err)
	}

	liveArn := createStreamTable(t, tableName, dynamodbtypes.StreamViewTypeKeysOnly)

	// listed names the streams of a page, and whether more follow.
	listed := func(start *string) ([]string, *string) {
		out, err := streamsClient.ListStreams(ctx, &dynamodbstreams.ListStreamsInput{
			TableName: aws.String(tableName), Limit: aws.Int32(1), ExclusiveStartStreamArn: start,
		})
		if err != nil {
			t.Fatal(err)
		}

		found := []string{}

		for _, stream := range out.Streams {
			switch aws.ToString(stream.StreamArn) {
			case deletedArn:
				found = append(found, "deleted")
			case liveArn:
				found = append(found, "live")
			default:
				found = append(found, "another: "+aws.ToString(stream.StreamArn))
			}
		}

		return found, out.LastEvaluatedStreamArn
	}

	first, next := listed(nil)
	second, end := listed(next)
	status := described.StreamDescription

	golden.New(t).Assert(t.Name(), map[string]any{
		"status":                 status.StreamStatus,
		"shard closed":           status.Shards[0].SequenceNumberRange.EndingSequenceNumber != nil,
		"records left":           len(last.Records),
		"nothing follows them":   last.NextShardIterator == nil,
		"first page":             first,
		"second page":            second,
		"second page is the end": end == nil,
	})
}

// TestDynamoDBStreams_IteratorRefusals refuses what names no position.
func TestDynamoDBStreams_IteratorRefusals(t *testing.T) {
	client := newDynamoDBStreamsClient(t)
	ctx := t.Context()
	streamArn := createStreamTable(t, "test-streams-refusals", dynamodbtypes.StreamViewTypeKeysOnly)

	described, err := client.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{StreamArn: aws.String(streamArn)})
	if err != nil {
		t.Fatal(err)
	}

	refused := func(typ streamtypes.ShardIteratorType) string {
		_, err := client.GetShardIterator(ctx, &dynamodbstreams.GetShardIteratorInput{
			StreamArn: aws.String(streamArn), ShardId: described.StreamDescription.Shards[0].ShardId,
			ShardIteratorType: typ,
		})

		return apiErrorOf(t, err)["Code"]
	}

	_, err = client.GetRecords(ctx, &dynamodbstreams.GetRecordsInput{ShardIterator: aws.String("not-an-iterator")})

	golden.New(t).Assert(t.Name(), map[string]string{
		"unknown type":                    refused("NEWEST"),
		"AT without a sequence number":    refused(streamtypes.ShardIteratorTypeAtSequenceNumber),
		"a value that is not an iterator": apiErrorOf(t, err)["Code"],
	})
}

// TestDynamoDBStreams_Records records an insert, both ways of changing an item
// and its removal.
func TestDynamoDBStreams_Records(t *testing.T) {
	ddbClient := newDynamoDBClient(t)
	streamsClient := newDynamoDBStreamsClient(t)
	ctx := t.Context()
	tableName := "test-streams-records"
	streamArn := createStreamTable(t, tableName, dynamodbtypes.StreamViewTypeNewAndOldImages)
	key := dynamoDBItem{"pk": dynamoDBString("a")}

	putStreamItem(t, ddbClient, tableName, "a", &dynamodbtypes.AttributeValueMemberM{Value: dynamoDBItem{
		"list": &dynamodbtypes.AttributeValueMemberL{Value: []dynamodbtypes.AttributeValue{dynamoDBNumber("1")}},
	}})
	putStreamItem(t, ddbClient, tableName, "a", dynamoDBString("replaced"))

	if _, err := ddbClient.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(tableName), Key: key,
		UpdateExpression:          aws.String("SET note = :v"),
		ExpressionAttributeValues: dynamoDBItem{":v": dynamoDBString("updated")},
	}); err != nil {
		t.Fatalf("failed to update item: %v", err)
	}

	if _, err := ddbClient.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(tableName), Key: key,
	}); err != nil {
		t.Fatalf("failed to delete item: %v", err)
	}

	iterator := shardIterator(t, streamsClient, streamArn, streamtypes.ShardIteratorTypeTrimHorizon)

	golden.New(t, streamIgnored).Assert(t.Name(), readRecords(t, streamsClient, iterator, 4))
}

// TestDynamoDBStreams_ViewTypes changes an item on streams that keep less than
// both images.
func TestDynamoDBStreams_ViewTypes(t *testing.T) {
	ddbClient := newDynamoDBClient(t)
	streamsClient := newDynamoDBStreamsClient(t)

	for name, view := range map[string]dynamodbtypes.StreamViewType{
		"keys": dynamodbtypes.StreamViewTypeKeysOnly,
		"new":  dynamodbtypes.StreamViewTypeNewImage,
		"old":  dynamodbtypes.StreamViewTypeOldImage,
	} {
		tableName := "test-streams-view-" + name
		streamArn := createStreamTable(t, tableName, view)

		putStreamItem(t, ddbClient, tableName, "a", dynamoDBString("first"))
		putStreamItem(t, ddbClient, tableName, "a", dynamoDBString("second"))

		iterator := shardIterator(t, streamsClient, streamArn, streamtypes.ShardIteratorTypeTrimHorizon)
		records := readRecords(t, streamsClient, iterator, 2).Records

		golden.New(t, streamIgnored).Assert(t.Name()+"_"+name, records[1].Dynamodb)
	}
}

// TestDynamoDBStreams_Iterators starts at the end of a shard, and pages from its
// beginning.
func TestDynamoDBStreams_Iterators(t *testing.T) {
	ddbClient := newDynamoDBClient(t)
	streamsClient := newDynamoDBStreamsClient(t)
	ctx := t.Context()
	tableName := "test-streams-iterators"
	streamArn := createStreamTable(t, tableName, dynamodbtypes.StreamViewTypeKeysOnly)

	putStreamItem(t, ddbClient, tableName, "first", dynamoDBString("x"))
	putStreamItem(t, ddbClient, tableName, "second", dynamoDBString("x"))

	latest := shardIterator(t, streamsClient, streamArn, streamtypes.ShardIteratorTypeLatest)

	putStreamItem(t, ddbClient, tableName, "third", dynamoDBString("x"))

	keys := func(out *dynamodbstreams.GetRecordsOutput) []string {
		found := []string{}

		for _, record := range out.Records {
			if pk, ok := record.Dynamodb.Keys["pk"].(*streamtypes.AttributeValueMemberS); ok {
				found = append(found, pk.Value)
			}
		}

		return found
	}
	result := map[string][]string{"latest": keys(readRecords(t, streamsClient, latest, 1))}
	iterator := shardIterator(t, streamsClient, streamArn, streamtypes.ShardIteratorTypeTrimHorizon)

	for _, page := range []string{"first page", "second page"} {
		out, err := streamsClient.GetRecords(ctx, &dynamodbstreams.GetRecordsInput{
			ShardIterator: iterator, Limit: aws.Int32(1),
		})
		if err != nil {
			t.Fatal(err)
		}

		result[page] = keys(out)
		iterator = out.NextShardIterator
	}

	// A consumer resumes at, or after, a record it has seen.
	all, err := streamsClient.GetRecords(ctx, &dynamodbstreams.GetRecordsInput{
		ShardIterator: shardIterator(t, streamsClient, streamArn, streamtypes.ShardIteratorTypeTrimHorizon),
	})
	if err != nil {
		t.Fatal(err)
	}

	described, err := streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(streamArn),
	})
	if err != nil {
		t.Fatal(err)
	}

	for name, typ := range map[string]streamtypes.ShardIteratorType{
		"at the second":    streamtypes.ShardIteratorTypeAtSequenceNumber,
		"after the second": streamtypes.ShardIteratorTypeAfterSequenceNumber,
	} {
		from, err := streamsClient.GetShardIterator(ctx, &dynamodbstreams.GetShardIteratorInput{
			StreamArn: aws.String(streamArn), ShardId: described.StreamDescription.Shards[0].ShardId,
			ShardIteratorType: typ, SequenceNumber: all.Records[1].Dynamodb.SequenceNumber,
		})
		if err != nil {
			t.Fatal(err)
		}

		result[name] = keys(readRecords(t, streamsClient, from.ShardIterator, 1))
	}

	golden.New(t).Assert(t.Name(), result)
}
