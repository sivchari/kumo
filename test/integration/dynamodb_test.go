//go:build integration

package integration

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	awsv1 "github.com/aws/aws-sdk-go/aws"
	awsv1creds "github.com/aws/aws-sdk-go/aws/credentials"
	awsv1session "github.com/aws/aws-sdk-go/aws/session"
	dynamodbv1 "github.com/aws/aws-sdk-go/service/dynamodb"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newDynamoDBClient(t *testing.T) *dynamodb.Client {
	t.Helper()

	return dynamodb.NewFromConfig(awsConfig(t), func(o *dynamodb.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func newDynamoDBV1Client(t *testing.T) *dynamodbv1.DynamoDB {
	t.Helper()

	sess, err := awsv1session.NewSession(&awsv1.Config{
		Region:      awsv1.String(testRegion()),
		Endpoint:    awsv1.String(testEndpoint()),
		Credentials: awsv1creds.NewStaticCredentials("test", "test", ""),
	})
	if err != nil {
		t.Fatalf("failed to create v1 session: %v", err)
	}

	return dynamodbv1.New(sess)
}

func TestDynamoDB_DescribeLimits(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()

	output, err := client.DescribeLimits(ctx, &dynamodb.DescribeLimitsInput{})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), output)
}

func TestDynamoDB_CreateAndDeleteTable(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-create-delete"

	// Create table.
	createOutput, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("TableArn", "TableId", "CreationDateTime", "ResultMetadata", "LastUpdateDateTime")).Assert(t.Name()+"_create", createOutput)

	// Delete table.
	_, err = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatalf("failed to delete table: %v", err)
	}
}

func TestDynamoDB_ListTables(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-list"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// List tables - dynamic list, skip golden test.
	_, err = client.ListTables(ctx, &dynamodb.ListTablesInput{})
	if err != nil {
		t.Fatal(err)
	}
}

// ExclusiveStartTableName is a position in the name order, so it need not name a
// table.
func TestDynamoDB_ListTablesStartName(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()

	for _, name := range []string{"test-start-name-a", "test-start-name-b", "test-start-name-c"} {
		createSimpleStringKeyTable(t, client, name)
	}

	afterEvery, err := client.ListTables(ctx, &dynamodb.ListTablesInput{
		ExclusiveStartTableName: aws.String("zzzzzzzzzzzzzzzz"),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String("test-start-name-b")})
	if err != nil {
		t.Fatal(err)
	}

	afterDeleted, err := client.ListTables(ctx, &dynamodb.ListTablesInput{
		ExclusiveStartTableName: aws.String("test-start-name-b"),
		Limit:                   aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"afterEveryTable":         append([]string{}, afterEvery.TableNames...),
		"lastNameAfterEveryTable": aws.ToString(afterEvery.LastEvaluatedTableName),
		"afterDeletedStartName":   afterDeleted.TableNames,
	})
}

func TestDynamoDB_DescribeTable(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-describe"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Describe table.
	descOutput, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("TableArn", "TableId", "CreationDateTime", "TableSizeBytes", "ItemCount", "ResultMetadata", "LastUpdateDateTime")).Assert(t.Name(), descOutput)
}

func TestDynamoDB_PutAndGetItem(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-put-get"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put item.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":   &types.AttributeValueMemberS{Value: "test-id"},
			"name": &types.AttributeValueMemberS{Value: "Test Item"},
			"age":  &types.AttributeValueMemberN{Value: "25"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Get item.
	getOutput, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "test-id"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getOutput)
}

func TestDynamoDB_DeleteItem(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-delete-item"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put item.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":   &types.AttributeValueMemberS{Value: "delete-me"},
			"name": &types.AttributeValueMemberS{Value: "To Delete"},
		},
	})
	if err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	// Delete item.
	_, err = client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "delete-me"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify item is deleted.
	getOutput, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "delete-me"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_after_delete", getOutput)
}

func TestDynamoDB_UpdateItem(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-update-item"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put initial item.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":   &types.AttributeValueMemberS{Value: "update-me"},
			"name": &types.AttributeValueMemberS{Value: "Original"},
		},
	})
	if err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	// Update item.
	updateOutput, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "update-me"},
		},
		UpdateExpression: aws.String("SET #n = :name"),
		ExpressionAttributeNames: map[string]string{
			"#n": "name",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":name": &types.AttributeValueMemberS{Value: "Updated"},
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_update", updateOutput)

	// Verify item is updated.
	getOutput, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "update-me"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_after_update", getOutput)
}

func TestDynamoDB_Query(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-query"

	// Create table with sort key.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
			{
				AttributeName: aws.String("sk"),
				KeyType:       types.KeyTypeRange,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
			{
				AttributeName: aws.String("sk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put multiple items.
	items := []struct {
		pk   string
		sk   string
		data string
	}{
		{"user-1", "item-1", "data1"},
		{"user-1", "item-2", "data2"},
		{"user-1", "item-3", "data3"},
		{"user-2", "item-1", "data4"},
	}

	for _, item := range items {
		_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":   &types.AttributeValueMemberS{Value: item.pk},
				"sk":   &types.AttributeValueMemberS{Value: item.sk},
				"data": &types.AttributeValueMemberS{Value: item.data},
			},
		})
		if err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	// Query items for user-1.
	queryOutput, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(tableName),
		KeyConditionExpression: aws.String("pk = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: "user-1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), queryOutput)
}

func TestDynamoDB_Scan(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-scan"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put multiple items.
	for i := 0; i < 5; i++ {
		_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":   &types.AttributeValueMemberS{Value: "item-" + string(rune('a'+i))},
				"data": &types.AttributeValueMemberS{Value: "data"},
			},
		})
		if err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	// Scan all items.
	scanOutput, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), scanOutput)
}

func TestDynamoDB_CompositeKey(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-composite-key"

	// Create table with composite key.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
			{
				AttributeName: aws.String("sk"),
				KeyType:       types.KeyTypeRange,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
			{
				AttributeName: aws.String("sk"),
				AttributeType: types.ScalarAttributeTypeN,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put item with composite key.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":   &types.AttributeValueMemberS{Value: "user-1"},
			"sk":   &types.AttributeValueMemberN{Value: "100"},
			"name": &types.AttributeValueMemberS{Value: "Test User"},
		},
	})
	if err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	// Get item with composite key.
	getOutput, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "user-1"},
			"sk": &types.AttributeValueMemberN{Value: "100"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getOutput)
}

func TestDynamoDB_UpdateTimeToLive(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-ttl"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Enable TTL.
	updateOutput, err := client.UpdateTimeToLive(ctx, &dynamodb.UpdateTimeToLiveInput{
		TableName: aws.String(tableName),
		TimeToLiveSpecification: &types.TimeToLiveSpecification{
			AttributeName: aws.String("ttl"),
			Enabled:       aws.Bool(true),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_update", updateOutput)

	// Describe TTL.
	describeOutput, err := client.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_describe", describeOutput)
}

func TestDynamoDB_PutItem_ConditionExpression_AttributeNotExists(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-condition-put"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// First put should succeed (item does not exist).
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":   &types.AttributeValueMemberS{Value: "id-1"},
			"data": &types.AttributeValueMemberS{Value: "first"},
		},
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	if err != nil {
		t.Fatalf("first PutItem should succeed: %v", err)
	}

	// Second put with same key should fail (item exists).
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":   &types.AttributeValueMemberS{Value: "id-1"},
			"data": &types.AttributeValueMemberS{Value: "second"},
		},
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	if err == nil {
		t.Fatal("second PutItem should fail with ConditionalCheckFailedException")
	}

	var ccfe *types.ConditionalCheckFailedException
	if !errors.As(err, &ccfe) {
		t.Fatalf("expected ConditionalCheckFailedException, got: %T: %v", err, err)
	}

	// Verify original item is preserved.
	getOutput, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "id-1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", getOutput)
}

func TestDynamoDB_PutItem_ConditionExpression_Equality(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-condition-equality"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put initial item.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":     &types.AttributeValueMemberS{Value: "id-1"},
			"status": &types.AttributeValueMemberS{Value: "active"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Update with correct condition should succeed.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":     &types.AttributeValueMemberS{Value: "id-1"},
			"status": &types.AttributeValueMemberS{Value: "inactive"},
		},
		ConditionExpression: aws.String("#s = :expected"),
		ExpressionAttributeNames: map[string]string{
			"#s": "status",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":expected": &types.AttributeValueMemberS{Value: "active"},
		},
	})
	if err != nil {
		t.Fatalf("conditional put with matching status should succeed: %v", err)
	}

	// Update with wrong condition should fail.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":     &types.AttributeValueMemberS{Value: "id-1"},
			"status": &types.AttributeValueMemberS{Value: "deleted"},
		},
		ConditionExpression: aws.String("#s = :expected"),
		ExpressionAttributeNames: map[string]string{
			"#s": "status",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":expected": &types.AttributeValueMemberS{Value: "active"},
		},
	})
	if err == nil {
		t.Fatal("conditional put with wrong status should fail")
	}

	var ccfe *types.ConditionalCheckFailedException
	if !errors.As(err, &ccfe) {
		t.Fatalf("expected ConditionalCheckFailedException, got: %T: %v", err, err)
	}
}

func TestDynamoDB_DeleteItem_ConditionExpression(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-condition-delete"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put item.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":     &types.AttributeValueMemberS{Value: "id-1"},
			"status": &types.AttributeValueMemberS{Value: "active"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Delete with wrong condition should fail.
	_, err = client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "id-1"},
		},
		ConditionExpression: aws.String("#s = :expected"),
		ExpressionAttributeNames: map[string]string{
			"#s": "status",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":expected": &types.AttributeValueMemberS{Value: "inactive"},
		},
	})
	if err == nil {
		t.Fatal("delete with wrong condition should fail")
	}

	var ccfe *types.ConditionalCheckFailedException
	if !errors.As(err, &ccfe) {
		t.Fatalf("expected ConditionalCheckFailedException, got: %T: %v", err, err)
	}

	// Delete with correct condition should succeed.
	_, err = client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "id-1"},
		},
		ConditionExpression: aws.String("#s = :expected"),
		ExpressionAttributeNames: map[string]string{
			"#s": "status",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":expected": &types.AttributeValueMemberS{Value: "active"},
		},
	})
	if err != nil {
		t.Fatalf("delete with correct condition should succeed: %v", err)
	}
}

func TestDynamoDB_UpdateItem_ConditionExpression(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-condition-update"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put initial item.
	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":      &types.AttributeValueMemberS{Value: "id-1"},
			"version": &types.AttributeValueMemberN{Value: "1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Update with correct version (optimistic locking).
	_, err = client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "id-1"},
		},
		UpdateExpression:    aws.String("SET version = :newver"),
		ConditionExpression: aws.String("version = :curver"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":curver": &types.AttributeValueMemberN{Value: "1"},
			":newver": &types.AttributeValueMemberN{Value: "2"},
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if err != nil {
		t.Fatalf("update with correct version should succeed: %v", err)
	}

	// Update with stale version should fail.
	_, err = client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "id-1"},
		},
		UpdateExpression:    aws.String("SET version = :newver"),
		ConditionExpression: aws.String("version = :curver"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":curver": &types.AttributeValueMemberN{Value: "1"},
			":newver": &types.AttributeValueMemberN{Value: "3"},
		},
	})
	if err == nil {
		t.Fatal("update with stale version should fail")
	}

	var ccfe2 *types.ConditionalCheckFailedException
	if !errors.As(err, &ccfe2) {
		t.Fatalf("expected ConditionalCheckFailedException, got: %T: %v", err, err)
	}
}

func TestDynamoDB_ReturnValuesOnConditionCheckFailure(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-condition-return-values"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	key := map[string]types.AttributeValue{
		"pk": &types.AttributeValueMemberS{Value: "id-1"},
	}

	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":     &types.AttributeValueMemberS{Value: "id-1"},
			"status": &types.AttributeValueMemberS{Value: "active"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	condition := aws.String("#s = :expected")
	names := map[string]string{"#s": "status"}
	values := map[string]types.AttributeValue{
		":expected": &types.AttributeValueMemberS{Value: "deleted"},
	}

	// assertExistingItem checks that err is a ConditionalCheckFailedException
	// carrying the stored item.
	assertExistingItem := func(t *testing.T, err error) {
		t.Helper()

		var ccfe *types.ConditionalCheckFailedException
		if !errors.As(err, &ccfe) {
			t.Fatalf("expected ConditionalCheckFailedException, got: %T: %v", err, err)
		}

		status, ok := ccfe.Item["status"].(*types.AttributeValueMemberS)
		if !ok || status.Value != "active" {
			t.Fatalf("expected existing item with status=active, got: %v", ccfe.Item)
		}
	}

	t.Run("PutItem", func(t *testing.T) {
		_, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":     &types.AttributeValueMemberS{Value: "id-1"},
				"status": &types.AttributeValueMemberS{Value: "replaced"},
			},
			ConditionExpression:                 condition,
			ExpressionAttributeNames:            names,
			ExpressionAttributeValues:           values,
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		})
		assertExistingItem(t, err)
	})

	t.Run("UpdateItem", func(t *testing.T) {
		_, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
			TableName:                           aws.String(tableName),
			Key:                                 key,
			UpdateExpression:                    aws.String("SET #s = :expected"),
			ConditionExpression:                 condition,
			ExpressionAttributeNames:            names,
			ExpressionAttributeValues:           values,
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		})
		assertExistingItem(t, err)
	})

	t.Run("DeleteItem", func(t *testing.T) {
		_, err := client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
			TableName:                           aws.String(tableName),
			Key:                                 key,
			ConditionExpression:                 condition,
			ExpressionAttributeNames:            names,
			ExpressionAttributeValues:           values,
			ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		})
		assertExistingItem(t, err)
	})

	t.Run("NoneOmitsItem", func(t *testing.T) {
		_, err := client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
			TableName:                 aws.String(tableName),
			Key:                       key,
			ConditionExpression:       condition,
			ExpressionAttributeNames:  names,
			ExpressionAttributeValues: values,
		})

		var ccfe *types.ConditionalCheckFailedException
		if !errors.As(err, &ccfe) {
			t.Fatalf("expected ConditionalCheckFailedException, got: %T: %v", err, err)
		}

		if ccfe.Item != nil {
			t.Fatalf("expected no item without ReturnValuesOnConditionCheckFailure, got: %v", ccfe.Item)
		}
	})
}

func TestDynamoDB_TransactWriteItems(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-transact-write"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Successful transaction: put two items.
	_, err = client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: &types.Put{
				TableName:           aws.String(tableName),
				Item:                map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "tx-1"}, "data": &types.AttributeValueMemberS{Value: "first"}},
				ConditionExpression: aws.String("attribute_not_exists(pk)"),
			}},
			{Put: &types.Put{
				TableName:           aws.String(tableName),
				Item:                map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "tx-2"}, "data": &types.AttributeValueMemberS{Value: "second"}},
				ConditionExpression: aws.String("attribute_not_exists(pk)"),
			}},
		},
	})
	if err != nil {
		t.Fatalf("transaction should succeed: %v", err)
	}

	// Verify both items exist.
	get1, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "tx-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_tx1", get1)

	get2, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "tx-2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_tx2", get2)

	// Failed transaction: one condition fails, nothing should be written.
	_, err = client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: &types.Put{
				TableName:           aws.String(tableName),
				Item:                map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "tx-3"}, "data": &types.AttributeValueMemberS{Value: "third"}},
				ConditionExpression: aws.String("attribute_not_exists(pk)"),
			}},
			{Put: &types.Put{
				TableName:           aws.String(tableName),
				Item:                map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "tx-1"}, "data": &types.AttributeValueMemberS{Value: "overwrite"}},
				ConditionExpression: aws.String("attribute_not_exists(pk)"),
			}},
		},
	})
	if err == nil {
		t.Fatal("transaction should fail because tx-1 already exists")
	}

	var txErr *types.TransactionCanceledException
	if !errors.As(err, &txErr) {
		t.Fatalf("expected TransactionCanceledException, got: %T: %v", err, err)
	}

	// Verify tx-3 was NOT created (all-or-nothing).
	get3, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "tx-3"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_tx3_not_exists", get3)
}

func TestDynamoDB_TransactGetItems(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-transact-get"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put items.
	for _, id := range []string{"g1", "g2"} {
		_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":   &types.AttributeValueMemberS{Value: id},
				"data": &types.AttributeValueMemberS{Value: "data-" + id},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// TransactGetItems.
	result, err := client.TransactGetItems(ctx, &dynamodb.TransactGetItemsInput{
		TransactItems: []types.TransactGetItem{
			{Get: &types.Get{
				TableName: aws.String(tableName),
				Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "g1"}},
			}},
			{Get: &types.Get{
				TableName: aws.String(tableName),
				Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "g2"}},
			}},
			{Get: &types.Get{
				TableName: aws.String(tableName),
				Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "missing"}},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), result)
}

func TestDynamoDB_GlobalSecondaryIndex(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-gsi"

	// Create table with GSI.
	createOutput, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("gsi_pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{
			{
				IndexName: aws.String("gsi-index"),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String("gsi_pk"), KeyType: types.KeyTypeHash},
				},
				Projection: &types.Projection{
					ProjectionType: types.ProjectionTypeAll,
				},
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("TableArn", "TableId", "CreationDateTime", "ResultMetadata", "IndexArn", "LastUpdateDateTime")).Assert(t.Name()+"_create", createOutput)

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put items with GSI key.
	for _, item := range []struct{ pk, sk, gsiPK, data string }{
		{"user-1", "order-1", "region-east", "data1"},
		{"user-1", "order-2", "region-west", "data2"},
		{"user-2", "order-3", "region-east", "data3"},
	} {
		_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":     &types.AttributeValueMemberS{Value: item.pk},
				"sk":     &types.AttributeValueMemberS{Value: item.sk},
				"gsi_pk": &types.AttributeValueMemberS{Value: item.gsiPK},
				"data":   &types.AttributeValueMemberS{Value: item.data},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Query via GSI.
	queryOutput, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(tableName),
		IndexName:              aws.String("gsi-index"),
		KeyConditionExpression: aws.String("gsi_pk = :val"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":val": &types.AttributeValueMemberS{Value: "region-east"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_query_gsi", queryOutput)

	// Query via table primary key still works.
	queryTableOutput, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(tableName),
		KeyConditionExpression: aws.String("pk = :val"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":val": &types.AttributeValueMemberS{Value: "user-1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_query_table", queryTableOutput)
}

func TestDynamoDB_BatchWriteItem(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-batch-write"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Batch write 3 items.
	_, err = client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
		RequestItems: map[string][]types.WriteRequest{
			tableName: {
				{PutRequest: &types.PutRequest{Item: map[string]types.AttributeValue{
					"pk": &types.AttributeValueMemberS{Value: "bw-1"}, "data": &types.AttributeValueMemberS{Value: "one"},
				}}},
				{PutRequest: &types.PutRequest{Item: map[string]types.AttributeValue{
					"pk": &types.AttributeValueMemberS{Value: "bw-2"}, "data": &types.AttributeValueMemberS{Value: "two"},
				}}},
				{PutRequest: &types.PutRequest{Item: map[string]types.AttributeValue{
					"pk": &types.AttributeValueMemberS{Value: "bw-3"}, "data": &types.AttributeValueMemberS{Value: "three"},
				}}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify items via scan.
	scanOutput, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_scan", scanOutput)

	// Batch delete one item.
	_, err = client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
		RequestItems: map[string][]types.WriteRequest{
			tableName: {
				{DeleteRequest: &types.DeleteRequest{Key: map[string]types.AttributeValue{
					"pk": &types.AttributeValueMemberS{Value: "bw-2"},
				}}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify bw-2 deleted.
	getOutput, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key:       map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "bw-2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_deleted", getOutput)
}

func TestDynamoDB_BatchGetItem(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-batch-get"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put items.
	for _, id := range []string{"bg-1", "bg-2", "bg-3"} {
		_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":   &types.AttributeValueMemberS{Value: id},
				"data": &types.AttributeValueMemberS{Value: "data-" + id},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Batch get 2 existing + 1 missing.
	result, err := client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{
		RequestItems: map[string]types.KeysAndAttributes{
			tableName: {
				Keys: []map[string]types.AttributeValue{
					{"pk": &types.AttributeValueMemberS{Value: "bg-1"}},
					{"pk": &types.AttributeValueMemberS{Value: "bg-3"}},
					{"pk": &types.AttributeValueMemberS{Value: "bg-missing"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), result)
}

func TestDynamoDB_UpdateItem_AttributeUpdates(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-attribute-updates"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("OwnerId"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("Key"), KeyType: types.KeyTypeRange},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("OwnerId"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("Key"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"OwnerId": &types.AttributeValueMemberS{Value: "owner-1"},
			"Key":     &types.AttributeValueMemberS{Value: "key-1"},
			"Name":    &types.AttributeValueMemberS{Value: "original"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	updateOutput, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"OwnerId": &types.AttributeValueMemberS{Value: "owner-1"},
			"Key":     &types.AttributeValueMemberS{Value: "key-1"},
		},
		AttributeUpdates: map[string]types.AttributeValueUpdate{
			"Name": {
				Action: types.AttributeActionPut,
				Value:  &types.AttributeValueMemberS{Value: "updated"},
			},
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), updateOutput)

	getOutput, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"OwnerId": &types.AttributeValueMemberS{Value: "owner-1"},
			"Key":     &types.AttributeValueMemberS{Value: "key-1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	name, ok := getOutput.Item["Name"].(*types.AttributeValueMemberS)
	if !ok || name.Value != "updated" {
		t.Errorf("expected Name=updated, got %v", getOutput.Item["Name"])
	}
}

func TestDynamoDB_UpdateTable(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-update-table"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   aws.String(tableName),
		BillingMode: types.BillingModePayPerRequest,
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// UpdateTable should succeed and return the table description.
	updateOutput, err := client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
		TableName:   aws.String(tableName),
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(
		"TableArn", "TableId", "CreationDateTime", "TableSizeBytes", "ItemCount", "ResultMetadata", "LastUpdateDateTime",
	)).Assert(t.Name(), updateOutput)
}

func TestDynamoDB_TableClass(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-class"

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   aws.String(tableName),
		BillingMode: types.BillingModePayPerRequest,
		TableClass:  types.TableClassStandardInfrequentAccess,
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	describeOutput, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if describeOutput.Table.TableClassSummary == nil || describeOutput.Table.TableClassSummary.TableClass != types.TableClassStandardInfrequentAccess {
		t.Fatalf("TableClassSummary = %+v, want TableClass = %s", describeOutput.Table.TableClassSummary, types.TableClassStandardInfrequentAccess)
	}

	golden.New(t, golden.WithIgnoreFields(
		"TableArn", "TableId", "CreationDateTime", "TableSizeBytes", "ItemCount", "ResultMetadata", "LastUpdateDateTime",
	)).Assert(t.Name()+"_describe_infrequent_access", describeOutput)

	updateOutput, err := client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
		TableName:  aws.String(tableName),
		TableClass: types.TableClassStandard,
	})
	if err != nil {
		t.Fatal(err)
	}

	if updateOutput.TableDescription.TableClassSummary == nil || updateOutput.TableDescription.TableClassSummary.TableClass != types.TableClassStandard {
		t.Fatalf("after UpdateTable, TableClassSummary = %+v, want TableClass = %s", updateOutput.TableDescription.TableClassSummary, types.TableClassStandard)
	}

	golden.New(t, golden.WithIgnoreFields(
		"TableArn", "TableId", "CreationDateTime", "TableSizeBytes", "ItemCount", "ResultMetadata", "LastUpdateDateTime",
	)).Assert(t.Name()+"_update_standard", updateOutput)
}

func TestDynamoDB_StreamSpecification(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-stream-spec"

	createOutput, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   aws.String(tableName),
		BillingMode: types.BillingModePayPerRequest,
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		StreamSpecification: &types.StreamSpecification{
			StreamEnabled:  aws.Bool(true),
			StreamViewType: types.StreamViewTypeNewAndOldImages,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	golden.New(t, golden.WithIgnoreFields(
		"TableArn", "TableId", "CreationDateTime", "LatestStreamArn",
		"TableSizeBytes", "ItemCount", "ResultMetadata", "LastUpdateDateTime",
	)).Assert(t.Name()+"_create", createOutput)

	// DescribeTable should also include stream info.
	descOutput, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if descOutput.Table.LatestStreamArn == nil || *descOutput.Table.LatestStreamArn == "" {
		t.Error("expected LatestStreamArn to be set")
	}

	if descOutput.Table.StreamSpecification == nil || !*descOutput.Table.StreamSpecification.StreamEnabled {
		t.Error("expected StreamSpecification.StreamEnabled to be true")
	}
}

func TestDynamoDB_TagOperations(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-tag-ops"

	// Create table.
	createOutput, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	tableArn := *createOutput.TableDescription.TableArn

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// ListTagsOfResource -- initially empty.
	listOutput1, err := client.ListTagsOfResource(ctx, &dynamodb.ListTagsOfResourceInput{
		ResourceArn: aws.String(tableArn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_empty", listOutput1)

	// TagResource -- add two tags.
	_, err = client.TagResource(ctx, &dynamodb.TagResourceInput{
		ResourceArn: aws.String(tableArn),
		Tags: []types.Tag{
			{Key: aws.String("env"), Value: aws.String("dev")},
			{Key: aws.String("team"), Value: aws.String("platform")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListTagsOfResource -- should have two tags.
	listOutput2, err := client.ListTagsOfResource(ctx, &dynamodb.ListTagsOfResourceInput{
		ResourceArn: aws.String(tableArn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_after_tag", listOutput2)

	// UntagResource -- remove "env" tag.
	_, err = client.UntagResource(ctx, &dynamodb.UntagResourceInput{
		ResourceArn: aws.String(tableArn),
		TagKeys:     []string{"env"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListTagsOfResource -- should have one tag.
	listOutput3, err := client.ListTagsOfResource(ctx, &dynamodb.ListTagsOfResourceInput{
		ResourceArn: aws.String(tableArn),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list_after_untag", listOutput3)
}

// TestDynamoDB_DeleteTable_RemovesTags recreates a tagged table and expects it
// to start without tags.
func TestDynamoDB_DeleteTable_RemovesTags(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	input := &dynamodb.CreateTableInput{
		TableName: aws.String("test-table-recreated-tags"),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
		Tags:        []types.Tag{{Key: aws.String("team"), Value: aws.String("platform")}},
	}
	deleteInput := &dynamodb.DeleteTableInput{TableName: input.TableName}

	if _, err := client.CreateTable(ctx, input); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), deleteInput)
	})

	if _, err := client.DeleteTable(ctx, deleteInput); err != nil {
		t.Fatal(err)
	}

	input.Tags = nil

	recreated, err := client.CreateTable(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	tags, err := client.ListTagsOfResource(ctx, &dynamodb.ListTagsOfResourceInput{
		ResourceArn: recreated.TableDescription.TableArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), tags)
}

func TestDynamoDB_DescribeContinuousBackups(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-backups"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// DescribeContinuousBackups.
	backupsOutput, err := client.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), backupsOutput)
}

// TestDynamoDB_QueryKeyConditions tests the legacy v1 KeyConditions format
// used by libraries like guregu/dynamo.
func TestDynamoDB_QueryKeyConditions(t *testing.T) {
	v2Client := newDynamoDBClient(t)
	v1Client := newDynamoDBV1Client(t)
	ctx := t.Context()
	tableName := "test-table-query-keyconditions"

	// Create table with PK only (no sort key) — matches the reported bug scenario.
	_, err := v2Client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("PK"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("PK"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = v2Client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put a single item.
	_, err = v2Client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"PK":   &types.AttributeValueMemberS{Value: "existing-key"},
			"data": &types.AttributeValueMemberS{Value: "some-data"},
		},
	})
	if err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	// Query with legacy KeyConditions for a non-existent PK — must return empty.
	t.Run("non_existent_pk", func(t *testing.T) {
		out, err := v1Client.QueryWithContext(ctx, &dynamodbv1.QueryInput{
			TableName: awsv1.String(tableName),
			KeyConditions: map[string]*dynamodbv1.Condition{
				"PK": {
					AttributeValueList: []*dynamodbv1.AttributeValue{
						{S: awsv1.String("non-existent-key")},
					},
					ComparisonOperator: awsv1.String("EQ"),
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden.New(t).Assert(t.Name(), out)
	})

	// Query with legacy KeyConditions for the existing PK — must return the item.
	t.Run("existing_pk", func(t *testing.T) {
		out, err := v1Client.QueryWithContext(ctx, &dynamodbv1.QueryInput{
			TableName: awsv1.String(tableName),
			KeyConditions: map[string]*dynamodbv1.Condition{
				"PK": {
					AttributeValueList: []*dynamodbv1.AttributeValue{
						{S: awsv1.String("existing-key")},
					},
					ComparisonOperator: awsv1.String("EQ"),
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden.New(t).Assert(t.Name(), out)
	})
}

// TestDynamoDB_QueryKeyConditionsWithSortKey tests legacy KeyConditions
// with both partition key and sort key conditions.
func TestDynamoDB_QueryKeyConditionsWithSortKey(t *testing.T) {
	v2Client := newDynamoDBClient(t)
	v1Client := newDynamoDBV1Client(t)
	ctx := t.Context()
	tableName := "test-table-query-keyconditions-sk"

	// Create table with PK + SK.
	_, err := v2Client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("PK"),
				KeyType:       types.KeyTypeHash,
			},
			{
				AttributeName: aws.String("SK"),
				KeyType:       types.KeyTypeRange,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("PK"),
				AttributeType: types.ScalarAttributeTypeS,
			},
			{
				AttributeName: aws.String("SK"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = v2Client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put items.
	for _, item := range []struct{ pk, sk, data string }{
		{"user-1", "item-1", "data1"},
		{"user-1", "item-2", "data2"},
		{"user-1", "item-3", "data3"},
		{"user-2", "item-1", "data4"},
	} {
		_, err = v2Client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"PK":   &types.AttributeValueMemberS{Value: item.pk},
				"SK":   &types.AttributeValueMemberS{Value: item.sk},
				"data": &types.AttributeValueMemberS{Value: item.data},
			},
		})
		if err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	// Query with KeyConditions: PK=EQ + SK=BEGINS_WITH.
	t.Run("pk_eq_sk_begins_with", func(t *testing.T) {
		out, err := v1Client.QueryWithContext(ctx, &dynamodbv1.QueryInput{
			TableName: awsv1.String(tableName),
			KeyConditions: map[string]*dynamodbv1.Condition{
				"PK": {
					AttributeValueList: []*dynamodbv1.AttributeValue{
						{S: awsv1.String("user-1")},
					},
					ComparisonOperator: awsv1.String("EQ"),
				},
				"SK": {
					AttributeValueList: []*dynamodbv1.AttributeValue{
						{S: awsv1.String("item-")},
					},
					ComparisonOperator: awsv1.String("BEGINS_WITH"),
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden.New(t).Assert(t.Name(), out)
	})

	// Query with KeyConditions: PK=EQ + SK=BETWEEN.
	t.Run("pk_eq_sk_between", func(t *testing.T) {
		out, err := v1Client.QueryWithContext(ctx, &dynamodbv1.QueryInput{
			TableName: awsv1.String(tableName),
			KeyConditions: map[string]*dynamodbv1.Condition{
				"PK": {
					AttributeValueList: []*dynamodbv1.AttributeValue{
						{S: awsv1.String("user-1")},
					},
					ComparisonOperator: awsv1.String("EQ"),
				},
				"SK": {
					AttributeValueList: []*dynamodbv1.AttributeValue{
						{S: awsv1.String("item-1")},
						{S: awsv1.String("item-2")},
					},
					ComparisonOperator: awsv1.String("BETWEEN"),
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		golden.New(t).Assert(t.Name(), out)
	})
}

// TestDynamoDB_ScanFilterExpressionIn covers the IN operator in a
// FilterExpression and asserts that an invalid expression is rejected with
// ValidationException instead of silently matching every item.
func TestDynamoDB_ScanFilterExpressionIn(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-scan-filter-in"

	// Create table.
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{
				AttributeName: aws.String("pk"),
				KeyType:       types.KeyTypeHash,
			},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{
				AttributeName: aws.String("pk"),
				AttributeType: types.ScalarAttributeTypeS,
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})

	// Put items in three distinct states.
	for i, status := range []string{"pending", "running", "done"} {
		_, err = client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":     &types.AttributeValueMemberS{Value: "item-" + string(rune('a'+i))},
				"status": &types.AttributeValueMemberS{Value: status},
			},
		})
		if err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	// Scan with an IN filter must return only the two matching items.
	scanOutput, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName:                aws.String(tableName),
		FilterExpression:         aws.String("#s IN (:a, :b)"),
		ExpressionAttributeNames: map[string]string{"#s": "status"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":a": &types.AttributeValueMemberS{Value: "pending"},
			":b": &types.AttributeValueMemberS{Value: "running"},
		},
	})
	if err != nil {
		t.Fatalf("scan with IN filter failed: %v", err)
	}

	if scanOutput.Count != 2 || scanOutput.ScannedCount != 3 {
		t.Fatalf("expected Count=2 ScannedCount=3, got Count=%d ScannedCount=%d", scanOutput.Count, scanOutput.ScannedCount)
	}

	for _, item := range scanOutput.Items {
		status, ok := item["status"].(*types.AttributeValueMemberS)
		if !ok || (status.Value != "pending" && status.Value != "running") {
			t.Fatalf("item with status %v must not pass the IN filter", item["status"])
		}
	}

	// An expression the parser cannot handle must be a ValidationException,
	// never a silent match-all.
	_, err = client.Scan(ctx, &dynamodb.ScanInput{
		TableName:        aws.String(tableName),
		FilterExpression: aws.String("complete garbage !!!"),
	})
	if err == nil {
		t.Fatal("expected ValidationException for invalid FilterExpression")
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "ValidationException" {
		t.Fatalf("expected ValidationException, got: %T: %v", err, err)
	}
}

// sortItemsByPK orders scan results deterministically for golden comparison.
func sortItemsByPK(items []map[string]types.AttributeValue) {
	sort.Slice(items, func(i, j int) bool {
		return itemPKValue(items[i]) < itemPKValue(items[j])
	})
}

func itemPKValue(item map[string]types.AttributeValue) string {
	if v, ok := item["pk"].(*types.AttributeValueMemberS); ok {
		return v.Value
	}

	return ""
}

func createSimpleStringKeyTable(t *testing.T, client *dynamodb.Client, tableName string) {
	t.Helper()

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{
			TableName: aws.String(tableName),
		})
	})
}

// TestDynamoDB_ScanFilterExpressionAttributeType verifies the attribute_type
// function in a FilterExpression returns only items whose attribute matches the
// requested type.
func TestDynamoDB_ScanFilterExpressionAttributeType(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-scan-attr-type"

	createSimpleStringKeyTable(t, client, tableName)

	items := []map[string]types.AttributeValue{
		{"pk": &types.AttributeValueMemberS{Value: "a"}, "val": &types.AttributeValueMemberS{Value: "text"}},
		{"pk": &types.AttributeValueMemberS{Value: "b"}, "val": &types.AttributeValueMemberN{Value: "42"}},
		{"pk": &types.AttributeValueMemberS{Value: "c"}, "val": &types.AttributeValueMemberL{Value: []types.AttributeValue{
			&types.AttributeValueMemberS{Value: "x"},
		}}},
	}
	for _, it := range items {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(tableName), Item: it}); err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	out, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName:                 aws.String(tableName),
		FilterExpression:          aws.String("attribute_type(val, :t)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":t": &types.AttributeValueMemberS{Value: "S"}},
	})
	if err != nil {
		t.Fatalf("scan with attribute_type filter failed: %v", err)
	}

	if out.Count != 1 {
		t.Fatalf("attribute_type(val, S) should match 1 item, got %d", out.Count)
	}

	sortItemsByPK(out.Items)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

// TestDynamoDB_ScanFilterExpressionSizeMixedAttributes is the regression test
// for size() over a table where some items lack the attribute: those items must
// simply not match, and the scan must succeed (not fail with ValidationException).
func TestDynamoDB_ScanFilterExpressionSizeMixedAttributes(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-scan-size-mixed"

	createSimpleStringKeyTable(t, client, tableName)

	items := []map[string]types.AttributeValue{
		{"pk": &types.AttributeValueMemberS{Value: "a"}, "tags": &types.AttributeValueMemberL{Value: []types.AttributeValue{
			&types.AttributeValueMemberS{Value: "x"},
			&types.AttributeValueMemberS{Value: "y"},
			&types.AttributeValueMemberS{Value: "z"},
		}}},
		{"pk": &types.AttributeValueMemberS{Value: "b"}, "tags": &types.AttributeValueMemberL{Value: []types.AttributeValue{
			&types.AttributeValueMemberS{Value: "x"},
		}}},
		{"pk": &types.AttributeValueMemberS{Value: "c"}}, // no tags attribute
	}
	for _, it := range items {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(tableName), Item: it}); err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	out, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName:                 aws.String(tableName),
		FilterExpression:          aws.String("size(tags) > :two"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":two": &types.AttributeValueMemberN{Value: "2"}},
	})
	if err != nil {
		t.Fatalf("scan with size() over mixed attributes must not error: %v", err)
	}

	if out.Count != 1 {
		t.Fatalf("size(tags) > 2 should match only item a, got %d", out.Count)
	}

	sortItemsByPK(out.Items)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

// TestDynamoDB_QueryInvalidKeyConditionExpression verifies an unparseable
// KeyConditionExpression is rejected with ValidationException rather than a
// silent empty result.
func TestDynamoDB_QueryInvalidKeyConditionExpression(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-query-invalid-keycond"

	createSimpleStringKeyTable(t, client, tableName)

	if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item:      map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "1"}},
	}); err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	_, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName:                 aws.String(tableName),
		KeyConditionExpression:    aws.String("complete garbage !!!"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":pk": &types.AttributeValueMemberS{Value: "1"}},
	})
	if err == nil {
		t.Fatal("expected ValidationException for invalid KeyConditionExpression")
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "ValidationException" {
		t.Fatalf("expected ValidationException, got: %T: %v", err, err)
	}
}

// TestDynamoDB_ScanInvalidFilterEmptyTable verifies an invalid FilterExpression
// is rejected with ValidationException even when the table is empty (the bug
// where validation only happened inside the per-item loop).
func TestDynamoDB_ScanInvalidFilterEmptyTable(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-scan-invalid-empty"

	createSimpleStringKeyTable(t, client, tableName)

	out, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName:        aws.String(tableName),
		FilterExpression: aws.String("complete garbage !!!"),
	})
	if err == nil {
		t.Fatalf("expected ValidationException on empty table, got %d items", len(out.Items))
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "ValidationException" {
		t.Fatalf("expected ValidationException, got: %T: %v", err, err)
	}
}

// dynamoDBErrorSummary reduces err to its API error code and message so that
// error cases can be compared against golden files.
func dynamoDBErrorSummary(t *testing.T, err error) map[string]string {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got: %T: %v", err, err)
	}

	return map[string]string{"Code": apiErr.ErrorCode(), "Message": apiErr.ErrorMessage()}
}

func createIndexedTable(t *testing.T, client *dynamodb.Client, tableName string) {
	t.Helper()

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("gsi_pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("gsi_sk"), AttributeType: types.ScalarAttributeTypeN},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{
			{
				IndexName: aws.String("gsi-index"),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String("gsi_pk"), KeyType: types.KeyTypeHash},
					{AttributeName: aws.String("gsi_sk"), KeyType: types.KeyTypeRange},
				},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
			},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(tableName)})
	})
}

// queryAllPages follows LastEvaluatedKey until the query is exhausted and
// returns every page, failing if it never is.
func queryAllPages(t *testing.T, client *dynamodb.Client, input *dynamodb.QueryInput) []*dynamodb.QueryOutput {
	t.Helper()

	const maxPages = 20

	var pages []*dynamodb.QueryOutput

	for range maxPages {
		out, err := client.Query(t.Context(), input)
		if err != nil {
			t.Fatalf("failed to query: %v", err)
		}

		pages = append(pages, out)

		if out.LastEvaluatedKey == nil {
			return pages
		}

		input.ExclusiveStartKey = out.LastEvaluatedKey
	}

	t.Fatalf("pagination did not terminate after %d pages", maxPages)

	return nil
}

// TestDynamoDB_QueryIndexPagination verifies that paging through a global
// secondary index returns every item once, in index order, even when index
// key values repeat and sort numerically rather than lexically.
func TestDynamoDB_QueryIndexPagination(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-gsi-pagination"

	createIndexedTable(t, client, tableName)

	for _, item := range []struct{ pk, sk, gsiPK, gsiSK string }{
		{"user-1", "a", "group", "10"},
		{"user-2", "a", "group", "2"},
		{"user-1", "b", "group", "2"},
		{"user-3", "a", "group", "1"},
		{"user-2", "b", "group", "3"},
		{"user-9", "z", "other-group", "1"},
	} {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":     &types.AttributeValueMemberS{Value: item.pk},
				"sk":     &types.AttributeValueMemberS{Value: item.sk},
				"gsi_pk": &types.AttributeValueMemberS{Value: item.gsiPK},
				"gsi_sk": &types.AttributeValueMemberN{Value: item.gsiSK},
			},
		}); err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	newInput := func(forward bool) *dynamodb.QueryInput {
		return &dynamodb.QueryInput{
			TableName:              aws.String(tableName),
			IndexName:              aws.String("gsi-index"),
			KeyConditionExpression: aws.String("gsi_pk = :g"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":g": &types.AttributeValueMemberS{Value: "group"},
			},
			Limit:            aws.Int32(2),
			ScanIndexForward: aws.Bool(forward),
		}
	}

	opts := golden.WithIgnoreFields("ResultMetadata")

	golden.New(t, opts).Assert(t.Name()+"_forward", queryAllPages(t, client, newInput(true)))
	golden.New(t, opts).Assert(t.Name()+"_reverse", queryAllPages(t, client, newInput(false)))
}

// TestDynamoDB_QueryIndexInvalidExclusiveStartKey verifies that a start key
// that is not a key of the queried partition or index is rejected.
func TestDynamoDB_QueryIndexInvalidExclusiveStartKey(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-gsi-invalid-start-key"

	createIndexedTable(t, client, tableName)

	for _, gsiPK := range []string{"group", "other-group"} {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":     &types.AttributeValueMemberS{Value: "user-" + gsiPK},
				"sk":     &types.AttributeValueMemberS{Value: "a"},
				"gsi_pk": &types.AttributeValueMemberS{Value: gsiPK},
				"gsi_sk": &types.AttributeValueMemberN{Value: "1"},
			},
		}); err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	str := func(v string) types.AttributeValue { return &types.AttributeValueMemberS{Value: v} }

	tests := []struct {
		name     string
		startKey map[string]types.AttributeValue
	}{
		{
			name: "other_partition",
			startKey: map[string]types.AttributeValue{
				"gsi_pk": str("other-group"), "gsi_sk": &types.AttributeValueMemberN{Value: "1"},
				"pk": str("user-other-group"), "sk": str("a"),
			},
		},
		{
			name:     "table_key_only",
			startKey: map[string]types.AttributeValue{"pk": str("user-group"), "sk": str("a")},
		},
		{
			name: "extra_attribute",
			startKey: map[string]types.AttributeValue{
				"gsi_pk": str("group"), "gsi_sk": &types.AttributeValueMemberN{Value: "1"},
				"pk": str("user-group"), "sk": str("a"), "extra": str("x"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.Query(ctx, &dynamodb.QueryInput{
				TableName:              aws.String(tableName),
				IndexName:              aws.String("gsi-index"),
				KeyConditionExpression: aws.String("gsi_pk = :g"),
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":g": str("group"),
				},
				ExclusiveStartKey: tt.startKey,
			})
			if err == nil {
				t.Fatal("expected ValidationException for the start key")
			}

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
		})
	}
}

// TestDynamoDB_ConditionCompareCollections verifies that =, <> compare lists,
// maps and sets by value: lists by order, sets without regard to order, and
// numbers by magnitude rather than spelling.
func TestDynamoDB_ConditionCompareCollections(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-condition-collections"

	createSimpleStringKeyTable(t, client, tableName)

	str := func(v string) types.AttributeValue { return &types.AttributeValueMemberS{Value: v} }
	num := func(v string) types.AttributeValue { return &types.AttributeValueMemberN{Value: v} }
	list := func(v ...types.AttributeValue) types.AttributeValue { return &types.AttributeValueMemberL{Value: v} }
	mapOf := func(v map[string]types.AttributeValue) types.AttributeValue {
		return &types.AttributeValueMemberM{Value: v}
	}

	for pk, attrs := range map[string]map[string]types.AttributeValue{
		"match": {
			"l":  list(str("a"), num("1")),
			"m":  mapOf(map[string]types.AttributeValue{"k": str("v"), "n": num("1")}),
			"ss": &types.AttributeValueMemberSS{Value: []string{"a", "b"}},
			"ns": &types.AttributeValueMemberNS{Value: []string{"1", "2"}},
		},
		"decoy": {
			"l":  list(num("1"), str("a")),
			"m":  mapOf(map[string]types.AttributeValue{"k": str("v")}),
			"ss": &types.AttributeValueMemberSS{Value: []string{"a", "c"}},
			"ns": &types.AttributeValueMemberNS{Value: []string{"1", "3"}},
		},
	} {
		attrs["pk"] = str(pk)

		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(tableName), Item: attrs}); err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	tests := []struct {
		name  string
		expr  string
		value types.AttributeValue
	}{
		{"list_equal", "l = :v", list(str("a"), num("1"))},
		{"list_equal_numbers_by_value", "l = :v", list(str("a"), num("1.0"))},
		{"list_different_order", "l = :v", list(num("1"), str("a"))},
		{"list_not_equal", "l <> :v", list(str("a"), num("1"))},
		{"map_equal", "m = :v", mapOf(map[string]types.AttributeValue{"n": num("1.00"), "k": str("v")})},
		{"map_missing_key", "m = :v", mapOf(map[string]types.AttributeValue{"k": str("v")})},
		{"string_set_any_order", "ss = :v", &types.AttributeValueMemberSS{Value: []string{"b", "a"}}},
		{"string_set_subset", "ss = :v", &types.AttributeValueMemberSS{Value: []string{"a"}}},
		{"number_set_by_value", "ns = :v", &types.AttributeValueMemberNS{Value: []string{"2.0", "1"}}},
		{"number_set_not_equal", "ns <> :v", &types.AttributeValueMemberNS{Value: []string{"2", "1"}}},
		{"type_mismatch", "ss = :v", list(str("a"), str("b"))},
	}

	matches := make(map[string][]string, len(tests))

	for _, tt := range tests {
		out, err := client.Scan(ctx, &dynamodb.ScanInput{
			TableName:                 aws.String(tableName),
			FilterExpression:          aws.String(tt.expr),
			ExpressionAttributeValues: map[string]types.AttributeValue{":v": tt.value},
			ProjectionExpression:      aws.String("pk"),
		})
		if err != nil {
			t.Fatalf("%s: failed to scan: %v", tt.name, err)
		}

		pks := make([]string, 0, len(out.Items))
		for _, item := range out.Items {
			pks = append(pks, itemPKValue(item))
		}

		sort.Strings(pks)

		matches[tt.name] = pks
	}

	golden.New(t).Assert(t.Name()+"_scan", matches)

	// A conditional write compares the same way.
	put := func(cond string, value types.AttributeValue) error {
		_, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName:                 aws.String(tableName),
			Item:                      map[string]types.AttributeValue{"pk": str("match"), "l": list(str("replaced"))},
			ConditionExpression:       aws.String(cond),
			ExpressionAttributeValues: map[string]types.AttributeValue{":v": value},
		})

		return err
	}

	err := put("ss = :v", &types.AttributeValueMemberSS{Value: []string{"a", "c"}})
	if err == nil {
		t.Fatal("expected ConditionalCheckFailedException")
	}

	golden.New(t).Assert(t.Name()+"_put_failed", dynamoDBErrorSummary(t, err))

	if err := put("ss = :v", &types.AttributeValueMemberSS{Value: []string{"b", "a"}}); err != nil {
		t.Fatalf("expected the conditional put to succeed: %v", err)
	}
}

// TestDynamoDB_NumberRange verifies that numbers DynamoDB cannot store are
// rejected, wherever in a request they appear.
func TestDynamoDB_NumberRange(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-number-range"

	createSimpleStringKeyTable(t, client, tableName)

	const (
		largest  = "9.9999999999999999999999999999999999999E+125"
		smallest = "1E-130"
	)

	for _, n := range []string{largest, smallest} {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk": &types.AttributeValueMemberS{Value: n},
				"n":  &types.AttributeValueMemberN{Value: n},
			},
		}); err != nil {
			t.Fatalf("expected %s to be accepted: %v", n, err)
		}
	}

	tests := []struct {
		name  string
		value types.AttributeValue
	}{
		{"overflow", &types.AttributeValueMemberN{Value: "1E+126"}},
		{"huge_exponent", &types.AttributeValueMemberN{Value: "1e1000000000"}},
		{"underflow", &types.AttributeValueMemberN{Value: "9E-131"}},
		{"too_many_digits", &types.AttributeValueMemberN{Value: "123456789012345678901234567890123456789"}},
		{"number_set", &types.AttributeValueMemberNS{Value: []string{"1", "1e1000000000"}}},
		{"nested", &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
			"l": &types.AttributeValueMemberL{Value: []types.AttributeValue{&types.AttributeValueMemberN{Value: "1e126"}}},
		}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.PutItem(ctx, &dynamodb.PutItemInput{
				TableName: aws.String(tableName),
				Item: map[string]types.AttributeValue{
					"pk": &types.AttributeValueMemberS{Value: "out-of-range"},
					"n":  tt.value,
				},
			})
			if err == nil {
				t.Fatal("expected ValidationException for the number")
			}

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
		})
	}

	// A comparison operand is checked as well.
	_, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName:        aws.String(tableName),
		FilterExpression: aws.String("n > :v"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":v": &types.AttributeValueMemberN{Value: "1e1000000000"},
		},
	})
	if err == nil {
		t.Fatal("expected ValidationException for the filter value")
	}

	golden.New(t).Assert(t.Name()+"_filter_value", dynamoDBErrorSummary(t, err))
}

func TestDynamoDB_ProjectionExpressionInvalid(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-projection-invalid"

	createSimpleStringKeyTable(t, client, tableName)

	_, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "id-1"},
			"m":  &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{"a": &types.AttributeValueMemberS{Value: "x"}}},
			"l":  &types.AttributeValueMemberL{Value: []types.AttributeValue{&types.AttributeValueMemberS{Value: "y"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		expr  string
		names map[string]string
	}{
		{name: "overlap_parent_child", expr: "m, m.a"},
		{name: "overlap_duplicate", expr: "pk, pk"},
		{name: "overlap_list_element", expr: "l[0], l[0].x"},
		{name: "undefined_placeholder", expr: "pk, #u", names: map[string]string{"#m": "m"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.GetItem(ctx, &dynamodb.GetItemInput{
				TableName:                aws.String(tableName),
				Key:                      map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "id-1"}},
				ProjectionExpression:     aws.String(tt.expr),
				ExpressionAttributeNames: tt.names,
			})
			if err == nil {
				t.Fatal("expected ValidationException from GetItem")
			}

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))

			_, err = client.Scan(ctx, &dynamodb.ScanInput{
				TableName:                aws.String(tableName),
				ProjectionExpression:     aws.String(tt.expr),
				ExpressionAttributeNames: tt.names,
			})
			if err == nil {
				t.Fatal("expected ValidationException from Scan")
			}

			golden.New(t).Assert(t.Name()+"_scan", dynamoDBErrorSummary(t, err))
		})
	}
}

func TestDynamoDB_ReturnValuesOnConditionCheckFailureInvalid(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-return-values-invalid"

	createSimpleStringKeyTable(t, client, tableName)

	key := map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "id-1"}}
	invalid := types.ReturnValuesOnConditionCheckFailure("ALL_NEW")

	t.Run("PutItem", func(t *testing.T) {
		_, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName:                           aws.String(tableName),
			Item:                                key,
			ReturnValuesOnConditionCheckFailure: invalid,
		})
		if err == nil {
			t.Fatal("expected ValidationException")
		}

		golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
	})

	t.Run("UpdateItem", func(t *testing.T) {
		_, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
			TableName:                           aws.String(tableName),
			Key:                                 key,
			ReturnValuesOnConditionCheckFailure: invalid,
		})
		if err == nil {
			t.Fatal("expected ValidationException")
		}

		golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
	})

	t.Run("DeleteItem", func(t *testing.T) {
		_, err := client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
			TableName:                           aws.String(tableName),
			Key:                                 key,
			ReturnValuesOnConditionCheckFailure: invalid,
		})
		if err == nil {
			t.Fatal("expected ValidationException")
		}

		golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
	})

	t.Run("TransactWriteItems", func(t *testing.T) {
		_, err := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
			TransactItems: []types.TransactWriteItem{
				{Put: &types.Put{TableName: aws.String(tableName), Item: key}},
				{Delete: &types.Delete{
					TableName:                           aws.String(tableName),
					Key:                                 key,
					ReturnValuesOnConditionCheckFailure: invalid,
				}},
			},
		})
		if err == nil {
			t.Fatal("expected ValidationException")
		}

		golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
	})
}

func TestDynamoDB_TransactWriteItemsReturnValuesOnConditionCheckFailure(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-transact-return-values"

	createSimpleStringKeyTable(t, client, tableName)

	pk := func(v string) map[string]types.AttributeValue {
		return map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: v}}
	}

	for _, id := range []string{"id-1", "id-2"} {
		_, err := client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item: map[string]types.AttributeValue{
				"pk":     &types.AttributeValueMemberS{Value: id},
				"status": &types.AttributeValueMemberS{Value: "active"},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	condition := aws.String("#s = :expected")
	names := map[string]string{"#s": "status"}
	values := map[string]types.AttributeValue{":expected": &types.AttributeValueMemberS{Value: "deleted"}}
	allOld := types.ReturnValuesOnConditionCheckFailureAllOld

	// reasonsOf returns the cancellation reasons of a canceled transaction.
	reasonsOf := func(t *testing.T, err error) []types.CancellationReason {
		t.Helper()

		var txErr *types.TransactionCanceledException
		if !errors.As(err, &txErr) {
			t.Fatalf("expected TransactionCanceledException, got: %T: %v", err, err)
		}

		return txErr.CancellationReasons
	}

	// assertExistingItem checks that reason carries the stored item.
	assertExistingItem := func(t *testing.T, reason types.CancellationReason) {
		t.Helper()

		status, ok := reason.Item["status"].(*types.AttributeValueMemberS)
		if !ok || status.Value != "active" {
			t.Fatalf("expected existing item with status=active, got: %v", reason.Item)
		}
	}

	tests := []struct {
		name string
		item types.TransactWriteItem
	}{
		{name: "ConditionCheck", item: types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
			TableName: aws.String(tableName), Key: pk("id-1"), ConditionExpression: condition,
			ExpressionAttributeNames: names, ExpressionAttributeValues: values,
			ReturnValuesOnConditionCheckFailure: allOld,
		}}},
		{name: "Put", item: types.TransactWriteItem{Put: &types.Put{
			TableName: aws.String(tableName), Item: pk("id-1"), ConditionExpression: condition,
			ExpressionAttributeNames: names, ExpressionAttributeValues: values,
			ReturnValuesOnConditionCheckFailure: allOld,
		}}},
		{name: "Update", item: types.TransactWriteItem{Update: &types.Update{
			TableName: aws.String(tableName), Key: pk("id-1"), UpdateExpression: aws.String("SET #s = :expected"),
			ConditionExpression: condition, ExpressionAttributeNames: names, ExpressionAttributeValues: values,
			ReturnValuesOnConditionCheckFailure: allOld,
		}}},
		{name: "Delete", item: types.TransactWriteItem{Delete: &types.Delete{
			TableName: aws.String(tableName), Key: pk("id-1"), ConditionExpression: condition,
			ExpressionAttributeNames: names, ExpressionAttributeValues: values,
			ReturnValuesOnConditionCheckFailure: allOld,
		}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The passing first action must not carry an item.
			_, err := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
				TransactItems: []types.TransactWriteItem{
					{ConditionCheck: &types.ConditionCheck{
						TableName: aws.String(tableName), Key: pk("id-2"),
						ReturnValuesOnConditionCheckFailure: allOld,
						ConditionExpression:                 aws.String("attribute_exists(pk)"),
					}},
					tt.item,
				},
			})

			reasons := reasonsOf(t, err)
			if len(reasons) != 2 {
				t.Fatalf("expected 2 cancellation reasons, got: %v", reasons)
			}

			if reasons[0].Item != nil {
				t.Fatalf("expected no item on the passing action, got: %v", reasons[0].Item)
			}

			assertExistingItem(t, reasons[1])
		})
	}

	t.Run("NoneOmitsItem", func(t *testing.T) {
		_, err := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
			TransactItems: []types.TransactWriteItem{{ConditionCheck: &types.ConditionCheck{
				TableName: aws.String(tableName), Key: pk("id-1"), ConditionExpression: condition,
				ExpressionAttributeNames: names, ExpressionAttributeValues: values,
				ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureNone,
			}}},
		})

		reasons := reasonsOf(t, err)
		if len(reasons) != 1 || reasons[0].Item != nil {
			t.Fatalf("expected one reason without an item, got: %v", reasons)
		}
	})

	t.Run("MissingItemOmitsItem", func(t *testing.T) {
		_, err := client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
			TransactItems: []types.TransactWriteItem{{ConditionCheck: &types.ConditionCheck{
				TableName: aws.String(tableName), Key: pk("missing"), ConditionExpression: aws.String("attribute_exists(pk)"),
				ReturnValuesOnConditionCheckFailure: allOld,
			}}},
		})

		reasons := reasonsOf(t, err)
		if len(reasons) != 1 || reasons[0].Item != nil || aws.ToString(reasons[0].Code) != "ConditionalCheckFailed" {
			t.Fatalf("expected a ConditionalCheckFailed reason without an item, got: %v", reasons)
		}
	})
}

// TestDynamoDB_UpdateItemInvalidClauses verifies a repeated clause, an unknown
// clause and trailing garbage are rejected with ValidationException instead of
// being silently ignored, and that the item is left untouched.
func TestDynamoDB_UpdateItemInvalidClauses(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-update-invalid-clauses"

	createSimpleStringKeyTable(t, client, tableName)

	key := map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "id-1"}}

	if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item:      map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "id-1"}},
	}); err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	tests := []struct {
		name string
		expr string
	}{
		{name: "duplicate_set", expr: "SET a = :s SET c = :s"},
		{name: "duplicate_remove_mixed_case", expr: "remove a\n\tREMOVE c"},
		{name: "unknown_trailing_clause", expr: "SET a = :s FOO b"},
		{name: "empty_clause_body", expr: "SET a = :s REMOVE"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
				TableName:                 aws.String(tableName),
				Key:                       key,
				UpdateExpression:          aws.String(tt.expr),
				ExpressionAttributeValues: map[string]types.AttributeValue{":s": &types.AttributeValueMemberS{Value: "v"}},
			})
			if err == nil {
				t.Fatal("expected ValidationException from UpdateItem")
			}

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
		})
	}

	got, err := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(tableName), Key: key})
	if err != nil {
		t.Fatalf("failed to get item: %v", err)
	}

	if len(got.Item) != 1 {
		t.Errorf("item must be unchanged after rejected updates, got %v", got.Item)
	}
}

// TestDynamoDB_UpdateItemKeywordNamedAttribute verifies a name placeholder that
// resolves to a clause keyword is treated as an attribute name, not a clause.
func TestDynamoDB_UpdateItemKeywordNamedAttribute(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-update-keyword-attr"

	createSimpleStringKeyTable(t, client, tableName)

	key := map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "id-1"}}

	if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":  &types.AttributeValueMemberS{Value: "id-1"},
			"Add": &types.AttributeValueMemberS{Value: "gone"},
		},
	}); err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	out, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(tableName),
		Key:                       key,
		UpdateExpression:          aws.String("SET #n = :s, #m = :s REMOVE #r"),
		ExpressionAttributeNames:  map[string]string{"#n": "Remove", "#m": "set", "#r": "Add"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":s": &types.AttributeValueMemberS{Value: "v"}},
		ReturnValues:              types.ReturnValueAllNew,
	})
	if err != nil {
		t.Fatalf("UpdateItem failed: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)
}

// TestDynamoDB_UpdateItemNestedDocumentPath verifies expression attribute names
// are resolved per path segment, so SET #settings.#key writes into the Settings
// map instead of creating a top-level attribute named "Settings.theme".
func TestDynamoDB_UpdateItemNestedDocumentPath(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-update-nested-path"

	createSimpleStringKeyTable(t, client, tableName)

	key := map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "id-1"}}

	if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "id-1"},
			"Settings": &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
				"locale": &types.AttributeValueMemberS{Value: "en"},
			}},
			"Tags": &types.AttributeValueMemberL{Value: []types.AttributeValue{
				&types.AttributeValueMemberS{Value: "a"},
				&types.AttributeValueMemberS{Value: "b"},
			}},
		},
	}); err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	if _, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                aws.String(tableName),
		Key:                      key,
		UpdateExpression:         aws.String("SET #settings.#key = :val, Tags[0] = :tag"),
		ExpressionAttributeNames: map[string]string{"#settings": "Settings", "#key": "theme"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":val": &types.AttributeValueMemberS{Value: "dark"},
			":tag": &types.AttributeValueMemberS{Value: "A"},
		},
	}); err != nil {
		t.Fatalf("UpdateItem failed: %v", err)
	}

	got, err := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(tableName), Key: key, ConsistentRead: aws.Bool(true)})
	if err != nil {
		t.Fatalf("failed to get item: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), got)

	_, err = client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(tableName),
		Key:                       key,
		UpdateExpression:          aws.String("SET Missing.child = :val"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":val": &types.AttributeValueMemberS{Value: "x"}},
	})
	if err == nil {
		t.Fatal("expected ValidationException for a path whose parent does not exist")
	}

	golden.New(t).Assert(t.Name()+"_missing_parent", dynamoDBErrorSummary(t, err))
}

// TestDynamoDB_UpdateItemPathOperand verifies SET accepts an attribute path as
// its value and rejects an operand that references a missing attribute or has the
// wrong type, leaving the item untouched.
func TestDynamoDB_UpdateItemPathOperand(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-table-update-path-operand"

	createSimpleStringKeyTable(t, client, tableName)

	key := map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "id-1"}}
	numberValue := map[string]types.AttributeValue{":n": &types.AttributeValueMemberN{Value: "3"}}

	if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":    &types.AttributeValueMemberS{Value: "id-1"},
			"count": &types.AttributeValueMemberN{Value: "4"},
			"label": &types.AttributeValueMemberS{Value: "text"},
		},
	}); err != nil {
		t.Fatalf("failed to put item: %v", err)
	}

	out, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(tableName),
		Key:                       key,
		UpdateExpression:          aws.String("SET copied = #c, total = #c + :n"),
		ExpressionAttributeNames:  map[string]string{"#c": "count"},
		ExpressionAttributeValues: numberValue,
		ReturnValues:              types.ReturnValueAllNew,
	})
	if err != nil {
		t.Fatalf("UpdateItem failed: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)

	tests := []struct {
		name   string
		expr   string
		values map[string]types.AttributeValue
	}{
		{name: "missing_arithmetic_operand", expr: "SET a = b + :n", values: numberValue},
		{name: "missing_path_operand", expr: "SET a = b"},
		{name: "missing_nested_path_operand", expr: "SET a = b.c"},
		{name: "non_number_arithmetic_operand", expr: "SET a = label + :n", values: numberValue},
		{name: "undefined_value_placeholder", expr: "SET a = :nope"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
				TableName:                 aws.String(tableName),
				Key:                       key,
				UpdateExpression:          aws.String(tt.expr),
				ExpressionAttributeValues: tt.values,
			})
			if err == nil {
				t.Fatal("expected ValidationException from UpdateItem")
			}

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
		})
	}

	got, err := client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(tableName), Key: key, ConsistentRead: aws.Bool(true)})
	if err != nil {
		t.Fatalf("failed to get item: %v", err)
	}

	if _, ok := got.Item["a"]; ok || len(got.Item) != 5 {
		t.Errorf("item must be unchanged after rejected updates, got %v", got.Item)
	}
}

// backupARNPattern is the shape of a DynamoDB BackupArn:
// arn:aws:dynamodb:<region>:<account>:table/<table>/backup/<millis>-<8 hex>.
var backupARNPattern = regexp.MustCompile(`^arn:aws:dynamodb:[a-z0-9-]+:\d{12}:table/[^/]+/backup/\d{13,14}-[0-9a-f]{8}$`)

// backupDynamicFields are the values of the backup responses that change on
// every run.
var backupDynamicFields = []string{
	"ResultMetadata", "BackupArn", "BackupCreationDateTime", "TableId", "TableArn",
	"TableCreationDateTime", "SourceTableArn", "SourceBackupArn", "RestoreDateTime", "CreationDateTime",
	"LastUpdateDateTime",
}

// dynamoDBErrorCode returns the API error code of err, failing when err is nil
// or is not an API error.
func dynamoDBErrorCode(t *testing.T, err error) string {
	t.Helper()

	if err == nil {
		t.Fatal("expected an error, got none")
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got: %T: %v", err, err)
	}

	return apiErr.ErrorCode()
}

// createBackupSourceTable creates a provisioned table with a GSI and an LSI,
// so a backup records every index kind.
func createBackupSourceTable(t *testing.T, client *dynamodb.Client, tableName string) {
	t.Helper()

	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("gsi_pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("lsi_sk"), AttributeType: types.ScalarAttributeTypeS},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName: aws.String("gsi-index"),
			KeySchema: []types.KeySchemaElement{
				{AttributeName: aws.String("gsi_pk"), KeyType: types.KeyTypeHash},
			},
			Projection:            &types.Projection{ProjectionType: types.ProjectionTypeAll},
			ProvisionedThroughput: &types.ProvisionedThroughput{ReadCapacityUnits: aws.Int64(3), WriteCapacityUnits: aws.Int64(4)},
		}},
		LocalSecondaryIndexes: []types.LocalSecondaryIndex{{
			IndexName: aws.String("lsi-index"),
			KeySchema: []types.KeySchemaElement{
				{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
				{AttributeName: aws.String("lsi_sk"), KeyType: types.KeyTypeRange},
			},
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeKeysOnly},
		}},
		ProvisionedThroughput: &types.ProvisionedThroughput{ReadCapacityUnits: aws.Int64(5), WriteCapacityUnits: aws.Int64(6)},
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(tableName)})
	})
}

func putBackupSourceItem(t *testing.T, client *dynamodb.Client, tableName, pk, sk, value string) {
	t.Helper()

	_, err := client.PutItem(t.Context(), &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item: map[string]types.AttributeValue{
			"pk":     &types.AttributeValueMemberS{Value: pk},
			"sk":     &types.AttributeValueMemberS{Value: sk},
			"gsi_pk": &types.AttributeValueMemberS{Value: "g-" + pk},
			"lsi_sk": &types.AttributeValueMemberS{Value: "l-" + sk},
			"value":  &types.AttributeValueMemberS{Value: value},
		},
	})
	if err != nil {
		t.Fatalf("failed to put item: %v", err)
	}
}

// createBackup takes a backup and removes it when the test ends.
func createBackup(t *testing.T, client *dynamodb.Client, tableName, backupName string) *dynamodb.CreateBackupOutput {
	t.Helper()

	out, err := client.CreateBackup(t.Context(), &dynamodb.CreateBackupInput{
		TableName:  aws.String(tableName),
		BackupName: aws.String(backupName),
	})
	if err != nil {
		t.Fatalf("failed to create backup: %v", err)
	}

	arn := aws.ToString(out.BackupDetails.BackupArn)

	t.Cleanup(func() {
		_, _ = client.DeleteBackup(context.Background(), &dynamodb.DeleteBackupInput{BackupArn: aws.String(arn)})
	})

	return out
}

func TestDynamoDB_BackupLifecycle(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-backup-lifecycle"

	createBackupSourceTable(t, client, tableName)
	putBackupSourceItem(t, client, tableName, "p1", "s1", "v1")
	putBackupSourceItem(t, client, tableName, "p2", "s1", "v2")

	opts := golden.WithIgnoreFields(backupDynamicFields...)

	created := createBackup(t, client, tableName, "lifecycle.backup_1")
	golden.New(t, opts).Assert(t.Name()+"_create", created)

	backupArn := aws.ToString(created.BackupDetails.BackupArn)
	if !backupARNPattern.MatchString(backupArn) {
		t.Fatalf("BackupArn %q does not match the AWS format", backupArn)
	}

	if want := "table/" + tableName + "/backup/"; !strings.Contains(backupArn, want) {
		t.Fatalf("BackupArn %q does not name the source table (want %q)", backupArn, want)
	}

	described, err := client.DescribeBackup(ctx, &dynamodb.DescribeBackupInput{BackupArn: aws.String(backupArn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_describe", described)

	listed, err := client.ListBackups(ctx, &dynamodb.ListBackupsInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_list", listed)

	deleted, err := client.DeleteBackup(ctx, &dynamodb.DeleteBackupInput{BackupArn: aws.String(backupArn)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_delete", deleted)

	_, err = client.DescribeBackup(ctx, &dynamodb.DescribeBackupInput{BackupArn: aws.String(backupArn)})
	if code := dynamoDBErrorCode(t, err); code != "BackupNotFoundException" {
		t.Fatalf("DescribeBackup after delete = %s, want BackupNotFoundException", code)
	}

	_, err = client.DeleteBackup(ctx, &dynamodb.DeleteBackupInput{BackupArn: aws.String(backupArn)})
	if code := dynamoDBErrorCode(t, err); code != "BackupNotFoundException" {
		t.Fatalf("second DeleteBackup = %s, want BackupNotFoundException", code)
	}
}

// TestDynamoDB_BackupAcceptsTableARN verifies CreateBackup and ListBackups
// take the table's ARN in TableName, as their documentation states.
func TestDynamoDB_BackupAcceptsTableARN(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-backup-table-arn"

	createSimpleStringKeyTable(t, client, tableName)

	desc, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatal(err)
	}

	tableARN := aws.ToString(desc.Table.TableArn)
	created := createBackup(t, client, tableARN, "by-arn")

	if got := aws.ToString(created.BackupDetails.BackupName); got != "by-arn" {
		t.Fatalf("BackupName = %q", got)
	}

	listed, err := client.ListBackups(ctx, &dynamodb.ListBackupsInput{TableName: aws.String(tableARN)})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.BackupSummaries) != 1 || aws.ToString(listed.BackupSummaries[0].TableName) != tableName {
		t.Fatalf("ListBackups by table ARN = %v", listed.BackupSummaries)
	}
}

// TestDynamoDB_BackupRestore verifies a restore reproduces the data and
// schema of the instant the backup was taken, even after the source table
// changed and was deleted.
func TestDynamoDB_BackupRestore(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	sourceName := "test-backup-restore-source"
	targetName := "test-backup-restore-target"

	createBackupSourceTable(t, client, sourceName)
	putBackupSourceItem(t, client, sourceName, "p1", "s1", "before")
	putBackupSourceItem(t, client, sourceName, "p2", "s1", "deleted-later")

	_, err := client.TagResource(ctx, &dynamodb.TagResourceInput{
		ResourceArn: aws.String("arn:aws:dynamodb:us-east-1:000000000000:table/" + sourceName),
		Tags:        []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	backup := createBackup(t, client, sourceName, "restore-source")
	backupArn := backup.BackupDetails.BackupArn

	// Changes made after the backup must not reach the restored table.
	putBackupSourceItem(t, client, sourceName, "p1", "s1", "after")
	putBackupSourceItem(t, client, sourceName, "p3", "s1", "added-later")

	_, err = client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(sourceName),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "p2"},
			"sk": &types.AttributeValueMemberS{Value: "s1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// A backup outlives the table it was taken from.
	if _, err = client.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String(sourceName)}); err != nil {
		t.Fatal(err)
	}

	listed, err := client.ListBackups(ctx, &dynamodb.ListBackupsInput{TableName: aws.String(sourceName)})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.BackupSummaries) != 1 {
		t.Fatalf("backups of the deleted table = %d, want 1", len(listed.BackupSummaries))
	}

	opts := golden.WithIgnoreFields(backupDynamicFields...)

	restored, err := client.RestoreTableFromBackup(ctx, &dynamodb.RestoreTableFromBackupInput{
		TargetTableName: aws.String(targetName),
		BackupArn:       backupArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(targetName)})
	})

	golden.New(t, opts).Assert(t.Name()+"_restore", restored)

	if got := aws.ToString(restored.TableDescription.RestoreSummary.SourceBackupArn); got != aws.ToString(backupArn) {
		t.Fatalf("RestoreSummary.SourceBackupArn = %q, want %q", got, aws.ToString(backupArn))
	}

	described, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String(targetName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, opts).Assert(t.Name()+"_describe", described)

	scanned, err := client.Scan(ctx, &dynamodb.ScanInput{TableName: aws.String(targetName), ConsistentRead: aws.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}

	sort.Slice(scanned.Items, func(i, j int) bool {
		return scanned.Items[i]["pk"].(*types.AttributeValueMemberS).Value < scanned.Items[j]["pk"].(*types.AttributeValueMemberS).Value
	})
	golden.New(t, opts).Assert(t.Name()+"_scan", scanned)

	// The restored GSI serves queries over the restored items.
	queried, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName:                 aws.String(targetName),
		IndexName:                 aws.String("gsi-index"),
		KeyConditionExpression:    aws.String("gsi_pk = :g"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":g": &types.AttributeValueMemberS{Value: "g-p1"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(queried.Items) != 1 {
		t.Fatalf("GSI query on the restored table returned %d items, want 1", len(queried.Items))
	}

	// Tags are not carried over: "you must manually set up ... Tags".
	tags, err := client.ListTagsOfResource(ctx, &dynamodb.ListTagsOfResourceInput{ResourceArn: restored.TableDescription.TableArn})
	if err != nil {
		t.Fatal(err)
	}

	if len(tags.Tags) != 0 {
		t.Fatalf("restored table carries tags %v, want none", tags.Tags)
	}

	_, err = client.RestoreTableFromBackup(ctx, &dynamodb.RestoreTableFromBackupInput{
		TargetTableName: aws.String(targetName),
		BackupArn:       backupArn,
	})
	if code := dynamoDBErrorCode(t, err); code != "TableAlreadyExistsException" {
		t.Fatalf("restore over an existing table = %s, want TableAlreadyExistsException", code)
	}
}

// TestDynamoDB_BackupRestoreOverrides verifies the overrides of
// RestoreTableFromBackup.
func TestDynamoDB_BackupRestoreOverrides(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	sourceName := "test-backup-overrides-source"

	createBackupSourceTable(t, client, sourceName)
	putBackupSourceItem(t, client, sourceName, "p1", "s1", "v1")

	backupArn := createBackup(t, client, sourceName, "overrides-source").BackupDetails.BackupArn
	opts := golden.WithIgnoreFields(backupDynamicFields...)

	restoreTable := func(t *testing.T, name string, input *dynamodb.RestoreTableFromBackupInput) *dynamodb.RestoreTableFromBackupOutput {
		t.Helper()

		input.TargetTableName = aws.String(name)
		input.BackupArn = backupArn

		out, err := client.RestoreTableFromBackup(ctx, input)
		if err != nil {
			t.Fatalf("restore %s: %v", name, err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
		})

		return out
	}

	t.Run("on_demand", func(t *testing.T) {
		out := restoreTable(t, "test-backup-overrides-on-demand", &dynamodb.RestoreTableFromBackupInput{
			BillingModeOverride: types.BillingModePayPerRequest,
		})
		golden.New(t, opts).Assert(t.Name(), out)
	})

	t.Run("provisioned_throughput", func(t *testing.T) {
		out := restoreTable(t, "test-backup-overrides-throughput", &dynamodb.RestoreTableFromBackupInput{
			ProvisionedThroughputOverride: &types.ProvisionedThroughput{
				ReadCapacityUnits: aws.Int64(11), WriteCapacityUnits: aws.Int64(12),
			},
			GlobalSecondaryIndexOverride: []types.GlobalSecondaryIndex{{
				IndexName: aws.String("gsi-index"),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String("gsi_pk"), KeyType: types.KeyTypeHash},
				},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
				ProvisionedThroughput: &types.ProvisionedThroughput{
					ReadCapacityUnits: aws.Int64(21), WriteCapacityUnits: aws.Int64(22),
				},
			}},
		})
		golden.New(t, opts).Assert(t.Name(), out)
	})

	t.Run("exclude_indexes", func(t *testing.T) {
		out := restoreTable(t, "test-backup-overrides-no-indexes", &dynamodb.RestoreTableFromBackupInput{
			GlobalSecondaryIndexOverride: []types.GlobalSecondaryIndex{},
			LocalSecondaryIndexOverride:  []types.LocalSecondaryIndex{},
		})
		golden.New(t, opts).Assert(t.Name(), out)
	})

	errorTests := []struct {
		name  string
		input dynamodb.RestoreTableFromBackupInput
	}{
		{
			name: "unknown_gsi",
			input: dynamodb.RestoreTableFromBackupInput{GlobalSecondaryIndexOverride: []types.GlobalSecondaryIndex{{
				IndexName:  aws.String("no-such-index"),
				KeySchema:  []types.KeySchemaElement{{AttributeName: aws.String("gsi_pk"), KeyType: types.KeyTypeHash}},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
			}}},
		},
		{
			name: "throughput_with_on_demand",
			input: dynamodb.RestoreTableFromBackupInput{
				BillingModeOverride: types.BillingModePayPerRequest,
				ProvisionedThroughputOverride: &types.ProvisionedThroughput{
					ReadCapacityUnits: aws.Int64(1), WriteCapacityUnits: aws.Int64(1),
				},
			},
		},
	}

	for _, tt := range errorTests {
		t.Run(tt.name, func(t *testing.T) {
			tt.input.TargetTableName = aws.String("test-backup-overrides-" + strings.ReplaceAll(tt.name, "_", "-"))
			tt.input.BackupArn = backupArn

			_, err := client.RestoreTableFromBackup(ctx, &tt.input)
			if err == nil {
				t.Cleanup(func() {
					_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: tt.input.TargetTableName})
				})
			}

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
		})
	}
}

// TestDynamoDB_BackupRestoreFromOnDemandSource verifies an on-demand table
// restores as provisioned only when the request supplies the throughput.
func TestDynamoDB_BackupRestoreFromOnDemandSource(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	sourceName := "test-backup-on-demand-source"

	createSimpleStringKeyTable(t, client, sourceName)

	backupArn := createBackup(t, client, sourceName, "on-demand-source").BackupDetails.BackupArn

	_, err := client.RestoreTableFromBackup(ctx, &dynamodb.RestoreTableFromBackupInput{
		TargetTableName:     aws.String("test-backup-on-demand-restore"),
		BackupArn:           backupArn,
		BillingModeOverride: types.BillingModeProvisioned,
	})
	if code := dynamoDBErrorCode(t, err); code != "ValidationException" {
		t.Fatalf("restore as PROVISIONED without throughput = %s, want ValidationException", code)
	}

	out, err := client.RestoreTableFromBackup(ctx, &dynamodb.RestoreTableFromBackupInput{
		TargetTableName:     aws.String("test-backup-on-demand-restore"),
		BackupArn:           backupArn,
		BillingModeOverride: types.BillingModeProvisioned,
		ProvisionedThroughputOverride: &types.ProvisionedThroughput{
			ReadCapacityUnits: aws.Int64(2), WriteCapacityUnits: aws.Int64(3),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String("test-backup-on-demand-restore")})
	})

	golden.New(t, golden.WithIgnoreFields(backupDynamicFields...)).Assert(t.Name(), out)
}

func TestDynamoDB_ListBackupsFilters(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableA := "test-list-backups-a"
	tableB := "test-list-backups-b"

	createSimpleStringKeyTable(t, client, tableA)
	createSimpleStringKeyTable(t, client, tableB)

	var arns []string

	for _, name := range []string{"first", "second", "third"} {
		arns = append(arns, aws.ToString(createBackup(t, client, tableA, name).BackupDetails.BackupArn))
	}

	otherArn := aws.ToString(createBackup(t, client, tableB, "other").BackupDetails.BackupArn)

	list := func(t *testing.T, input *dynamodb.ListBackupsInput) *dynamodb.ListBackupsOutput {
		t.Helper()

		out, err := client.ListBackups(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	arnsOf := func(out *dynamodb.ListBackupsOutput) []string {
		var got []string
		for _, s := range out.BackupSummaries {
			got = append(got, aws.ToString(s.BackupArn))
		}

		return got
	}

	t.Run("table_filter", func(t *testing.T) {
		got := arnsOf(list(t, &dynamodb.ListBackupsInput{TableName: aws.String(tableB)}))
		if len(got) != 1 || got[0] != otherArn {
			t.Fatalf("ListBackups(%s) = %v, want [%s]", tableB, got, otherArn)
		}
	})

	t.Run("pagination", func(t *testing.T) {
		var got []string

		input := &dynamodb.ListBackupsInput{TableName: aws.String(tableA), Limit: aws.Int32(2)}

		pages := 0

		for {
			out := list(t, input)
			pages++

			got = append(got, arnsOf(out)...)

			if out.LastEvaluatedBackupArn == nil {
				break
			}

			if pages == 1 && len(out.BackupSummaries) != 2 {
				t.Fatalf("first page holds %d backups, want 2", len(out.BackupSummaries))
			}

			input.ExclusiveStartBackupArn = out.LastEvaluatedBackupArn
		}

		sort.Strings(arns)

		if pages != 2 || !slices.Equal(got, arns) {
			t.Fatalf("paged %d pages and got %v, want 2 pages and %v", pages, got, arns)
		}
	})

	t.Run("time_range", func(t *testing.T) {
		desc, err := client.DescribeBackup(ctx, &dynamodb.DescribeBackupInput{BackupArn: aws.String(otherArn)})
		if err != nil {
			t.Fatal(err)
		}

		created := desc.BackupDescription.BackupDetails.BackupCreationDateTime

		// The lower bound is inclusive and the upper bound exclusive.
		if got := arnsOf(list(t, &dynamodb.ListBackupsInput{TableName: aws.String(tableB), TimeRangeLowerBound: created})); len(got) != 1 {
			t.Fatalf("lower bound == creation time selected %v, want the backup", got)
		}

		if got := arnsOf(list(t, &dynamodb.ListBackupsInput{TableName: aws.String(tableB), TimeRangeUpperBound: created})); len(got) != 0 {
			t.Fatalf("upper bound == creation time selected %v, want none", got)
		}

		later := created.Add(time.Second)
		if got := arnsOf(list(t, &dynamodb.ListBackupsInput{TableName: aws.String(tableB), TimeRangeLowerBound: &later})); len(got) != 0 {
			t.Fatalf("lower bound after creation selected %v, want none", got)
		}

		_, err = client.ListBackups(ctx, &dynamodb.ListBackupsInput{
			TableName: aws.String(tableB), TimeRangeLowerBound: &later, TimeRangeUpperBound: created,
		})
		if code := dynamoDBErrorCode(t, err); code != "ValidationException" {
			t.Fatalf("inverted time range = %s, want ValidationException", code)
		}
	})

	t.Run("backup_type", func(t *testing.T) {
		for _, tt := range []struct {
			filter types.BackupTypeFilter
			want   int
		}{
			{types.BackupTypeFilterUser, 1},
			{types.BackupTypeFilterAll, 1},
			{types.BackupTypeFilterSystem, 0},
			{types.BackupTypeFilterAwsBackup, 0},
		} {
			got := arnsOf(list(t, &dynamodb.ListBackupsInput{TableName: aws.String(tableB), BackupType: tt.filter}))
			if len(got) != tt.want {
				t.Errorf("BackupType %s selected %d backups, want %d", tt.filter, len(got), tt.want)
			}
		}
	})

	t.Run("invalid_limit", func(t *testing.T) {
		_, err := client.ListBackups(ctx, &dynamodb.ListBackupsInput{Limit: aws.Int32(101)})
		if code := dynamoDBErrorCode(t, err); code != "ValidationException" {
			t.Fatalf("Limit 101 = %s, want ValidationException", code)
		}
	})
}

func TestDynamoDB_BackupErrors(t *testing.T) {
	client := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-backup-errors"

	createSimpleStringKeyTable(t, client, tableName)

	wellFormedMissing := "arn:aws:dynamodb:us-east-1:000000000000:table/" + tableName + "/backup/01700000000000-abcdef01"

	tests := []struct {
		name string
		call func() error
		want string
	}{
		{"create_missing_table", func() error {
			_, err := client.CreateBackup(ctx, &dynamodb.CreateBackupInput{TableName: aws.String("no-such-table"), BackupName: aws.String("snap")})

			return err
		}, "TableNotFoundException"},
		{"create_short_backup_name", func() error {
			_, err := client.CreateBackup(ctx, &dynamodb.CreateBackupInput{TableName: aws.String(tableName), BackupName: aws.String("ab")})

			return err
		}, "ValidationException"},
		{"create_invalid_backup_name", func() error {
			_, err := client.CreateBackup(ctx, &dynamodb.CreateBackupInput{TableName: aws.String(tableName), BackupName: aws.String("bad name!")})

			return err
		}, "ValidationException"},
		{"describe_not_found", func() error {
			_, err := client.DescribeBackup(ctx, &dynamodb.DescribeBackupInput{BackupArn: aws.String(wellFormedMissing)})

			return err
		}, "BackupNotFoundException"},
		{"describe_malformed_arn", func() error {
			_, err := client.DescribeBackup(ctx, &dynamodb.DescribeBackupInput{BackupArn: aws.String("arn:aws:dynamodb:us-east-1:000000000000:table/x/not-a-backup-arn")})

			return err
		}, "ValidationException"},
		{"delete_not_found", func() error {
			_, err := client.DeleteBackup(ctx, &dynamodb.DeleteBackupInput{BackupArn: aws.String(wellFormedMissing)})

			return err
		}, "BackupNotFoundException"},
		{"restore_not_found", func() error {
			_, err := client.RestoreTableFromBackup(ctx, &dynamodb.RestoreTableFromBackupInput{
				TargetTableName: aws.String("test-backup-errors-restore"), BackupArn: aws.String(wellFormedMissing),
			})

			return err
		}, "BackupNotFoundException"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code := dynamoDBErrorCode(t, tt.call()); code != tt.want {
				t.Fatalf("error code = %s, want %s", code, tt.want)
			}
		})
	}
}

func TestDynamoDB_DescribeEndpoints(t *testing.T) {
	client := newDynamoDBClient(t)

	out, err := client.DescribeEndpoints(t.Context(), &dynamodb.DescribeEndpointsInput{})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Endpoints) != 1 {
		t.Fatalf("Endpoints = %v, want exactly one", out.Endpoints)
	}

	// The address is the host and port kumo is served at, without a scheme.
	endpoint, err := url.Parse(testEndpoint())
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(out.Endpoints[0].Address); got != endpoint.Host {
		t.Fatalf("Address = %q, want %q", got, endpoint.Host)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Address")).Assert(t.Name(), out)
}

func TestDynamoDB_DescribeTableReplicaAutoScaling(t *testing.T) {
	client := newDynamoDBClient(t)
	tableName := "test-replica-auto-scaling"

	createSimpleStringKeyTable(t, client, tableName)

	// kumo has no global tables, so neither an existing regional table nor a
	// missing one has replicas whose auto scaling could be described.
	for _, name := range []string{tableName, "test-replica-auto-scaling-missing"} {
		_, err := client.DescribeTableReplicaAutoScaling(t.Context(), &dynamodb.DescribeTableReplicaAutoScalingInput{
			TableName: aws.String(name),
		})

		golden.New(t).Assert(t.Name()+"_"+name, dynamoDBErrorSummary(t, err))
	}
}
