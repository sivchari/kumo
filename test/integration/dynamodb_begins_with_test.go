//go:build integration

package integration

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// newExpressionTable creates a table with the string partition key pk and the
// sort key sk of the given type.
func newExpressionTable(t *testing.T, sortKey types.ScalarAttributeType) (*dynamodb.Client, string) {
	t.Helper()

	client := newDynamoDBClient(t)
	table := uniqueName("test-expression")

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName: aws.String(table),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("sk"), AttributeType: sortKey},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})

	return client, table
}

// dynamoDBOutcome returns "ok", or the error a client sees.
func dynamoDBOutcome(t *testing.T, err error) string {
	t.Helper()

	var apiErr smithy.APIError

	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &apiErr):
		return apiErr.ErrorCode() + ": " + apiErr.ErrorMessage()
	default:
		t.Fatal(err)

		return ""
	}
}

func dynamoDBString(value string) types.AttributeValue {
	return &types.AttributeValueMemberS{Value: value}
}

func dynamoDBBinary(value ...byte) types.AttributeValue {
	return &types.AttributeValueMemberB{Value: value}
}

// binaryValues returns the named binary attribute of the items in hex.
func binaryValues(items []map[string]types.AttributeValue, name string) []string {
	values := []string{}

	for _, item := range items {
		if value, ok := item[name].(*types.AttributeValueMemberB); ok {
			values = append(values, hex.EncodeToString(value.Value))
		}
	}

	return values
}

func TestDynamoDB_BeginsWithBinary(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeB)

	for _, key := range [][]byte{{0x01, 0x02}, {0x01, 0x03}, {0x02}} {
		_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
			TableName: aws.String(table),
			Item: map[string]types.AttributeValue{
				"pk": dynamoDBString("p"), "sk": dynamoDBBinary(key...), "data": dynamoDBBinary(key...),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	query, err := client.Query(t.Context(), &dynamodb.QueryInput{
		TableName:              aws.String(table),
		KeyConditionExpression: aws.String("pk = :p AND begins_with(sk, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":p": dynamoDBString("p"), ":prefix": dynamoDBBinary(0x01),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	scan, err := client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName:                 aws.String(table),
		FilterExpression:          aws.String("begins_with(data, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":prefix": dynamoDBBinary(0x02)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The prefix is of another type than the attribute, which is no error.
	mismatch, err := client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName:                 aws.String(table),
		FilterExpression:          aws.String("begins_with(data, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":prefix": dynamoDBString("x")},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, number := client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName:                 aws.String(table),
		FilterExpression:          aws.String("begins_with(data, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":prefix": &types.AttributeValueMemberN{Value: "1"}},
	})

	_, size := client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName:        aws.String(table),
		FilterExpression: aws.String("begins_with(data, size(data))"),
	})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"size as prefix":   {dynamoDBOutcome(t, size)},
		"query":            binaryValues(query.Items, "sk"),
		"filter":           binaryValues(scan.Items, "data"),
		"string prefix":    binaryValues(mismatch.Items, "data"),
		"number as prefix": {dynamoDBOutcome(t, number)},
	})
}
