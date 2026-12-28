//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// TestDynamoDB_AttributeUpdatesDeleteOnMissingItem covers a legacy update that
// only deletes, which creates no item.
func TestDynamoDB_AttributeUpdatesDeleteOnMissingItem(t *testing.T) {
	client, table := newLegacyItems(t)
	result := map[string]string{}
	remove := types.AttributeValueUpdate{Action: "DELETE"}
	fromSet := types.AttributeValueUpdate{Action: "DELETE", Value: dynamoDBStringSet("x")}

	update := func(label, sortKey string, input *dynamodb.UpdateItemInput) {
		input.TableName, input.Key, input.ReturnValues = aws.String(table), legacyKey(sortKey), types.ReturnValueAllNew

		out, err := client.UpdateItem(t.Context(), input)
		result[label] = dynamoDBOutcome(t, err)

		if err == nil {
			result[label+" returned"] = itemText(out.Attributes)
		}

		stored, err := client.GetItem(t.Context(), &dynamodb.GetItemInput{TableName: aws.String(table), Key: legacyKey(sortKey)})
		if err != nil {
			t.Fatal(err)
		}

		result[label+" stored"] = itemText(stored.Item)
	}

	update("DELETE only", "d", &dynamodb.UpdateItemInput{
		AttributeUpdates: map[string]types.AttributeValueUpdate{"a": remove, "ss": fromSet},
	})
	update("DELETE only with a false Expected", "e", &dynamodb.UpdateItemInput{
		AttributeUpdates: map[string]types.AttributeValueUpdate{"a": remove},
		Expected:         map[string]types.ExpectedAttributeValue{"a": expectValue(dynamoDBString("x"))},
	})
	update("ADD of an empty list only", "h", &dynamodb.UpdateItemInput{
		AttributeUpdates: map[string]types.AttributeValueUpdate{"a": {Action: "ADD", Value: dynamoDBList()}},
	})
	update("DELETE and PUT", "f", &dynamodb.UpdateItemInput{
		AttributeUpdates: map[string]types.AttributeValueUpdate{"a": remove, "s": {Value: dynamoDBString("v")}},
	})
	// An atomic counter creates its item.
	update("ADD of a number", "i", &dynamodb.UpdateItemInput{
		AttributeUpdates: map[string]types.AttributeValueUpdate{"count": {Action: "ADD", Value: dynamoDBNumber("1")}},
	})
	update("REMOVE in an UpdateExpression", "g", &dynamodb.UpdateItemInput{UpdateExpression: aws.String("REMOVE a")})

	golden.New(t).Assert(t.Name(), result)
}
