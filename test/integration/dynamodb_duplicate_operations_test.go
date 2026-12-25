//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// numberKeyOf is the key of the item of a table keyed by the number n.
func numberKeyOf(n string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": numberValue(n)}
}

func putNumberKey(t *testing.T, client *dynamodb.Client, table, n, v string) {
	t.Helper()

	item := numberKeyOf(n)
	item["v"] = stringValue(v)

	if _, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{TableName: aws.String(table), Item: item}); err != nil {
		t.Fatal(err)
	}
}

// assertItems records the items of a table that holds at most one.
func assertItems(t *testing.T, client *dynamodb.Client, table string) {
	t.Helper()

	out, err := client.Scan(t.Context(), &dynamodb.ScanInput{TableName: aws.String(table)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_items", out)
}

func TestDynamoDB_TransactWriteItemsOneOperationPerItem(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table, other := "test-transact-repeat", "test-transact-repeat-other"

	createKeyTable(t, client, table, types.ScalarAttributeTypeN, "")
	createKeyTable(t, client, other, types.ScalarAttributeTypeN, "")
	putNumberKey(t, client, table, "1", "before")

	put := types.TransactWriteItem{Put: &types.Put{
		TableName: aws.String(table),
		Item:      map[string]types.AttributeValue{"pk": numberValue("1"), "v": stringValue("put")},
	}}
	update := types.TransactWriteItem{Update: &types.Update{
		TableName:                 aws.String(table),
		Key:                       numberKeyOf("1.0"),
		UpdateExpression:          aws.String("SET v = :v"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":v": stringValue("updated")},
	}}
	failingCheck := types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
		TableName:           aws.String(table),
		Key:                 numberKeyOf("1"),
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	}}
	remove := types.TransactWriteItem{Delete: &types.Delete{TableName: aws.String(table), Key: numberKeyOf("1")}}

	transact := func(items ...types.TransactWriteItem) error {
		_, err := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})

		return err
	}

	golden.New(t).Assert(t.Name()+"_errors", map[string]any{
		"put and update":             apiErrorOf(t, transact(put, update)),
		"delete and put":             apiErrorOf(t, transact(remove, put)),
		"two updates":                apiErrorOf(t, transact(update, update)),
		"update and failing a check": apiErrorOf(t, transact(update, failingCheck)),
	})
	assertItems(t, client, table)

	// The same key in another table is another item.
	err := transact(put, types.TransactWriteItem{Put: &types.Put{TableName: aws.String(other), Item: numberKeyOf("1")}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDynamoDB_BatchRepeatedKeys(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table, other := "test-batch-repeat", "test-batch-repeat-other"

	createKeyTable(t, client, table, types.ScalarAttributeTypeN, "")
	createKeyTable(t, client, other, types.ScalarAttributeTypeN, "")
	putNumberKey(t, client, table, "1", "before")

	put := func(n string) types.WriteRequest {
		return types.WriteRequest{PutRequest: &types.PutRequest{Item: numberKeyOf(n)}}
	}
	remove := types.WriteRequest{DeleteRequest: &types.DeleteRequest{Key: numberKeyOf("1")}}

	write := func(requests ...types.WriteRequest) error {
		_, err := client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
			RequestItems: map[string][]types.WriteRequest{table: requests},
		})

		return err
	}

	_, get := client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{RequestItems: map[string]types.KeysAndAttributes{
		table: {Keys: []map[string]types.AttributeValue{numberKeyOf("1"), numberKeyOf("1.0")}},
	}})

	golden.New(t).Assert(t.Name()+"_errors", map[string]any{
		"two puts":       apiErrorOf(t, write(put("2"), put("2.0"))),
		"delete and put": apiErrorOf(t, write(remove, put("1.0"))),
		"get":            apiErrorOf(t, get),
	})
	assertItems(t, client, table)

	// The same key in another table is another item.
	_, err := client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{RequestItems: map[string][]types.WriteRequest{
		table: {put("3")}, other: {put("3")},
	}})
	if err != nil {
		t.Fatal(err)
	}
}
