//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

func dynamoDBList(values ...types.AttributeValue) types.AttributeValue {
	return &types.AttributeValueMemberL{Value: values}
}

// TestDynamoDB_AttributeUpdatesAddEmptyList covers ADD of an empty list, which
// DynamoDB accepts and which changes nothing.
func TestDynamoDB_AttributeUpdatesAddEmptyList(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}

	add := func(label, sortKey, name string, value types.AttributeValue) {
		out, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
			TableName: aws.String(table), Key: legacyKey(sortKey), ReturnValues: types.ReturnValueAllNew,
			AttributeUpdates: map[string]types.AttributeValueUpdate{name: {Action: "ADD", Value: value}},
		})
		result[label] = dynamoDBOutcome(t, err)

		if err == nil {
			result[label+" item"] = itemText(out.Attributes)
		}
	}

	add("to a string", "b", "s", dynamoDBList())
	add("to a missing attribute", "b", "added", dynamoDBList())
	add("a list that is not empty", "b", "l", dynamoDBList(dynamoDBString("x")))

	golden.New(t).Assert(t.Name(), result)
}
