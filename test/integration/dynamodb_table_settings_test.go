//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodbstreams"
	streamtypes "github.com/aws/aws-sdk-go-v2/service/dynamodbstreams/types"
	"github.com/sivchari/golden"
)

// createSettingsTable creates a table keyed by the string pk, lifts its
// deletion protection and deletes it after the test, and returns its name.
func createSettingsTable(t *testing.T, client *dynamodb.Client, prefix string) string {
	t.Helper()

	name := uniqueName(prefix)

	if _, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName:            aws.String(name),
		KeySchema:            dynamoDBKeySchema("pk"),
		AttributeDefinitions: dynamoDBStringDefinitions("pk"),
		BillingMode:          types.BillingModePayPerRequest,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = client.UpdateTable(ctx, &dynamodb.UpdateTableInput{TableName: aws.String(name), DeletionProtectionEnabled: aws.Bool(false)})
		_, _ = client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String(name)})
	})

	return name
}

func TestDynamoDB_DeletionProtection(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := aws.String(createSettingsTable(t, client, "test-table-protection"))

	protect := func(enabled bool) {
		if _, err := client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
			TableName: table, DeletionProtectionEnabled: aws.Bool(enabled),
		}); err != nil {
			t.Fatal(err)
		}
	}

	protect(true)

	described, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: table})
	if err != nil {
		t.Fatal(err)
	}

	_, refused := client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: table})
	if refused == nil {
		t.Fatal("a protected table was deleted")
	}

	protect(false)

	if _, err := client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: table}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"protected":              aws.ToBool(described.Table.DeletionProtectionEnabled),
		"delete while protected": apiErrorOf(t, refused),
	})
}

func TestDynamoDB_UpdateTableStream(t *testing.T) {
	client := newDynamoDBClient(t)
	streamsClient := newDynamoDBStreamsClient(t)
	ctx := t.Context()
	name := createSettingsTable(t, client, "test-table-stream")

	update := func(enabled bool, view types.StreamViewType) (*types.TableDescription, error) {
		out, err := client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
			TableName:           aws.String(name),
			StreamSpecification: &types.StreamSpecification{StreamEnabled: aws.Bool(enabled), StreamViewType: view},
		})
		if err != nil {
			return nil, err
		}

		return out.TableDescription, nil
	}

	_, withoutView := update(true, "")

	enabled, err := update(true, types.StreamViewTypeNewImage)
	if err != nil {
		t.Fatal(err)
	}

	if enabled.LatestStreamArn == nil {
		t.Fatal("the table has no stream")
	}

	putStreamItem(t, client, name, "streamed", dynamoDBString("x"))

	iterator := shardIterator(t, streamsClient, *enabled.LatestStreamArn, streamtypes.ShardIteratorTypeTrimHorizon)
	_, enabledTwice := update(true, types.StreamViewTypeNewImage)

	disabled, err := update(false, "")
	if err != nil {
		t.Fatal(err)
	}

	_, disabledTwice := update(false, "")

	putStreamItem(t, client, name, "not streamed", dynamoDBString("x"))

	stream, err := streamsClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{StreamArn: enabled.LatestStreamArn})
	if err != nil {
		t.Fatal(err)
	}

	records, err := streamsClient.GetRecords(ctx, &dynamodbstreams.GetRecordsInput{ShardIterator: iterator})
	if err != nil {
		t.Fatal(err)
	}

	again, err := update(true, types.StreamViewTypeKeysOnly)
	if err != nil {
		t.Fatal(err)
	}

	// refusal is the error with the table's name, new each run, replaced.
	refusal := func(err error) map[string]string {
		got := apiErrorOf(t, err)
		got["Message"] = strings.ReplaceAll(got["Message"], name, "TABLE")

		return got
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"enable without a view type": refusal(withoutView),
		"enable twice":               refusal(enabledTwice),
		"disable twice":              refusal(disabledTwice),
		"disabled table has spec":    disabled.StreamSpecification != nil,
		"disabled table keeps ARN":   aws.ToString(disabled.LatestStreamArn) == *enabled.LatestStreamArn,
		"disabled stream status":     stream.StreamDescription.StreamStatus,
		"records of the stream":      len(records.Records),
		"enabled again has new ARN":  aws.ToString(again.LatestStreamArn) != *enabled.LatestStreamArn,
	})
}

func TestDynamoDB_CreateTableKeyDefinitions(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	refusals := map[string]any{}

	for name, input := range map[string]*dynamodb.CreateTableInput{
		"key without a definition": {KeySchema: dynamoDBKeySchema("pk"), AttributeDefinitions: dynamoDBStringDefinitions("other")},
		"definition of no key":     {KeySchema: dynamoDBKeySchema("pk"), AttributeDefinitions: dynamoDBStringDefinitions("pk", "other")},
		"sort key alone": {
			KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeRange}},
			AttributeDefinitions: dynamoDBStringDefinitions("pk"),
		},
	} {
		input.TableName = aws.String(uniqueName("test-table-keys"))
		input.BillingMode = types.BillingModePayPerRequest

		_, err := client.CreateTable(ctx, input)
		if err == nil {
			_, _ = client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: input.TableName})
		}

		refusals[name] = apiErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), refusals)
}

func TestDynamoDB_TagsOfMissingTable(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	arn := aws.String("arn:aws:dynamodb:us-east-1:000000000000:table/test-no-such-table")

	_, tag := client.TagResource(ctx, &dynamodb.TagResourceInput{
		ResourceArn: arn, Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	})
	_, untag := client.UntagResource(ctx, &dynamodb.UntagResourceInput{ResourceArn: arn, TagKeys: []string{"env"}})
	_, list := client.ListTagsOfResource(ctx, &dynamodb.ListTagsOfResourceInput{ResourceArn: arn})

	golden.New(t).Assert(t.Name(), map[string]any{
		"tag":   apiErrorOf(t, tag),
		"untag": apiErrorOf(t, untag),
		"list":  apiErrorOf(t, list),
	})
}

func TestDynamoDB_UpdateTimeToLiveRefusals(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := createSettingsTable(t, client, "test-table-ttl-refusals")

	update := func(tableName, attribute string, enabled bool) error {
		_, err := client.UpdateTimeToLive(ctx, &dynamodb.UpdateTimeToLiveInput{
			TableName: aws.String(tableName),
			TimeToLiveSpecification: &types.TimeToLiveSpecification{
				AttributeName: aws.String(attribute), Enabled: aws.Bool(enabled),
			},
		})

		return err
	}

	missing := update("test-no-such-table", "ttl", true)
	unnamed := update(table, "", true)
	disabledFirst := update(table, "ttl", false)

	if err := update(table, "ttl", true); err != nil {
		t.Fatal(err)
	}

	enabledTwice := update(table, "ttl", true)
	other := update(table, "other", false)

	if err := update(table, "ttl", false); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"missing table":           apiErrorOf(t, missing),
		"no attribute name":       apiErrorOf(t, unnamed),
		"disable while off":       apiErrorOf(t, disabledFirst),
		"enable twice":            apiErrorOf(t, enabledTwice),
		"disable by another name": apiErrorOf(t, other),
	})
}
