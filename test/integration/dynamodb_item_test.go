//go:build integration

package integration

import (
	"fmt"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// TestDynamoDB_ItemLifecycle writes, reads, changes and deletes an item holding
// every datatype, asking for the old item with each write.
func TestDynamoDB_ItemLifecycle(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := uniqueName("test-item-lifecycle")

	createSimpleStringKeyTable(t, client, table)

	key := dynamoDBItem{"pk": dynamoDBString("a")}
	item := dynamoDBItem{
		"pk": dynamoDBString("a"),
		"s":  dynamoDBString(""),
		"n":  dynamoDBNumber("1.5"),
		"b":  dynamoDBBinary(0, 255),
		"t":  &types.AttributeValueMemberBOOL{Value: false},
		"z":  &types.AttributeValueMemberNULL{Value: true},
		"ss": dynamoDBStringSet("x"),
		"ns": dynamoDBNumberSet("2"),
		"bs": &types.AttributeValueMemberBS{Value: [][]byte{{1}}},
		"l":  &types.AttributeValueMemberL{Value: []types.AttributeValue{}},
		"m": &types.AttributeValueMemberM{Value: dynamoDBItem{
			"inner": &types.AttributeValueMemberM{Value: dynamoDBItem{}},
		}},
	}
	opts := golden.WithIgnoreFields("ResultMetadata")

	put, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: item, ReturnValues: types.ReturnValueAllOld,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_put_new", put)

	got, err := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(table), Key: key})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_get", got)

	quiet, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: dynamoDBItem{"pk": dynamoDBString("a"), "v": dynamoDBNumber("1")},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_put_without_return_values", quiet)

	replaced, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: dynamoDBItem{"pk": dynamoDBString("a"), "v": dynamoDBNumber("1")},
		ReturnValues: types.ReturnValueAllOld,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_put_replacing", replaced)

	updated, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(table), Key: key, ReturnValues: types.ReturnValueAllOld,
		UpdateExpression: aws.String("SET v = :v"), ExpressionAttributeValues: dynamoDBItem{":v": dynamoDBNumber("2")},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_update", updated)

	deleted, err := client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(table), Key: key, ReturnValues: types.ReturnValueAllOld,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_delete", deleted)

	gone, err := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(table), Key: key})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_get_deleted", gone)
}

// sortKeys lists the "sk" of items.
func sortKeys(items []map[string]types.AttributeValue) []string {
	keys := []string{}

	for _, item := range items {
		if value, ok := item["sk"].(*types.AttributeValueMemberS); ok {
			keys = append(keys, value.Value)
		}
	}

	return keys
}

// TestDynamoDB_Paging pages through a partition: Limit bounds the items read,
// not those that pass the filter, a page resumes after a start key whose item
// is gone, and the segments of a parallel scan share out the items.
func TestDynamoDB_Paging(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)
	ctx := t.Context()

	for i := range 6 {
		putDynamoDBItems(t, client, table, dynamoDBItem{
			"pk": dynamoDBString("p"), "sk": dynamoDBString(fmt.Sprint(i)), "odd": dynamoDBNumber(fmt.Sprint(i % 2)),
		})
	}

	result := map[string]any{}
	query := &dynamodb.QueryInput{
		TableName: aws.String(table), Limit: aws.Int32(2),
		KeyConditionExpression:    aws.String("pk = :p"),
		FilterExpression:          aws.String("odd = :one"),
		ExpressionAttributeValues: dynamoDBItem{":p": dynamoDBString("p"), ":one": dynamoDBNumber("1")},
	}

	first, err := client.Query(ctx, query)
	if err != nil {
		t.Fatal(err)
	}

	result["first page"] = []any{
		sortKeys(first.Items), first.ScannedCount, sortKeys([]map[string]types.AttributeValue{first.LastEvaluatedKey}),
	}

	if _, err := client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(table), Key: first.LastEvaluatedKey,
	}); err != nil {
		t.Fatal(err)
	}

	query.ExclusiveStartKey = first.LastEvaluatedKey

	second, err := client.Query(ctx, query)
	if err != nil {
		t.Fatal(err)
	}

	result["second page"] = []any{sortKeys(second.Items), second.ScannedCount}

	scanned := []string{}
	segments := 0

	for segment := range int32(3) {
		out, err := client.Scan(ctx, &dynamodb.ScanInput{
			TableName: aws.String(table), Segment: aws.Int32(segment), TotalSegments: aws.Int32(3),
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Items) > 0 {
			segments++
		}

		scanned = append(scanned, sortKeys(out.Items)...)
	}

	slices.Sort(scanned)
	result["segments together"] = scanned
	result["more than one segment holds items"] = segments > 1

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), result)
}

// TestDynamoDB_ProjectionExpression reads an item through every operation that
// takes a projection, naming an attribute with a placeholder.
func TestDynamoDB_ProjectionExpression(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := uniqueName("test-projection")

	createSimpleStringKeyTable(t, client, table)
	putDynamoDBItems(t, client, table, dynamoDBItem{
		"pk": dynamoDBString("a"), "name": dynamoDBString("kumo"), "rest": dynamoDBString("left out"),
	})

	name := aws.String(table)
	key := dynamoDBItem{"pk": dynamoDBString("a")}
	projection := aws.String("#n")
	names := map[string]string{"#n": "name"}

	get, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: name, Key: key, ProjectionExpression: projection, ExpressionAttributeNames: names,
	})
	if err != nil {
		t.Fatal(err)
	}

	query, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName: name, ProjectionExpression: projection, ExpressionAttributeNames: names,
		KeyConditionExpression: aws.String("pk = :p"), ExpressionAttributeValues: dynamoDBItem{":p": dynamoDBString("a")},
	})
	if err != nil {
		t.Fatal(err)
	}

	scan, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName: name, ProjectionExpression: projection, ExpressionAttributeNames: names,
	})
	if err != nil {
		t.Fatal(err)
	}

	batch, err := client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{RequestItems: map[string]types.KeysAndAttributes{
		table: {Keys: []map[string]types.AttributeValue{key}, ProjectionExpression: projection, ExpressionAttributeNames: names},
	}})
	if err != nil {
		t.Fatal(err)
	}

	transaction, err := client.TransactGetItems(ctx, &dynamodb.TransactGetItemsInput{TransactItems: []types.TransactGetItem{
		{Get: &types.Get{TableName: name, Key: key, ProjectionExpression: projection, ExpressionAttributeNames: names}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"GetItem":          get.Item,
		"Query":            query.Items,
		"Scan":             scan.Items,
		"BatchGetItem":     batch.Responses[table],
		"TransactGetItems": transaction.Responses,
	})
}

// TestDynamoDB_RequestLimits covers the number of actions, writes and keys one
// request takes.
func TestDynamoDB_RequestLimits(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	table := uniqueName("test-limits")

	createSimpleStringKeyTable(t, client, table)

	var (
		actions []types.TransactWriteItem
		gets    []types.TransactGetItem
		writes  []types.WriteRequest
		keys    []map[string]types.AttributeValue
	)

	for i := range 101 {
		key := dynamoDBItem{"pk": dynamoDBString(fmt.Sprint(i))}

		actions = append(actions, types.TransactWriteItem{Put: &types.Put{TableName: aws.String(table), Item: key}})
		gets = append(gets, types.TransactGetItem{Get: &types.Get{TableName: aws.String(table), Key: key}})
		writes = append(writes, types.WriteRequest{PutRequest: &types.PutRequest{Item: key}})
		keys = append(keys, key)
	}

	_, transactWrite := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: actions})
	_, transactGet := client.TransactGetItems(ctx, &dynamodb.TransactGetItemsInput{TransactItems: gets})
	_, batchWrite := client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
		RequestItems: map[string][]types.WriteRequest{table: writes[:26]},
	})
	_, batchGet := client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{
		RequestItems: map[string]types.KeysAndAttributes{table: {Keys: keys}},
	})

	golden.New(t).Assert(t.Name(), map[string]string{
		"101 actions of TransactWriteItems": dynamoDBOutcome(t, transactWrite),
		"101 gets of TransactGetItems":      dynamoDBOutcome(t, transactGet),
		"26 writes of BatchWriteItem":       dynamoDBOutcome(t, batchWrite),
		"101 keys of BatchGetItem":          dynamoDBOutcome(t, batchGet),
	})
}
