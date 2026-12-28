//go:build integration

package integration

import (
	"context"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/sivchari/golden"
)

// attributeText writes a value as its type and content, with sets sorted.
func attributeText(value types.AttributeValue) string {
	switch v := value.(type) {
	case *types.AttributeValueMemberS:
		return "S " + v.Value
	case *types.AttributeValueMemberN:
		return "N " + v.Value
	case *types.AttributeValueMemberB:
		return "B " + hex.EncodeToString(v.Value)
	case *types.AttributeValueMemberBOOL:
		return "BOOL " + strconv.FormatBool(v.Value)
	case *types.AttributeValueMemberSS:
		return "SS " + strings.Join(slices.Sorted(slices.Values(v.Value)), ",")
	case *types.AttributeValueMemberNS:
		return "NS " + strings.Join(slices.Sorted(slices.Values(v.Value)), ",")
	case *types.AttributeValueMemberBS:
		members := make([]string, 0, len(v.Value))
		for _, member := range v.Value {
			members = append(members, hex.EncodeToString(member))
		}

		slices.Sort(members)

		return "BS " + strings.Join(members, ",")
	default:
		return "another type"
	}
}

// itemText writes the attributes of an item as "name=value", sorted by name.
func itemText(item map[string]types.AttributeValue) string {
	attributes := make([]string, 0, len(item))
	for name, value := range item {
		attributes = append(attributes, name+"="+attributeText(value))
	}

	slices.Sort(attributes)

	return strings.Join(attributes, "; ")
}

func dynamoDBNumber(value string) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: value}
}

func dynamoDBStringSet(values ...string) types.AttributeValue {
	return &types.AttributeValueMemberSS{Value: values}
}

func dynamoDBNumberSet(values ...string) types.AttributeValue {
	return &types.AttributeValueMemberNS{Value: values}
}

func dynamoDBBinarySet(values ...[]byte) types.AttributeValue {
	return &types.AttributeValueMemberBS{Value: values}
}

func TestDynamoDB_AttributeUpdates(t *testing.T) {
	client := newDynamoDBClient(t)
	table := uniqueName("test-attribute-updates")

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName:            aws.String(table),
		KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
		AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS}},
		BillingMode:          types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})

	key := map[string]types.AttributeValue{"pk": dynamoDBString("p")}

	_, err = client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(table),
		Item: map[string]types.AttributeValue{
			"pk": dynamoDBString("p"), "ss": dynamoDBStringSet("a", "b", "c"), "ns": dynamoDBNumberSet("1", "2", "3"),
			"bs": dynamoDBBinarySet([]byte{1}, []byte{2}, []byte{4}), "n": dynamoDBNumber("5"), "s": dynamoDBString("v"),
			"gone": dynamoDBString("x"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	result := map[string]string{}

	update := func(label string, updates map[string]types.AttributeValueUpdate) {
		out, err := client.UpdateItem(t.Context(), &dynamodb.UpdateItemInput{
			TableName: aws.String(table), Key: key, AttributeUpdates: updates, ReturnValues: types.ReturnValueAllNew,
		})
		result[label] = dynamoDBOutcome(t, err)

		if err == nil {
			result[label+" item"] = itemText(out.Attributes)
		}
	}
	action := func(action types.AttributeAction, value types.AttributeValue) types.AttributeValueUpdate {
		return types.AttributeValueUpdate{Action: action, Value: value}
	}

	update("delete a string value", map[string]types.AttributeValueUpdate{"s": action("DELETE", dynamoDBString("v"))})
	update("delete a set of another type", map[string]types.AttributeValueUpdate{"ss": action("DELETE", dynamoDBNumberSet("1"))})
	update("add a string", map[string]types.AttributeValueUpdate{"s": action("ADD", dynamoDBString("w"))})
	update("add a number to a string", map[string]types.AttributeValueUpdate{"s": action("ADD", dynamoDBNumber("1"))})
	update("add a set of another type", map[string]types.AttributeValueUpdate{"ss": action("ADD", dynamoDBNumberSet("1"))})
	update("put without a value", map[string]types.AttributeValueUpdate{"s": action("PUT", nil)})
	update("add without a value", map[string]types.AttributeValueUpdate{"n": action("ADD", nil)})
	update("unknown action", map[string]types.AttributeValueUpdate{"s": action("REPLACE", dynamoDBString("w"))})
	update("put a key attribute", map[string]types.AttributeValueUpdate{"pk": action("PUT", dynamoDBString("q"))})

	stored, err := client.GetItem(t.Context(), &dynamodb.GetItemInput{TableName: aws.String(table), Key: key})
	if err != nil {
		t.Fatal(err)
	}

	result["item after the refusals"] = itemText(stored.Item)

	update("delete, add and put", map[string]types.AttributeValueUpdate{
		"ss":      action("DELETE", dynamoDBStringSet("a", "c")),
		"ns":      action("DELETE", dynamoDBNumberSet("1", "2", "3")),
		"bs":      action("DELETE", dynamoDBBinarySet([]byte{1})),
		"gone":    action("DELETE", nil),
		"missing": action("DELETE", dynamoDBStringSet("q")),
		"n":       action("ADD", dynamoDBNumber("3")),
		"s":       action("", dynamoDBString("w")),
		"counter": action("ADD", dynamoDBNumber("2")),
	})
	update("add to sets", map[string]types.AttributeValueUpdate{
		"ss": action("ADD", dynamoDBStringSet("b", "d")),
		"bs": action("ADD", dynamoDBBinarySet([]byte{2}, []byte{3})),
	})

	golden.New(t).Assert(t.Name(), result)
}
