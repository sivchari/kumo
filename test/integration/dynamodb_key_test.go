//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// createKeyTable creates a table keyed by "pk" of hashType and, unless
// rangeType is empty, "sk" of rangeType, and deletes it after the test.
func createKeyTable(t *testing.T, client *dynamodb.Client, name string, hashType, rangeType types.ScalarAttributeType) {
	t.Helper()

	input := &dynamodb.CreateTableInput{
		TableName:            aws.String(name),
		BillingMode:          types.BillingModePayPerRequest,
		KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
		AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: hashType}},
	}

	if rangeType != "" {
		input.KeySchema = append(input.KeySchema,
			types.KeySchemaElement{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange})
		input.AttributeDefinitions = append(input.AttributeDefinitions,
			types.AttributeDefinition{AttributeName: aws.String("sk"), AttributeType: rangeType})
	}

	if _, err := client.CreateTable(t.Context(), input); err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
	})
}

func stringValue(s string) types.AttributeValue {
	return &types.AttributeValueMemberS{Value: s}
}

func numberValue(n string) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: n}
}

func TestDynamoDB_NumberKeysCompareByValue(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-key-number"

	createKeyTable(t, client, tableName, types.ScalarAttributeTypeN, "")

	// The second put writes the same item, spelled another way.
	for _, item := range []map[string]types.AttributeValue{
		{"pk": numberValue("1"), "v": stringValue("first")},
		{"pk": numberValue("1.0"), "v": stringValue("second"), "price": numberValue("007.50")},
		{"pk": numberValue("-0.50"), "set": &types.AttributeValueMemberNS{Value: []string{"1E+2", "2.000"}}},
	} {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(tableName), Item: item}); err != nil {
			t.Fatal(err)
		}
	}

	get, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key:       map[string]types.AttributeValue{"pk": numberValue("10e-1")},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", get)

	scan, err := client.Scan(ctx, &dynamodb.ScanInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_scan", scan)
}

// apiErrorOf returns the code and message of an AWS API error.
func apiErrorOf(t *testing.T, err error) map[string]string {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return map[string]string{"Code": "", "Message": fmt.Sprint(err)}
	}

	return map[string]string{"Code": apiErr.ErrorCode(), "Message": apiErr.ErrorMessage()}
}

func TestDynamoDB_RepeatedNumberInSet(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-key-number-set"

	createKeyTable(t, client, tableName, types.ScalarAttributeTypeS, "")

	repeated := &types.AttributeValueMemberNS{Value: []string{"1", "1.0"}}
	table := aws.String(tableName)

	_, put := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: table,
		Item:      map[string]types.AttributeValue{"pk": stringValue("a"), "set": repeated},
	})
	_, update := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 table,
		Key:                       map[string]types.AttributeValue{"pk": stringValue("a")},
		UpdateExpression:          aws.String("ADD #s :s"),
		ExpressionAttributeNames:  map[string]string{"#s": "set"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":s": repeated},
	})

	golden.New(t).Assert(t.Name(), map[string]any{"put": apiErrorOf(t, put), "update": apiErrorOf(t, update)})
}

func TestDynamoDB_EmptyKeyValues(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-key-empty"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   aws.String(tableName),
		BillingMode: types.BillingModePayPerRequest,
		KeySchema:   []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("g"), AttributeType: types.ScalarAttributeTypeB},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName:  aws.String("by-g"),
			KeySchema:  []types.KeySchemaElement{{AttributeName: aws.String("g"), KeyType: types.KeyTypeHash}},
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(tableName)})
	})

	emptyKey := map[string]types.AttributeValue{"pk": stringValue("")}
	key := map[string]types.AttributeValue{"pk": stringValue("a")}
	emptyIndexKey := map[string]types.AttributeValue{
		"pk": stringValue("a"),
		"g":  &types.AttributeValueMemberB{Value: []byte{}},
	}
	setIndexKey := map[string]types.AttributeValue{":g": &types.AttributeValueMemberB{Value: []byte{}}}
	table := aws.String(tableName)

	_, putKey := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: table, Item: emptyKey})
	_, putIndexKey := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: table, Item: emptyIndexKey})
	_, getKey := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: table, Key: emptyKey})
	_, updateKey := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: table, Key: emptyKey})
	_, updateIndexKey := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: table, Key: key,
		UpdateExpression: aws.String("SET g = :g"), ExpressionAttributeValues: setIndexKey,
	})
	_, batchWrite := client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
		RequestItems: map[string][]types.WriteRequest{tableName: {
			{PutRequest: &types.PutRequest{Item: key}},
			{PutRequest: &types.PutRequest{Item: emptyKey}},
		}},
	})
	_, transactPut := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{{Put: &types.Put{TableName: table, Item: emptyKey}}},
	})
	_, transactUpdate := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{{Update: &types.Update{
			TableName: table, Key: key,
			UpdateExpression: aws.String("SET g = :g"), ExpressionAttributeValues: setIndexKey,
		}}},
	})

	for name, err := range map[string]error{
		"put_key":          putKey,
		"put_index_key":    putIndexKey,
		"get_key":          getKey,
		"update_key":       updateKey,
		"update_index_key": updateIndexKey,
		"batch_write":      batchWrite,
		"transact_put":     transactPut,
		"transact_update":  transactUpdate,
	} {
		golden.New(t).Assert(t.Name()+"_"+name, apiErrorOf(t, err))
	}

	scan, err := client.Scan(ctx, &dynamodb.ScanInput{TableName: table})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_scan", scan)
}

func TestDynamoDB_KeySeparatorInStringKeys(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-key-separator"

	createKeyTable(t, client, tableName, types.ScalarAttributeTypeS, types.ScalarAttributeTypeS)

	// Two primary keys that read the same once their parts are joined.
	for _, key := range [][2]string{{"a|S:b", "c"}, {"a", "b|S:c"}} {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item:      map[string]types.AttributeValue{"pk": stringValue(key[0]), "sk": stringValue(key[1])},
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.Scan(ctx, &dynamodb.ScanInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}
