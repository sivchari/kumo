package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

const (
	testIndexKey    = "g"
	testGlobalIndex = "by-g"
)

// newIndexedKeyStorage returns a storage with a table keyed by a string that
// has a global index on a binary attribute.
func newIndexedKeyStorage(t *testing.T) *MemoryStorage {
	t.Helper()

	s := NewMemoryStorage("http://localhost:4566")

	t.Cleanup(func() { _ = s.Close() })

	_, err := s.CreateTable(t.Context(), &CreateTableRequest{
		TableName: testKeyTable,
		KeySchema: []KeySchemaElement{{AttributeName: testKeyHash, KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: testKeyHash, AttributeType: "S"},
			{AttributeName: testIndexKey, AttributeType: "B"},
		},
		GlobalSecondaryIndexes: []GlobalSecondaryIndex{{
			IndexName: testGlobalIndex,
			KeySchema: []KeySchemaElement{{AttributeName: testIndexKey, KeyType: keyTypeHash}},
		}},
	})
	if err != nil {
		t.Fatalf("CreateTable() error = %v", err)
	}

	return s
}

func emptyStringKey() Item { return Item{testKeyHash: {S: new("")}} }

func emptyBinaryIndexKeyItem() Item {
	return Item{testKeyHash: {S: new("a")}, testIndexKey: {B: []byte{}}}
}

// emptyKeyCase is a request that must be refused without writing anything.
type emptyKeyCase struct {
	name string
	op   func(context.Context, *MemoryStorage) error
	want string
}

func runEmptyKeyCases(t *testing.T, tests []emptyKeyCase) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newIndexedKeyStorage(t)
			err := tt.op(t.Context(), s)

			var tErr *TableError
			if !errors.As(err, &tErr) || tErr.Code != errCodeValidation || tErr.Message != tt.want {
				t.Errorf("error = %v, want ValidationException %q", err, tt.want)
			}

			if got := len(s.Tables[testKeyTable].Items); got != 0 {
				t.Errorf("table holds %d items, want none", got)
			}
		})
	}
}

func TestMemoryStorage_EmptyTableKeyIsRejected(t *testing.T) {
	t.Parallel()

	want := fmt.Sprintf(msgEmptyKey, "string", testKeyHash)

	runEmptyKeyCases(t, []emptyKeyCase{
		{"PutItem key", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.PutItem(ctx, testKeyTable, emptyStringKey(), false, ConditionInput{})

			return err
		}, want},
		{"GetItem", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.GetItem(ctx, testKeyTable, emptyStringKey())

			return err
		}, want},
		{"DeleteItem", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.DeleteItem(ctx, testKeyTable, emptyStringKey(), false, ConditionInput{})

			return err
		}, want},
		{"UpdateItem key", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.UpdateItem(ctx, testKeyTable, emptyStringKey(), "", nil, nil, "", ConditionInput{})

			return err
		}, want},
		// The valid request before the invalid one is not applied either.
		{"BatchWriteItem", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.BatchWriteItem(ctx, map[string][]WriteRequest{testKeyTable: {
				{PutRequest: &BatchPutRequest{Item: Item{testKeyHash: {S: new("a")}}}},
				{PutRequest: &BatchPutRequest{Item: emptyStringKey()}},
			}})

			return err
		}, want},
		{"TransactWriteItems", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.TransactWriteItems(ctx, []TransactWriteItem{
				{Delete: &TransactDelete{TableName: testKeyTable, Key: emptyStringKey()}},
			})

			return err
		}, want},
	})
}

func TestMemoryStorage_EmptyIndexKeyIsRejected(t *testing.T) {
	t.Parallel()

	written := fmt.Sprintf(msgEmptyIndexKey, "binary", testGlobalIndex, testIndexKey)
	updated := fmt.Sprintf(msgEmptyUpdatedIndexKey, "binary")
	setIndexKey := map[string]AttributeValue{testExprVal: {B: []byte{}}}
	key := func() Item { return Item{testKeyHash: {S: new("a")}} }

	runEmptyKeyCases(t, []emptyKeyCase{
		{"PutItem index key", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.PutItem(ctx, testKeyTable, emptyBinaryIndexKeyItem(), false, ConditionInput{})

			return err
		}, written},
		{"BatchWriteItem", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.BatchWriteItem(ctx, map[string][]WriteRequest{testKeyTable: {
				{PutRequest: &BatchPutRequest{Item: key()}},
				{PutRequest: &BatchPutRequest{Item: emptyBinaryIndexKeyItem()}},
			}})

			return err
		}, written},
		{"TransactWriteItems Put", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.TransactWriteItems(ctx, []TransactWriteItem{
				{Put: &TransactPut{TableName: testKeyTable, Item: emptyBinaryIndexKeyItem()}},
			})

			return err
		}, written},
		{"UpdateItem index key", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.UpdateItem(ctx, testKeyTable, key(),
				"SET #g = :val", map[string]string{"#g": testIndexKey}, setIndexKey, "", ConditionInput{})

			return err
		}, updated},
		{"TransactWriteItems Update", func(ctx context.Context, s *MemoryStorage) error {
			_, err := s.TransactWriteItems(ctx, []TransactWriteItem{{Update: &TransactUpdate{
				TableName: testKeyTable, Key: key(),
				UpdateExpression: "SET g = :val", ExpressionAttributeValues: setIndexKey,
			}}})

			return err
		}, updated},
	})
}

// An earlier version could save an item with an empty index key.
func TestMemoryStorage_UpdatesItemWithSavedEmptyIndexKey(t *testing.T) {
	t.Parallel()

	s := newIndexedKeyStorage(t)
	table := s.Tables[testKeyTable]
	key := Item{testKeyHash: {S: new("a")}}
	table.Items[s.serializeKey(table.Table, key)] = emptyBinaryIndexKeyItem()

	for _, expr := range []string{"SET v = :val", "REMOVE g"} {
		values := map[string]AttributeValue{testExprVal: {S: new("x")}}

		if _, err := s.UpdateItem(t.Context(), testKeyTable, key, expr, nil, values, "", ConditionInput{}); err != nil {
			t.Errorf("UpdateItem(%q) error = %v", expr, err)
		}
	}
}

func TestValidateImportedItem_EmptyKeyValues(t *testing.T) {
	t.Parallel()

	s := newIndexedKeyStorage(t)
	table := s.Tables[testKeyTable].Table

	for name, item := range map[string]Item{"key": emptyStringKey(), "index key": emptyBinaryIndexKeyItem()} {
		if err := validateImportedItem(table, item); err == nil {
			t.Errorf("%s: validateImportedItem() error = nil, want an error", name)
		}
	}
}
