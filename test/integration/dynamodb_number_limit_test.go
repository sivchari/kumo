//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func TestDynamoDB_ArithmeticBeyondNumberLimits(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-number-limits"
	table := aws.String(tableName)

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   table,
		BillingMode: types.BillingModePayPerRequest,
		KeySchema:   []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: table})
	})

	number := func(n string) types.AttributeValue { return &types.AttributeValueMemberN{Value: n} }
	key := map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "a"}}

	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: table,
		Item: map[string]types.AttributeValue{
			"pk":      key["pk"],
			"wide":    number("1E+125"),
			"largest": number("9.9999999999999999999999999999999999999E+125"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	update := func(expr, value string) map[string]string {
		_, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
			TableName: table, Key: key,
			UpdateExpression:          aws.String(expr),
			ExpressionAttributeValues: map[string]types.AttributeValue{":v": number(value)},
		})

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("UpdateItem(%s, %s) error = %v, want an API error", expr, value, err)
		}

		return map[string]string{"Code": apiErr.ErrorCode(), "Message": apiErr.ErrorMessage()}
	}

	errorsByUpdate := map[string]any{
		"add":      update("ADD wide :v", "1"),
		"set":      update("SET wide = wide + :v", "1"),
		"overflow": update("ADD largest :v", "9E+125"),
	}

	get, err := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: table, Key: key})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_errors", errorsByUpdate)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_item", get)
}
