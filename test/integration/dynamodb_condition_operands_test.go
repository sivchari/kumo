//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// TestDynamoDB_ConditionOperands covers the operands of a condition: a value
// as the first operand of a function, and an operand in parentheses.
func TestDynamoDB_ConditionOperands(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)
	key := map[string]types.AttributeValue{"pk": dynamoDBString("p"), "sk": dynamoDBString("s")}

	_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(table),
		Item: map[string]types.AttributeValue{
			"pk": key["pk"], "sk": key["sk"], "cat": dynamoDBString("apple pie"), "id": dynamoDBString("b"),
			"price": &types.AttributeValueMemberN{Value: "5"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	values := map[string]types.AttributeValue{
		":v": dynamoDBString("x"), ":w": dynamoDBString("y"), ":full": dynamoDBString("apple pie"),
		":part": dynamoDBString("apple"), ":type": dynamoDBString("S"),
		":two": &types.AttributeValueMemberN{Value: "2"}, ":five": &types.AttributeValueMemberN{Value: "5"},
		":flag": &types.AttributeValueMemberBOOL{Value: true}, ":null": &types.AttributeValueMemberNULL{Value: true},
		":list": &types.AttributeValueMemberL{Value: []types.AttributeValue{dynamoDBString("a"), dynamoDBString("b")}},
	}
	expressions := []string{
		// A value as the first operand.
		"contains(:v, :v)",
		"contains(:v, :w)",
		"contains(:list, id)",
		"contains(:list, cat)",
		"contains(:list, missing)",
		"begins_with(:full, :part)",
		"begins_with(cat, :part)",
		"attribute_type(:v, :type)",
		"size(:v) < price",
		"size(:list) = :two",
		"price > size(:full)",
		"cat = size(:v)",
		"size(:two) = :two",
		"size(:flag) = :two",
		"size(:null) = :two",
		"size(size(cat)) = :two",
		"begins_with(:five, cat)",
		"begins_with(cat, :five)",
		"attribute_exists(:v)",
		"attribute_not_exists(:v)",
		// Parentheses around an operand.
		"(cat) = :full",
		":full = (cat)",
		"cat = (:full)",
		"(cat) = (:full) AND (price) = :five",
		"((cat) = :full)",
		"NOT (cat) = :v",
		"attribute_exists((cat))",
		"contains((cat), (:part))",
		"price IN ((:five))",
		"(price) BETWEEN (:two) AND (:five)",
		"(size(cat)) > :five",
		"((cat)) = :full",
		"cat = ((:full))",
		"((cat))",
		"(cat) = :full)",
		// A function that is a condition of its own used as an operand.
		"attribute_exists(cat) = :v",
		"(attribute_exists(cat)) = :v",
		"contains(cat, :v) IN (:v)",
		"begins_with(cat, :v) BETWEEN :v AND :w",
	}

	result := map[string]string{}

	for _, expression := range expressions {
		used := map[string]types.AttributeValue{}

		for name, value := range values {
			if strings.Contains(expression, name) {
				used[name] = value
			}
		}

		if len(used) == 0 {
			used = nil
		}

		// An update without changes only evaluates the condition.
		_, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
			TableName: aws.String(table), Key: key,
			ConditionExpression: aws.String(expression), ExpressionAttributeValues: used,
		})
		result[expression] = dynamoDBOutcome(t, err)
	}

	golden.New(t).Assert(t.Name(), result)
}
