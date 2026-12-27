//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// TestDynamoDB_EmptyLegacyParameters covers an empty legacy map beside an
// expression.
func TestDynamoDB_EmptyLegacyParameters(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}
	exists := aws.String("attribute_exists(pk)")
	empty := map[string]types.ExpectedAttributeValue{}

	_, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName: aws.String(table), Key: legacyKey("a"),
		AttributeUpdates: map[string]types.AttributeValueUpdate{}, UpdateExpression: aws.String("REMOVE gone"),
	})
	result["AttributeUpdates beside UpdateExpression"] = dynamoDBOutcome(t, err)

	_, err = client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
		TableName: aws.String(table), Key: legacyKey("a"), Expected: empty, ConditionExpression: exists,
	})
	result["UpdateItem Expected beside ConditionExpression"] = dynamoDBOutcome(t, err)

	_, err = client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(table), Item: legacyKey("d"), Expected: empty,
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	result["PutItem Expected beside ConditionExpression"] = dynamoDBOutcome(t, err)

	_, err = client.DeleteItem(t.Context(), &dynamodb.DeleteItemInput{
		TableName: aws.String(table), Key: legacyKey("d"), Expected: empty, ConditionExpression: exists,
	})
	result["DeleteItem Expected beside ConditionExpression"] = dynamoDBOutcome(t, err)

	// DynamoDB counts an empty filter or KeyConditions as given.
	expression := aws.String("pk = :p")
	values := map[string]types.AttributeValue{":p": dynamoDBString("p")}

	_, err = client.Query(t.Context(), &dynamodb.QueryInput{
		TableName: aws.String(table), KeyConditions: map[string]types.Condition{},
		KeyConditionExpression: expression, ExpressionAttributeValues: values,
	})
	result["KeyConditions beside KeyConditionExpression"] = dynamoDBOutcome(t, err)

	_, err = client.Query(t.Context(), &dynamodb.QueryInput{
		TableName: aws.String(table), QueryFilter: map[string]types.Condition{},
		KeyConditionExpression: expression, ExpressionAttributeValues: values,
	})
	result["QueryFilter beside KeyConditionExpression"] = dynamoDBOutcome(t, err)

	_, err = client.Scan(t.Context(), &dynamodb.ScanInput{
		TableName: aws.String(table), ScanFilter: map[string]types.Condition{},
		FilterExpression: aws.String("attribute_exists(pk)"),
	})
	result["ScanFilter beside FilterExpression"] = dynamoDBOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}
