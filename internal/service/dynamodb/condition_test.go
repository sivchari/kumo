package dynamodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const (
	testExprMapEquals       = "m = :m"
	testTableAccounts       = "accounts"
	testTableUsers          = "users"
	testAttrName            = "name"
	testAttrStatus          = "status"
	testAttrVersion         = "version"
	testAttrBalance         = "balance"
	testAttrAge             = "age"
	testAttrTags            = "tags"
	testAttrItems           = "items"
	testAttrOther           = "other"
	testAttrCounter         = "Counter"
	testExprPK              = ":pk"
	testExprNew             = ":new"
	testExprCur             = ":cur"
	testExprMin             = ":min"
	testExprExpected        = ":expected"
	testExprVal             = ":val"
	testExprIncr            = ":incr"
	testExprZero            = ":zero"
	testExprHashCount       = "#count"
	testCondAttrNotExistsPK = "attribute_not_exists(pk)"
	testCondAttrNotExistsID = "attribute_not_exists(id)"
	testCondSizeItemsGTMin  = "size(items) > :min"
	testCondAttrTypeNameT   = "attribute_type(name, :t)"
)

//nolint:cyclop,funlen // Test function exercises multiple storage operations sequentially.
func TestConditionThroughStorage(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "test",
		KeySchema: []KeySchemaElement{
			{AttributeName: "pk", KeyType: keyTypeHash},
		},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: "pk", AttributeType: "S"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// PutItem with attribute_not_exists should succeed on new item.
	_, err = s.PutItem(ctx, "test", Item{
		"pk":            {S: new("1")},
		testAttrVersion: {N: new("1")},
		testAttrStatus:  {S: new("active")},
	}, false, ConditionInput{Expression: testCondAttrNotExistsPK})
	if err != nil {
		t.Fatalf("first put should succeed: %v", err)
	}

	// PutItem with attribute_not_exists should fail on existing item.
	_, err = s.PutItem(ctx, "test", Item{
		"pk":            {S: new("1")},
		testAttrVersion: {N: new("99")},
	}, false, ConditionInput{Expression: testCondAttrNotExistsPK})
	if err == nil {
		t.Fatal("second put should fail")
	}

	var tErr *TableError
	if !errors.As(err, &tErr) || tErr.Code != ErrCodeConditionalCheckFailed {
		t.Fatalf("expected ConditionalCheckFailedException, got: %v", err)
	}

	// Verify original item preserved.
	item, err := s.GetItem(ctx, "test", Item{"pk": {S: new("1")}})
	if err != nil {
		t.Fatal(err)
	}

	if item[testAttrVersion].N == nil || *item[testAttrVersion].N != "1" {
		t.Fatalf("version should be 1, got: %v", item[testAttrVersion])
	}

	// UpdateItem with version check (optimistic locking).
	_, err = s.UpdateItem(ctx, "test", Item{"pk": {S: new("1")}},
		"SET version = :new", nil,
		map[string]AttributeValue{
			testExprCur: {N: new("1")},
			testExprNew: {N: new("2")},
		},
		ReturnValuesAllNew,
		ConditionInput{
			Expression: "version = :cur",
			ExprValues: map[string]AttributeValue{testExprCur: {N: new("1")}},
		},
	)
	if err != nil {
		t.Fatalf("update with correct version should succeed: %v", err)
	}

	// UpdateItem with stale version should fail.
	_, err = s.UpdateItem(ctx, "test", Item{"pk": {S: new("1")}},
		"SET version = :new", nil,
		map[string]AttributeValue{
			testExprCur: {N: new("1")},
			testExprNew: {N: new("3")},
		},
		"",
		ConditionInput{
			Expression: "version = :cur",
			ExprValues: map[string]AttributeValue{testExprCur: {N: new("1")}},
		},
	)
	if err == nil {
		t.Fatal("update with stale version should fail")
	}

	// Comparison operators: version >= 2 should pass.
	_, err = s.UpdateItem(ctx, "test", Item{"pk": {S: new("1")}},
		"SET version = :new", nil,
		map[string]AttributeValue{
			testExprNew: {N: new("3")},
		},
		ReturnValuesAllNew,
		ConditionInput{
			Expression: "version >= :min",
			ExprValues: map[string]AttributeValue{testExprMin: {N: new("2")}},
		},
	)
	if err != nil {
		t.Fatalf("update with version >= 2 should succeed: %v", err)
	}

	// Comparison: version < 2 should fail (version is now 3).
	_, err = s.UpdateItem(ctx, "test", Item{"pk": {S: new("1")}},
		"SET version = :new", nil,
		map[string]AttributeValue{testExprNew: {N: new("4")}},
		"",
		ConditionInput{
			Expression: "version < :max",
			ExprValues: map[string]AttributeValue{":max": {N: new("2")}},
		},
	)
	if err == nil {
		t.Fatal("update with version < 2 should fail (version=3)")
	}

	// String comparison: status = "active" AND version > 1.
	_, err = s.UpdateItem(ctx, "test", Item{"pk": {S: new("1")}},
		"SET #s = :new_status", map[string]string{"#s": testAttrStatus},
		map[string]AttributeValue{":new_status": {S: new("done")}},
		ReturnValuesAllNew,
		ConditionInput{
			Expression: "#s = :expected AND version > :min_ver",
			ExprNames:  map[string]string{"#s": testAttrStatus},
			ExprValues: map[string]AttributeValue{
				testExprExpected: {S: new("active")},
				":min_ver":       {N: new("1")},
			},
		},
	)
	if err != nil {
		t.Fatalf("compound condition should succeed: %v", err)
	}

	// DeleteItem with wrong condition should fail.
	_, err = s.DeleteItem(ctx, "test", Item{"pk": {S: new("1")}}, false, ConditionInput{
		Expression: "status = :expected",
		ExprValues: map[string]AttributeValue{testExprExpected: {S: new("active")}},
	})
	if err == nil {
		t.Fatal("delete with wrong status should fail (status=done)")
	}

	// DeleteItem with correct condition should succeed.
	_, err = s.DeleteItem(ctx, "test", Item{"pk": {S: new("1")}}, false, ConditionInput{
		Expression: "status = :expected",
		ExprValues: map[string]AttributeValue{testExprExpected: {S: new("done")}},
	})
	if err != nil {
		t.Fatalf("delete with correct status should succeed: %v", err)
	}

	// Verify deleted.
	item, err = s.GetItem(ctx, "test", Item{"pk": {S: new("1")}})
	if err != nil {
		t.Fatal(err)
	}

	if item != nil {
		t.Fatalf("item should be deleted, got: %v", item)
	}
}

//nolint:cyclop,funlen // Test function exercises multiple transaction operations sequentially.
func TestTransactWriteItems(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName:            testTableAccounts,
		KeySchema:            []KeySchemaElement{{AttributeName: "id", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "id", AttributeType: "S"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Successful transaction: put two items atomically.
	reasons, err := s.TransactWriteItems(ctx, []TransactWriteItem{
		{Put: &TransactPut{
			TableName:           testTableAccounts,
			Item:                Item{"id": {S: new("acc-1")}, testAttrBalance: {N: new("100")}},
			ConditionExpression: testCondAttrNotExistsID,
		}},
		{Put: &TransactPut{
			TableName:           testTableAccounts,
			Item:                Item{"id": {S: new("acc-2")}, testAttrBalance: {N: new("200")}},
			ConditionExpression: testCondAttrNotExistsID,
		}},
	})
	if err != nil {
		t.Fatalf("transaction should succeed: %v", err)
	}

	if reasons != nil {
		t.Fatalf("expected no cancellation reasons, got: %v", reasons)
	}

	// Verify both items exist.
	item1, _ := s.GetItem(ctx, testTableAccounts, Item{"id": {S: new("acc-1")}})
	item2, _ := s.GetItem(ctx, testTableAccounts, Item{"id": {S: new("acc-2")}})

	if item1 == nil || item2 == nil {
		t.Fatal("both items should exist after transaction")
	}

	// Failed transaction: second put has condition that fails.
	reasons, err = s.TransactWriteItems(ctx, []TransactWriteItem{
		{Put: &TransactPut{
			TableName:           testTableAccounts,
			Item:                Item{"id": {S: new("acc-3")}, testAttrBalance: {N: new("300")}},
			ConditionExpression: testCondAttrNotExistsID,
		}},
		{Put: &TransactPut{
			TableName:           testTableAccounts,
			Item:                Item{"id": {S: new("acc-1")}, testAttrBalance: {N: new("999")}},
			ConditionExpression: testCondAttrNotExistsID, // Fails: acc-1 already exists.
		}},
	})

	var tErr *TableError
	if !errors.As(err, &tErr) || tErr.Code != errCodeTransactionCanceled {
		t.Fatalf("expected TransactionCanceledException, got: %v", err)
	}

	// Verify reasons: first should be None, second should be ConditionalCheckFailed.
	if reasons[0].Code != "None" {
		t.Fatalf("first reason should be None, got: %s", reasons[0].Code)
	}

	if reasons[1].Code != "ConditionalCheckFailed" {
		t.Fatalf("second reason should be ConditionalCheckFailed, got: %s", reasons[1].Code)
	}

	// Verify acc-3 was NOT created (all-or-nothing).
	item3, _ := s.GetItem(ctx, testTableAccounts, Item{"id": {S: new("acc-3")}})
	if item3 != nil {
		t.Fatal("acc-3 should not exist after failed transaction")
	}

	// Transaction with Update and ConditionCheck.
	_, err = s.TransactWriteItems(ctx, []TransactWriteItem{
		{Update: &TransactUpdate{
			TableName:        testTableAccounts,
			Key:              Item{"id": {S: new("acc-1")}},
			UpdateExpression: "SET balance = :new",
			ExpressionAttributeValues: map[string]AttributeValue{
				testExprNew: {N: new("150")},
			},
		}},
		{ConditionCheck: &TransactConditionCheck{
			TableName:           testTableAccounts,
			Key:                 Item{"id": {S: new("acc-2")}},
			ConditionExpression: "attribute_exists(id)",
		}},
	})
	if err != nil {
		t.Fatalf("update+conditioncheck transaction should succeed: %v", err)
	}

	// Verify acc-1 balance updated.
	item1, _ = s.GetItem(ctx, testTableAccounts, Item{"id": {S: new("acc-1")}})
	if item1[testAttrBalance].N == nil || *item1[testAttrBalance].N != "150" {
		t.Fatalf("acc-1 balance should be 150, got: %v", item1[testAttrBalance])
	}

	// Transaction with Delete.
	_, err = s.TransactWriteItems(ctx, []TransactWriteItem{
		{Delete: &TransactDelete{
			TableName: testTableAccounts,
			Key:       Item{"id": {S: new("acc-2")}},
		}},
	})
	if err != nil {
		t.Fatalf("delete transaction should succeed: %v", err)
	}

	item2, _ = s.GetItem(ctx, testTableAccounts, Item{"id": {S: new("acc-2")}})
	if item2 != nil {
		t.Fatal("acc-2 should be deleted")
	}
}

func TestTransactGetItems(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName:            testTableUsers,
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Insert items.
	for _, id := range []string{"u1", "u2", "u3"} {
		_, err = s.PutItem(ctx, testTableUsers, Item{"pk": {S: new(id)}, testAttrName: {S: new("User-" + id)}}, false, ConditionInput{})
		if err != nil {
			t.Fatal(err)
		}
	}

	// TransactGetItems: get u1 and u3 (skip u2).
	items, err := s.TransactGetItems(ctx, []TransactGetItem{
		{Get: &TransactGet{TableName: testTableUsers, Key: Item{"pk": {S: new("u1")}}}},
		{Get: &TransactGet{TableName: testTableUsers, Key: Item{"pk": {S: new("u3")}}}},
		{Get: &TransactGet{TableName: testTableUsers, Key: Item{"pk": {S: new("missing")}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 3 {
		t.Fatalf("expected 3 results, got %d", len(items))
	}

	if items[0] == nil || *items[0][testAttrName].S != "User-u1" {
		t.Fatalf("first item should be u1, got: %v", items[0])
	}

	if items[1] == nil || *items[1][testAttrName].S != "User-u3" {
		t.Fatalf("second item should be u3, got: %v", items[1])
	}

	if items[2] != nil {
		t.Fatalf("third item should be nil (not found), got: %v", items[2])
	}
}

//nolint:funlen // Table-driven test with comprehensive condition expression coverage.
func TestEvaluateCondition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		item    Item
		cond    ConditionInput
		want    bool
		wantErr bool
	}{
		{
			name: "empty expression returns true",
			item: Item{"pk": {S: new("1")}},
			cond: ConditionInput{},
			want: true,
		},
		{
			name: "attribute_exists succeeds when attribute present",
			item: Item{"pk": {S: new("1")}, testAttrName: {S: new("Alice")}},
			cond: ConditionInput{
				Expression: "attribute_exists(name)",
			},
			want: true,
		},
		{
			name: "attribute_exists fails when attribute missing",
			item: Item{"pk": {S: new("1")}},
			cond: ConditionInput{
				Expression: "attribute_exists(name)",
			},
			want: false,
		},
		{
			name: "attribute_not_exists succeeds when attribute missing",
			item: Item{"pk": {S: new("1")}},
			cond: ConditionInput{
				Expression: "attribute_not_exists(name)",
			},
			want: true,
		},
		{
			name: "attribute_not_exists on nil item (new item)",
			item: nil,
			cond: ConditionInput{
				Expression: testCondAttrNotExistsPK,
			},
			want: true,
		},
		{
			name: "attribute_not_exists fails when attribute present",
			item: Item{"pk": {S: new("1")}, testAttrName: {S: new("Alice")}},
			cond: ConditionInput{
				Expression: "attribute_not_exists(name)",
			},
			want: false,
		},
		{
			name: "string equality",
			item: Item{"pk": {S: new("1")}, testAttrStatus: {S: new("active")}},
			cond: ConditionInput{
				Expression: "status = :val",
				ExprValues: map[string]AttributeValue{
					testExprVal: {S: new("active")},
				},
			},
			want: true,
		},
		{
			name: "string inequality",
			item: Item{"pk": {S: new("1")}, testAttrStatus: {S: new("active")}},
			cond: ConditionInput{
				Expression: "status <> :val",
				ExprValues: map[string]AttributeValue{
					testExprVal: {S: new("inactive")},
				},
			},
			want: true,
		},
		{
			name: "number comparison less than",
			item: Item{"pk": {S: new("1")}, testAttrAge: {N: new("25")}},
			cond: ConditionInput{
				Expression: "age < :val",
				ExprValues: map[string]AttributeValue{
					testExprVal: {N: new("30")},
				},
			},
			want: true,
		},
		{
			name: "number comparison greater equal",
			item: Item{"pk": {S: new("1")}, testAttrAge: {N: new("25")}},
			cond: ConditionInput{
				Expression: "age >= :val",
				ExprValues: map[string]AttributeValue{
					testExprVal: {N: new("25")},
				},
			},
			want: true,
		},
		{
			name: "AND both true",
			item: Item{"pk": {S: new("1")}, testAttrStatus: {S: new("active")}, testAttrAge: {N: new("25")}},
			cond: ConditionInput{
				Expression: "status = :status AND age >= :age",
				ExprValues: map[string]AttributeValue{
					":status": {S: new("active")},
					":age":    {N: new("20")},
				},
			},
			want: true,
		},
		{
			name: "AND left false",
			item: Item{"pk": {S: new("1")}, testAttrStatus: {S: new("inactive")}, testAttrAge: {N: new("25")}},
			cond: ConditionInput{
				Expression: "status = :status AND age >= :age",
				ExprValues: map[string]AttributeValue{
					":status": {S: new("active")},
					":age":    {N: new("20")},
				},
			},
			want: false,
		},
		{
			name: "OR one true",
			item: Item{"pk": {S: new("1")}, testAttrStatus: {S: new("inactive")}},
			cond: ConditionInput{
				Expression: "status = :s1 OR status = :s2",
				ExprValues: map[string]AttributeValue{
					":s1": {S: new("active")},
					":s2": {S: new("inactive")},
				},
			},
			want: true,
		},
		{
			name: "NOT expression",
			item: Item{"pk": {S: new("1")}, testAttrStatus: {S: new("active")}},
			cond: ConditionInput{
				Expression: "NOT status = :val",
				ExprValues: map[string]AttributeValue{
					testExprVal: {S: new("inactive")},
				},
			},
			want: true,
		},
		{
			name: "expression attribute names",
			item: Item{"pk": {S: new("1")}, testAttrStatus: {S: new("active")}},
			cond: ConditionInput{
				Expression: "#s = :val",
				ExprNames:  map[string]string{"#s": testAttrStatus},
				ExprValues: map[string]AttributeValue{
					testExprVal: {S: new("active")},
				},
			},
			want: true,
		},
		{
			name: "begins_with true",
			item: Item{"pk": {S: new("1")}, "email": {S: new("alice@example.com")}},
			cond: ConditionInput{
				Expression: "begins_with(email, :prefix)",
				ExprValues: map[string]AttributeValue{
					":prefix": {S: new("alice@")},
				},
			},
			want: true,
		},
		{
			name: "begins_with false",
			item: Item{"pk": {S: new("1")}, "email": {S: new("bob@example.com")}},
			cond: ConditionInput{
				Expression: "begins_with(email, :prefix)",
				ExprValues: map[string]AttributeValue{
					":prefix": {S: new("alice@")},
				},
			},
			want: false,
		},
		{
			name: "contains string",
			item: Item{"pk": {S: new("1")}, testAttrName: {S: new("Alice Smith")}},
			cond: ConditionInput{
				Expression: "contains(name, :sub)",
				ExprValues: map[string]AttributeValue{
					":sub": {S: new("Smith")},
				},
			},
			want: true,
		},
		{
			name: "contains string set",
			item: Item{"pk": {S: new("1")}, testAttrTags: {SS: []string{"golang", "rust", "python"}}},
			cond: ConditionInput{
				Expression: "contains(tags, :tag)",
				ExprValues: map[string]AttributeValue{
					":tag": {S: new("rust")},
				},
			},
			want: true,
		},
		{
			name: "contains string set missing",
			item: Item{"pk": {S: new("1")}, testAttrTags: {SS: []string{"golang", "rust"}}},
			cond: ConditionInput{
				Expression: "contains(tags, :tag)",
				ExprValues: map[string]AttributeValue{
					":tag": {S: new("java")},
				},
			},
			want: false,
		},
		{
			name: "contains list of maps",
			item: Item{"pk": {S: new("1")}, "filters": {L: []*AttributeValue{
				{M: map[string]*AttributeValue{"k": {S: new("dest")}, "v": {S: new("d-1")}}},
			}}},
			cond: ConditionInput{
				Expression: "contains(filters, :f)",
				ExprValues: map[string]AttributeValue{
					":f": {M: map[string]*AttributeValue{"k": {S: new("dest")}, "v": {S: new("d-1")}}},
				},
			},
			want: true,
		},
		{
			name: "contains list of lists",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{
				{L: []*AttributeValue{{S: new("a")}, {N: new("1")}}},
			}}},
			cond: ConditionInput{
				Expression: "contains(items, :l)",
				ExprValues: map[string]AttributeValue{
					":l": {L: []*AttributeValue{{S: new("a")}, {N: new("1")}}},
				},
			},
			want: true,
		},
		{
			name: "contains number compares by value",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{{N: new("1")}}}},
			cond: ConditionInput{
				Expression: "contains(items, :n)",
				ExprValues: map[string]AttributeValue{
					":n": {N: new("1.0")},
				},
			},
			want: true,
		},
		{
			name: "equal maps",
			item: Item{"pk": {S: new("1")}, "m": {M: map[string]*AttributeValue{"a": {N: new("1")}, "b": {SS: []string{"x", "y"}}}}},
			cond: ConditionInput{
				Expression: testExprMapEquals,
				ExprValues: map[string]AttributeValue{
					":m": {M: map[string]*AttributeValue{"a": {N: new("1")}, "b": {SS: []string{"y", "x"}}}},
				},
			},
			want: true,
		},
		{
			name: "not equal on equal maps",
			item: Item{"pk": {S: new("1")}, "m": {M: map[string]*AttributeValue{"a": {N: new("1")}}}},
			cond: ConditionInput{
				Expression: "m <> :m",
				ExprValues: map[string]AttributeValue{
					":m": {M: map[string]*AttributeValue{"a": {N: new("1")}}},
				},
			},
			want: false,
		},
		{
			name: "map subset is not equal",
			item: Item{"pk": {S: new("1")}, "m": {M: map[string]*AttributeValue{"a": {N: new("1")}}}},
			cond: ConditionInput{
				Expression: testExprMapEquals,
				ExprValues: map[string]AttributeValue{
					":m": {M: map[string]*AttributeValue{"a": {N: new("1")}, "b": {N: new("2")}}},
				},
			},
			want: false,
		},
		{
			name: "list order matters",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{{S: new("a")}, {S: new("b")}}}},
			cond: ConditionInput{
				Expression: "items = :l",
				ExprValues: map[string]AttributeValue{
					":l": {L: []*AttributeValue{{S: new("b")}, {S: new("a")}}},
				},
			},
			want: false,
		},
		{
			name: "equal binary",
			item: Item{"pk": {S: new("1")}, "b": {B: []byte{1, 2}}},
			cond: ConditionInput{
				Expression: "b = :b",
				ExprValues: map[string]AttributeValue{
					":b": {B: []byte{1, 2}},
				},
			},
			want: true,
		},
		{
			name: "binary ordered by bytes",
			item: Item{"pk": {S: new("1")}, "b": {B: []byte{1, 2}}},
			cond: ConditionInput{
				Expression: "b < :b",
				ExprValues: map[string]AttributeValue{
					":b": {B: []byte{1, 3}},
				},
			},
			want: true,
		},
		{
			name: "binary nested in map",
			item: Item{"pk": {S: new("1")}, "m": {M: map[string]*AttributeValue{"b": {B: []byte{1}}}}},
			cond: ConditionInput{
				Expression: testExprMapEquals,
				ExprValues: map[string]AttributeValue{
					":m": {M: map[string]*AttributeValue{"b": {B: []byte{1}}}},
				},
			},
			want: true,
		},
		{
			name: "contains binary in list",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{{B: []byte{1}}}}},
			cond: ConditionInput{
				Expression: "contains(items, :b)",
				ExprValues: map[string]AttributeValue{
					":b": {B: []byte{1}},
				},
			},
			want: true,
		},
		{
			name: "contains binary in binary set",
			item: Item{"pk": {S: new("1")}, "bs": {BS: [][]byte{{1}, {2}}}},
			cond: ConditionInput{
				Expression: "contains(bs, :b)",
				ExprValues: map[string]AttributeValue{
					":b": {B: []byte{2}},
				},
			},
			want: true,
		},
		{
			name: "binary sets ignore order",
			item: Item{"pk": {S: new("1")}, "bs": {BS: [][]byte{{1}, {2}}}},
			cond: ConditionInput{
				Expression: "bs = :bs",
				ExprValues: map[string]AttributeValue{
					":bs": {BS: [][]byte{{2}, {1}}},
				},
			},
			want: true,
		},
		{
			name: "38-digit numbers differing in the last digit",
			item: Item{"pk": {S: new("1")}, "n": {N: new("12345678901234567890123456789012345678")}},
			cond: ConditionInput{
				Expression: "n = :n",
				ExprValues: map[string]AttributeValue{
					":n": {N: new("12345678901234567890123456789012345679")},
				},
			},
			want: false,
		},
		{
			name: "38-digit numbers ordered exactly",
			item: Item{"pk": {S: new("1")}, "n": {N: new("12345678901234567890123456789012345678")}},
			cond: ConditionInput{
				Expression: "n < :n",
				ExprValues: map[string]AttributeValue{
					":n": {N: new("12345678901234567890123456789012345679")},
				},
			},
			want: true,
		},
		{
			name: "numbers equal across notations",
			item: Item{"pk": {S: new("1")}, "n": {N: new("100")}},
			cond: ConditionInput{
				Expression: "n = :n",
				ExprValues: map[string]AttributeValue{
					":n": {N: new("1E+2")},
				},
			},
			want: true,
		},
		{
			name: "number sets compare by value",
			item: Item{"pk": {S: new("1")}, "ns": {NS: []string{"1", "2.50"}}},
			cond: ConditionInput{
				Expression: "ns = :ns",
				ExprValues: map[string]AttributeValue{
					":ns": {NS: []string{"2.5", "1.0"}},
				},
			},
			want: true,
		},
		{
			name: "contains number in number set by value",
			item: Item{"pk": {S: new("1")}, "ns": {NS: []string{"1", "2"}}},
			cond: ConditionInput{
				Expression: "contains(ns, :n)",
				ExprValues: map[string]AttributeValue{
					":n": {N: new("1.0")},
				},
			},
			want: true,
		},
		{
			name: "string sets ignore order",
			item: Item{"pk": {S: new("1")}, "ss": {SS: []string{"a", "b"}}},
			cond: ConditionInput{
				Expression: "ss = :ss",
				ExprValues: map[string]AttributeValue{
					":ss": {SS: []string{"b", "a"}},
				},
			},
			want: true,
		},
		{
			name: "string sets of different size",
			item: Item{"pk": {S: new("1")}, "ss": {SS: []string{"a", "b"}}},
			cond: ConditionInput{
				Expression: "ss = :ss",
				ExprValues: map[string]AttributeValue{
					":ss": {SS: []string{"a"}},
				},
			},
			want: false,
		},
		{
			name: "ordering a list is false",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{{N: new("1")}}}},
			cond: ConditionInput{
				Expression: "items < :l",
				ExprValues: map[string]AttributeValue{
					":l": {L: []*AttributeValue{{N: new("2")}}},
				},
			},
			want: false,
		},
		{
			name: "ordering a map is false",
			item: Item{"pk": {S: new("1")}, "m": {M: map[string]*AttributeValue{"a": {N: new("2")}}}},
			cond: ConditionInput{
				Expression: "m > :m",
				ExprValues: map[string]AttributeValue{
					":m": {M: map[string]*AttributeValue{"a": {N: new("1")}}},
				},
			},
			want: false,
		},
		{
			name: "list never equals a set",
			item: Item{"pk": {S: new("1")}, "ss": {SS: []string{"a"}}},
			cond: ConditionInput{
				Expression: "ss = :l",
				ExprValues: map[string]AttributeValue{
					":l": {L: []*AttributeValue{{S: new("a")}}},
				},
			},
			want: false,
		},
		{
			name: "size comparison",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{{S: new("a")}, {S: new("b")}, {S: new("c")}}}},
			cond: ConditionInput{
				Expression: testCondSizeItemsGTMin,
				ExprValues: map[string]AttributeValue{
					testExprMin: {N: new("2")},
				},
			},
			want: true,
		},
		{
			name: "size comparison fails",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{{S: new("a")}}}},
			cond: ConditionInput{
				Expression: testCondSizeItemsGTMin,
				ExprValues: map[string]AttributeValue{
					testExprMin: {N: new("2")},
				},
			},
			want: false,
		},
		{
			name: "parenthesized expression",
			item: Item{"pk": {S: new("1")}, "a": {N: new("1")}, "b": {N: new("2")}},
			cond: ConditionInput{
				Expression: "(a = :v1) AND (b = :v2)",
				ExprValues: map[string]AttributeValue{
					":v1": {N: new("1")},
					":v2": {N: new("2")},
				},
			},
			want: true,
		},
		{
			name: "idempotency pattern: attribute_not_exists on pk",
			item: Item{"pk": {S: new("existing-id")}, "data": {S: new("value")}},
			cond: ConditionInput{
				Expression: testCondAttrNotExistsPK,
			},
			want: false,
		},
		{
			name: "nested path attribute_exists",
			item: Item{"pk": {S: new("1")}, "meta": {M: map[string]*AttributeValue{testAttrVersion: {N: new("1")}}}},
			cond: ConditionInput{
				Expression: "attribute_exists(meta.version)",
			},
			want: true,
		},
		{
			name: "attribute_type matches string",
			item: Item{"pk": {S: new("1")}, testAttrName: {S: new("Alice")}},
			cond: ConditionInput{
				Expression: testCondAttrTypeNameT,
				ExprValues: map[string]AttributeValue{":t": {S: new("S")}},
			},
			want: true,
		},
		{
			name: "attribute_type mismatch returns false",
			item: Item{"pk": {S: new("1")}, testAttrName: {S: new("Alice")}},
			cond: ConditionInput{
				Expression: testCondAttrTypeNameT,
				ExprValues: map[string]AttributeValue{":t": {S: new("N")}},
			},
			want: false,
		},
		{
			name: "attribute_type on list",
			item: Item{"pk": {S: new("1")}, testAttrTags: {L: []*AttributeValue{{S: new("a")}}}},
			cond: ConditionInput{
				Expression: "attribute_type(tags, :t)",
				ExprValues: map[string]AttributeValue{":t": {S: new("L")}},
			},
			want: true,
		},
		{
			name: "attribute_type on missing attribute returns false (no error)",
			item: Item{"pk": {S: new("1")}},
			cond: ConditionInput{
				Expression: testCondAttrTypeNameT,
				ExprValues: map[string]AttributeValue{":t": {S: new("S")}},
			},
			want: false,
		},
		{
			name: "attribute_type with non-string type operand errors",
			item: Item{"pk": {S: new("1")}, testAttrName: {S: new("Alice")}},
			cond: ConditionInput{
				Expression: testCondAttrTypeNameT,
				ExprValues: map[string]AttributeValue{":t": {N: new("1")}},
			},
			wantErr: true,
		},
		{
			name: "size on missing attribute returns false (no error)",
			item: Item{"pk": {S: new("1")}},
			cond: ConditionInput{
				Expression: testCondSizeItemsGTMin,
				ExprValues: map[string]AttributeValue{testExprMin: {N: new("2")}},
			},
			want: false,
		},
		{
			name: "size compared to attribute operand matches",
			item: Item{"pk": {S: new("1")}, testAttrItems: {L: []*AttributeValue{{S: new("a")}, {S: new("b")}}}, "minLen": {N: new("1")}},
			cond: ConditionInput{
				Expression: "size(items) > minLen",
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := evaluateCondition(tt.item, tt.cond)
			if (err != nil) != tt.wantErr {
				t.Errorf("evaluateCondition() error = %v, wantErr %v", err, tt.wantErr)

				return
			}

			if got != tt.want {
				t.Errorf("evaluateCondition() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEvaluateConditionEmptyCollectionsSurvivePersistence(t *testing.T) {
	t.Parallel()

	data, err := json.Marshal(Item{"l": {L: []*AttributeValue{}}, "m": {M: map[string]*AttributeValue{}}})
	if err != nil {
		t.Fatal(err)
	}

	var item Item
	if err := json.Unmarshal(data, &item); err != nil {
		t.Fatal(err)
	}

	got, err := evaluateCondition(item, ConditionInput{
		Expression: "l = :l AND m = :m",
		ExprValues: map[string]AttributeValue{
			":l": {L: []*AttributeValue{}},
			":m": {M: map[string]*AttributeValue{}},
		},
	})
	if err != nil || !got {
		t.Errorf("evaluateCondition() = %v, %v, want true after a JSON round trip; item=%s", got, err, data)
	}
}

//nolint:funlen // Table-driven test covering the IN operator cases.
func TestEvaluateConditionIn(t *testing.T) {
	t.Parallel()

	item := Item{
		"pk":           {S: new("1")},
		testAttrStatus: {S: new("running")},
		"count":        {N: new("5")},
		testAttrOther:  {S: new("running")},
	}

	tests := []struct {
		name    string
		expr    string
		values  map[string]AttributeValue
		want    bool
		wantErr bool
	}{
		{
			name:   "IN matches first operand",
			expr:   "status IN (:a, :b)",
			values: map[string]AttributeValue{":a": {S: new("running")}, ":b": {S: new("pending")}},
			want:   true,
		},
		{
			name:   "IN matches later operand",
			expr:   "status IN (:a, :b, :c)",
			values: map[string]AttributeValue{":a": {S: new("pending")}, ":b": {S: new("done")}, ":c": {S: new("running")}},
			want:   true,
		},
		{
			name:   "IN with no matching operand",
			expr:   "status IN (:a, :b)",
			values: map[string]AttributeValue{":a": {S: new("pending")}, ":b": {S: new("done")}},
			want:   false,
		},
		{
			name:   "IN with attribute path operand",
			expr:   "status IN (other)",
			values: nil,
			want:   true,
		},
		{
			name:   "IN with numeric operands",
			expr:   "count IN (:a, :b)",
			values: map[string]AttributeValue{":a": {N: new("3")}, ":b": {N: new("5")}},
			want:   true,
		},
		{
			name:   "lowercase in keyword",
			expr:   "status in (:a)",
			values: map[string]AttributeValue{":a": {S: new("running")}},
			want:   true,
		},
		{
			name:   "NOT IN composition",
			expr:   "NOT status IN (:a, :b)",
			values: map[string]AttributeValue{":a": {S: new("pending")}, ":b": {S: new("done")}},
			want:   true,
		},
		{
			name:   "IN combined with AND",
			expr:   "pk = :pk AND status IN (:a, :b)",
			values: map[string]AttributeValue{testExprPK: {S: new("1")}, ":a": {S: new("running")}, ":b": {S: new("done")}},
			want:   true,
		},
		{
			name:   "parenthesized IN in OR chain",
			expr:   "(status IN (:a)) OR count = :n",
			values: map[string]AttributeValue{":a": {S: new("done")}, ":n": {N: new("5")}},
			want:   true,
		},
		{
			name:    "IN without parenthesized list",
			expr:    "status IN :a",
			values:  map[string]AttributeValue{":a": {S: new("running")}},
			wantErr: true,
		},
		{
			name:    "IN with empty operand list",
			expr:    "status IN ()",
			values:  nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := evaluateCondition(item, ConditionInput{
				Expression: tt.expr,
				ExprValues: tt.values,
			})
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got result %v", tt.expr, got)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.expr, err)
			}

			if got != tt.want {
				t.Fatalf("evaluateCondition(%q) = %v, want %v", tt.expr, got, tt.want)
			}
		})
	}
}

func TestEvaluateConditionInOperandLimit(t *testing.T) {
	t.Parallel()

	item := Item{testAttrStatus: {S: new("running")}}

	// Build an IN list with one operand over the DynamoDB limit.
	operands := make([]string, 0, maxInOperands+1)
	values := make(map[string]AttributeValue, maxInOperands+1)

	for i := range maxInOperands + 1 {
		ph := fmt.Sprintf(":v%d", i)
		operands = append(operands, ph)
		values[ph] = AttributeValue{S: new(fmt.Sprintf("state%d", i))}
	}

	const want = "The IN operator is provided with too many operands; number of operands: 101"

	_, err := evaluateCondition(item, ConditionInput{
		Expression: "status IN (" + strings.Join(operands, ", ") + ")",
		ExprValues: values,
	})
	if err == nil || err.Error() != want {
		t.Fatalf("IN list with %d operands: err = %v, want %q", maxInOperands+1, err, want)
	}
}

// TestFilterExpressionFailsClosed verifies that Scan and Query reject an
// unparseable FilterExpression with ValidationException instead of silently
// matching every item (or none).
//
//nolint:funlen // Exercises the Scan and Query fail-closed paths sequentially.
func TestFilterExpressionFailsClosed(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "filter-test",
		KeySchema: []KeySchemaElement{
			{AttributeName: "pk", KeyType: keyTypeHash},
		},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: "pk", AttributeType: "S"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for i, status := range []string{"pending", "running", "done"} {
		_, err := s.PutItem(ctx, "filter-test", Item{
			"pk":           {S: new(fmt.Sprintf("%d", i))},
			testAttrStatus: {S: new(status)},
		}, false, ConditionInput{})
		if err != nil {
			t.Fatal(err)
		}
	}

	// IN now filters correctly on Scan.
	items, _, scanned, err := s.Scan(ctx, "filter-test", "#s IN (:a, :b)",
		map[string]string{"#s": testAttrStatus},
		map[string]AttributeValue{":a": {S: new("pending")}, ":b": {S: new("running")}},
		0, nil, nil, nil)
	if err != nil {
		t.Fatalf("scan with IN filter: %v", err)
	}

	if len(items) != 2 || scanned != 3 {
		t.Fatalf("expected 2 of 3 items to match IN filter, got %d of %d", len(items), scanned)
	}

	// An unparseable filter is a ValidationException, not match-all.
	items, _, scanned, err = s.Scan(ctx, "filter-test", "complete garbage !!!",
		nil, nil, 0, nil, nil, nil)

	var tErr *TableError
	if !errors.As(err, &tErr) || tErr.Code != errCodeValidation {
		t.Fatalf("expected ValidationException for invalid scan filter, got: %v", err)
	}

	if len(items) != 0 || scanned != 0 {
		t.Fatalf("invalid filter must not return results, got %d items (scanned %d)", len(items), scanned)
	}

	// Query takes the same path.
	queryItems, _, queryScanned, err := s.Query(ctx, "filter-test", "", "pk = :pk", "complete garbage !!!",
		nil, map[string]AttributeValue{testExprPK: {S: new("0")}}, 0, nil, true)

	if !errors.As(err, &tErr) || tErr.Code != errCodeValidation {
		t.Fatalf("expected ValidationException for invalid query filter, got: %v", err)
	}

	if len(queryItems) != 0 || queryScanned != 0 {
		t.Fatalf("invalid filter must not return results, got %d items (scanned %d)", len(queryItems), queryScanned)
	}
}

// TestExpressionValidationEdgeCases covers the follow-up gaps to PR #808: an
// invalid filter must be rejected even on an empty table (not only when an item
// is scanned), and an unparseable KeyConditionExpression must be a
// ValidationException rather than a silent empty result.
func TestExpressionValidationEdgeCases(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName:            "edge",
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var tErr *TableError

	// Empty table: an invalid filter must still be a ValidationException, not an
	// empty 200 result (the table has no items, so the per-item loop never runs).
	if _, _, _, err := s.Scan(ctx, "edge", "complete garbage !!!", nil, nil, 0, nil, nil, nil); !errors.As(err, &tErr) || tErr.Code != errCodeValidation {
		t.Fatalf("empty-table scan with invalid filter: expected ValidationException, got: %v", err)
	}

	if _, _, _, err := s.Query(ctx, "edge", "", "pk = :pk", "complete garbage !!!", nil,
		map[string]AttributeValue{testExprPK: {S: new("missing")}}, 0, nil, true); !errors.As(err, &tErr) || tErr.Code != errCodeValidation {
		t.Fatalf("empty-table query with invalid filter: expected ValidationException, got: %v", err)
	}

	// Unparseable KeyConditionExpression must be a ValidationException, not a
	// silent empty result.
	_, err = s.PutItem(ctx, "edge", Item{"pk": {S: new("1")}}, false, ConditionInput{})
	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := s.Query(ctx, "edge", "", "complete garbage !!!", "", nil,
		map[string]AttributeValue{testExprPK: {S: new("1")}}, 0, nil, true); !errors.As(err, &tErr) || tErr.Code != errCodeValidation {
		t.Fatalf("query with invalid KeyConditionExpression: expected ValidationException, got: %v", err)
	}
}

func TestConditionCheckFailureReturnsExistingItem(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "test",
		KeySchema: []KeySchemaElement{
			{AttributeName: "pk", KeyType: keyTypeHash},
		},
		AttributeDefinitions: []AttributeDefinition{
			{AttributeName: "pk", AttributeType: "S"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	key := Item{"pk": {S: new("1")}}

	_, err = s.PutItem(ctx, "test", Item{
		"pk":           {S: new("1")},
		testAttrStatus: {S: new("active")},
	}, false, ConditionInput{})
	if err != nil {
		t.Fatal(err)
	}

	allOld := ConditionInput{Expression: testCondAttrNotExistsPK, ReturnValuesOnConditionCheckFailure: ReturnValuesAllOld}

	writes := map[string]func(cond ConditionInput) (Item, error){
		"PutItem": func(cond ConditionInput) (Item, error) {
			return s.PutItem(ctx, "test", key, false, cond)
		},
		"UpdateItem": func(cond ConditionInput) (Item, error) {
			return s.UpdateItem(ctx, "test", key, "", nil, nil, "", cond)
		},
		"DeleteItem": func(cond ConditionInput) (Item, error) {
			return s.DeleteItem(ctx, "test", key, false, cond)
		},
	}

	for name, write := range writes {
		item, err := write(allOld)

		var tErr *TableError
		if !errors.As(err, &tErr) || tErr.Code != ErrCodeConditionalCheckFailed {
			t.Fatalf("%s: expected ConditionalCheckFailedException, got: %v", name, err)
		}

		if item[testAttrStatus].S == nil || *item[testAttrStatus].S != "active" {
			t.Fatalf("%s: expected existing item with ALL_OLD, got: %v", name, item)
		}

		item, _ = write(ConditionInput{Expression: testCondAttrNotExistsPK})
		if item != nil {
			t.Fatalf("%s: expected no item without ALL_OLD, got: %v", name, item)
		}
	}
}

func TestEvaluateConditionNewlines(t *testing.T) {
	t.Parallel()

	item := Item{testAttrStatus: {S: new("running")}, testAttrAge: {N: new("5")}}
	values := map[string]AttributeValue{
		testExprVal: {S: new("running")}, testExprMin: {N: new("1")}, testExprNew: {N: new("9")},
	}

	for _, expr := range []string{
		"status = :val\nAND age > :min",
		"status = :val AND\nage > :min",
		"status = :val\r\n  AND age > :min\r\n",
		"status\n=\n:val",
		"age < :min\nOR status = :val",
		"NOT\nage < :min",
		"age\nBETWEEN :min\nAND\n:new",
		"status IN\n(:min,\n:val\n)",
		"size(status)\n> :min\nAND attribute_exists(age)",
	} {
		t.Run(expr, func(t *testing.T) {
			t.Parallel()

			got, err := evaluateCondition(item, ConditionInput{Expression: expr, ExprValues: values})
			if err != nil {
				t.Fatal(err)
			}

			if !got {
				t.Errorf("evaluateCondition(%q) = false, want true", expr)
			}
		})
	}
}

func TestEvaluateConditionDocumentPaths(t *testing.T) {
	t.Parallel()

	item := Item{
		"price":     {N: new("5")},
		"priceKind": {S: new("net")},
		"n.m":       {S: new("dotted")},
		"parts": {L: []*AttributeValue{
			{S: new("zero")},
			{M: map[string]*AttributeValue{"x.y": {S: new("deep")}}},
		}},
	}
	names := map[string]string{
		"#p": "price", "#pk": "priceKind", "#pkx": "missing", "#ab": "n.m", "#l": "parts", "#xy": "x.y",
	}
	values := map[string]AttributeValue{
		":five": {N: new("5")}, ":net": {S: new("net")}, ":dotted": {S: new("dotted")},
		":zero": {S: new("zero")}, ":deep": {S: new("deep")},
	}

	tests := []struct {
		expr string
		want bool
	}{
		// Placeholders that are prefixes of each other.
		{"#p = :five AND #pk = :net AND attribute_not_exists(#pkx)", true},
		// A name containing a dot is a single attribute.
		{"#ab = :dotted", true},
		// List elements.
		{"parts[0] = :zero", true},
		{"parts[1].#xy = :deep", true},
		{"attribute_exists(#l[1])", true},
		{"attribute_exists(#l[2])", false},
		{"attribute_exists(price[0])", false},
		{"begins_with(parts[0], :zero)", true},
		{"size(parts[1]) = :five", false},
	}

	for _, tt := range tests {
		t.Run(tt.expr, func(t *testing.T) {
			t.Parallel()

			// The order of a map differs between runs, so try more than once.
			for range 20 {
				got, err := evaluateCondition(item, ConditionInput{Expression: tt.expr, ExprNames: names, ExprValues: values})
				if err != nil {
					t.Fatal(err)
				}

				if got != tt.want {
					t.Fatalf("evaluateCondition(%q) = %v, want %v", tt.expr, got, tt.want)
				}
			}
		})
	}
}
