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

func legacyCondition(operator types.ComparisonOperator, values ...types.AttributeValue) types.Condition {
	return types.Condition{ComparisonOperator: operator, AttributeValueList: values}
}

// sortKeysText writes the sort keys of the items.
func sortKeysText(items []map[string]types.AttributeValue) string {
	found := []string{"found"}

	for _, item := range items {
		if value, ok := item["sk"].(*types.AttributeValueMemberS); ok {
			found = append(found, value.Value)
		}
	}

	return strings.Join(found, " ")
}

func TestDynamoDB_LegacyKeyConditionRefusals(t *testing.T) {
	client, table := newExpressionTable(t, types.ScalarAttributeTypeS)

	for _, sortKey := range []string{"a", "b"} {
		_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
			TableName: aws.String(table),
			Item:      map[string]types.AttributeValue{"pk": dynamoDBString("p"), "sk": dynamoDBString(sortKey)},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	a, b, one := dynamoDBString("a"), dynamoDBString("b"), dynamoDBNumber("1")
	partition := legacyCondition("EQ", dynamoDBString("p"))
	result := map[string]string{}

	for label, sortKey := range map[string]types.Condition{
		"BETWEEN":               legacyCondition("BETWEEN", a, b),
		"BEGINS_WITH":           legacyCondition("BEGINS_WITH", a),
		"NE":                    legacyCondition("NE", a),
		"IN":                    legacyCondition("IN", a),
		"CONTAINS":              legacyCondition("CONTAINS", a),
		"NOT_CONTAINS":          legacyCondition("NOT_CONTAINS", a),
		"NULL":                  legacyCondition("NULL"),
		"NOT_NULL":              legacyCondition("NOT_NULL"),
		"unknown operator":      legacyCondition("BOGUS", a),
		"EQ without a value":    legacyCondition("EQ"),
		"EQ with two values":    legacyCondition("EQ", a, b),
		"BETWEEN with one":      legacyCondition("BETWEEN", a),
		"BEGINS_WITH without":   legacyCondition("BEGINS_WITH"),
		"BEGINS_WITH number":    legacyCondition("BEGINS_WITH", one),
		"BETWEEN reversed":      legacyCondition("BETWEEN", b, a),
		"BETWEEN of two types":  legacyCondition("BETWEEN", a, one),
		"GT a set of strings":   legacyCondition("GT", dynamoDBStringSet("a")),
		"LT of another type ok": legacyCondition("LT", one),
	} {
		out, err := client.Query(t.Context(), &dynamodb.QueryInput{
			TableName:     aws.String(table),
			KeyConditions: map[string]types.Condition{"pk": partition, "sk": sortKey},
		})
		if err != nil {
			result[label] = dynamoDBOutcome(t, err)

			continue
		}

		result[label] = sortKeysText(out.Items)
	}

	_, err := client.Query(t.Context(), &dynamodb.QueryInput{
		TableName:     aws.String(table),
		KeyConditions: map[string]types.Condition{"pk": legacyCondition("EQ")},
	})
	result["partition key without a value"] = dynamoDBOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}
