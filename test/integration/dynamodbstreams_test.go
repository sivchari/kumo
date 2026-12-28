//go:build integration

package integration

import (
	"context"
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
		"StartingSequenceNumber",
	)).Assert(t.Name(), describeOutput)

	_, err = streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
		StreamArn: aws.String(streamArn + "-missing"),
	})

	golden.New(t).Assert(t.Name()+"_missing", apiErrorOf(t, err)["Code"])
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

	golden.New(t).Assert(t.Name(), result)
}
