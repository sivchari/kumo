package dynamodb

import (
	"context"
	"testing"
)

//nolint:funlen // Test function exercises multiple Query scenarios.
func TestQueryKeyConditionExpression(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "test-query-keycond",
		KeySchema: []KeySchemaElement{
			{AttributeName: "PK", KeyType: keyTypeHash},
			{AttributeName: "SK", KeyType: keyTypeRange},
		},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: "PK", AttributeType: "S"},
			{AttributeName: "SK", AttributeType: "S"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Insert items with different SK values.
	items := []Item{
		{"PK": {S: new("tenant1")}, "SK": {S: new("100")}},
		{"PK": {S: new("tenant1")}, "SK": {S: new("200")}},
		{"PK": {S: new("tenant1")}, "SK": {S: new("300")}},
		{"PK": {S: new("tenant1")}, "SK": {S: new("400")}},
		{"PK": {S: new("tenant2")}, "SK": {S: new("100")}},
	}
	for _, item := range items {
		if _, err := s.PutItem(ctx, "test-query-keycond", item, false, ConditionInput{}); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("SK >= :val filters range key", func(t *testing.T) {
		t.Parallel()

		results, _, _, err := s.Query(ctx, "test-query-keycond", "",
			"PK = :pk AND SK >= :sk",
			"",
			nil,
			map[string]AttributeValue{
				testExprPK: {S: new("tenant1")},
				":sk":      {S: new("200")},
			},
			0, nil, true)
		if err != nil {
			t.Fatal(err)
		}

		if len(results) != 3 {
			t.Errorf("got %d results, want 3 (SK >= 200 should match 200, 300, 400)", len(results))
		}
	})

	t.Run("SK > :val filters range key", func(t *testing.T) {
		t.Parallel()

		results, _, _, err := s.Query(ctx, "test-query-keycond", "",
			"PK = :pk AND SK > :sk",
			"",
			nil,
			map[string]AttributeValue{
				testExprPK: {S: new("tenant1")},
				":sk":      {S: new("200")},
			},
			0, nil, true)
		if err != nil {
			t.Fatal(err)
		}

		if len(results) != 2 {
			t.Errorf("got %d results, want 2 (SK > 200 should match 300, 400)", len(results))
		}
	})

	t.Run("SK BETWEEN :lo AND :hi filters range key", func(t *testing.T) {
		t.Parallel()

		results, _, _, err := s.Query(ctx, "test-query-keycond", "",
			"PK = :pk AND SK BETWEEN :lo AND :hi",
			"",
			nil,
			map[string]AttributeValue{
				testExprPK: {S: new("tenant1")},
				":lo":      {S: new("200")},
				":hi":      {S: new("300")},
			},
			0, nil, true)
		if err != nil {
			t.Fatal(err)
		}

		if len(results) != 2 {
			t.Errorf("got %d results, want 2 (SK BETWEEN 200 AND 300 should match 200, 300)", len(results))
		}
	})

	t.Run("partition key only returns all items for that key", func(t *testing.T) {
		t.Parallel()

		results, _, _, err := s.Query(ctx, "test-query-keycond", "",
			"PK = :pk",
			"",
			nil,
			map[string]AttributeValue{
				testExprPK: {S: new("tenant1")},
			},
			0, nil, true)
		if err != nil {
			t.Fatal(err)
		}

		if len(results) != 4 {
			t.Errorf("got %d results, want 4 (all tenant1 items)", len(results))
		}
	})
}

//nolint:funlen // Test function with setup and multiple subtests.
func TestDeleteItemReturnValues(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "test-delete-return",
		KeySchema: []KeySchemaElement{
			{AttributeName: "PK", KeyType: keyTypeHash},
			{AttributeName: "SK", KeyType: keyTypeRange},
		},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: "PK", AttributeType: "S"},
			{AttributeName: "SK", AttributeType: "S"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Insert an item.
	_, err = s.PutItem(ctx, "test-delete-return", Item{
		"PK":   {S: new("pk1")},
		"SK":   {S: new("sk1")},
		"Data": {S: new("value")},
	}, false, ConditionInput{})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("DeleteItem with ALL_OLD returns old item", func(t *testing.T) {
		t.Parallel()

		oldItem, err := s.DeleteItem(ctx, "test-delete-return",
			Item{"PK": {S: new("pk1")}, "SK": {S: new("sk1")}},
			true, // returnOld = true (ALL_OLD)
			ConditionInput{},
		)
		if err != nil {
			t.Fatal(err)
		}

		if oldItem == nil {
			t.Fatal("oldItem should not be nil when item existed")
		}

		if oldItem["Data"].S == nil || *oldItem["Data"].S != "value" {
			t.Errorf("oldItem[Data] = %v, want value", oldItem["Data"])
		}
	})

	t.Run("DeleteItem non-existent returns nil", func(t *testing.T) {
		t.Parallel()

		oldItem, err := s.DeleteItem(ctx, "test-delete-return",
			Item{"PK": {S: new("pk1")}, "SK": {S: new("sk-nonexist")}},
			true,
			ConditionInput{},
		)
		if err != nil {
			t.Fatal(err)
		}

		if oldItem != nil {
			t.Errorf("oldItem should be nil for non-existent item, got %v", oldItem)
		}
	})
}

func TestQueryBinaryPartitionKey(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "query-binary",
		KeySchema: []KeySchemaElement{
			{AttributeName: "PK", KeyType: keyTypeHash},
			{AttributeName: "SK", KeyType: keyTypeRange},
		},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: "PK", AttributeType: "B"},
			{AttributeName: "SK", AttributeType: "S"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, item := range []Item{
		{"PK": {B: []byte{1, 2}}, "SK": {S: new("1")}},
		{"PK": {B: []byte{1, 2}}, "SK": {S: new("2")}},
		{"PK": {B: []byte{3}}, "SK": {S: new("1")}},
	} {
		if _, err := s.PutItem(ctx, "query-binary", item, false, ConditionInput{}); err != nil {
			t.Fatal(err)
		}
	}

	values := map[string]AttributeValue{testExprPK: {B: []byte{1, 2}}}

	items, lastKey, _, err := s.Query(ctx, "query-binary", "", "PK = :pk", "", nil, values, 1, nil, true)
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 1 || lastKey == nil {
		t.Fatalf("got %d items and last key %v, want 1 item and a last key", len(items), lastKey)
	}

	// The second page starts from the binary key.
	items, _, _, err = s.Query(ctx, "query-binary", "", "PK = :pk", "", nil, values, 0, lastKey, true)
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 1 || *items[0]["SK"].S != "2" {
		t.Fatalf("got items %v, want the one with SK 2", items)
	}
}

func TestQueryNamePlaceholderPrefix(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "query-names",
		KeySchema: []KeySchemaElement{
			{AttributeName: "PK", KeyType: keyTypeHash},
			{AttributeName: "SK", KeyType: keyTypeRange},
		},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: "PK", AttributeType: "S"},
			{AttributeName: "SK", AttributeType: "S"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.PutItem(ctx, "query-names", Item{"PK": {S: new("a")}, "SK": {S: new("1")}}, false, ConditionInput{}); err != nil {
		t.Fatal(err)
	}

	for range 20 {
		items, _, _, err := s.Query(ctx, "query-names", "", "#n1 = :pk AND #n10 = :sortVal", "",
			map[string]string{"#n1": "PK", "#n10": "SK"},
			map[string]AttributeValue{testExprPK: {S: new("a")}, ":sortVal": {S: new("1")}},
			0, nil, true)
		if err != nil {
			t.Fatal(err)
		}

		if len(items) != 1 {
			t.Fatalf("got %d items, want 1", len(items))
		}
	}
}
