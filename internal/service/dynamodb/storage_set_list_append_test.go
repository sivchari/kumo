package dynamodb

import (
	"context"
	"errors"
	"testing"
)

func TestSetListAppend(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()

	_, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName: "test-list-append",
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

	key := Item{"pk": {S: new("a")}}

	_, err = s.PutItem(ctx, "test-list-append", Item{
		"pk":         {S: new("a")},
		testAttrTags: {L: []*AttributeValue{{S: new("x")}}},
	}, false, ConditionInput{})
	if err != nil {
		t.Fatal(err)
	}

	result, err := s.UpdateItem(ctx, "test-list-append", key,
		"SET tags = list_append(tags, :v), #l = list_append(if_not_exists(#l, :e), :v)",
		map[string]string{"#l": "log"},
		map[string]AttributeValue{
			":v": {L: []*AttributeValue{{S: new("y")}}},
			":e": {L: []*AttributeValue{}},
		},
		ReturnValuesAllNew,
		ConditionInput{},
	)
	if err != nil {
		t.Fatal(err)
	}

	if tags := result[testAttrTags].L; len(tags) != 2 || *tags[0].S != "x" || *tags[1].S != "y" {
		t.Errorf("tags = %v, want [x y]", result[testAttrTags])
	}

	if log := result["log"].L; len(log) != 1 || *log[0].S != "y" {
		t.Errorf("log = %v, want [y]", result["log"])
	}
}

func newListAppendStorage(t *testing.T, table string) *MemoryStorage {
	t.Helper()

	s := NewMemoryStorage("http://localhost:4566")

	_, err := s.CreateTable(t.Context(), &CreateTableRequest{
		TableName:            table,
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.PutItem(t.Context(), table, Item{
		"pk":         {S: new("a")},
		testAttrTags: {L: []*AttributeValue{{S: new("x")}}},
		testAttrName: {S: new("n")},
		"count":      {N: new("1")},
		"nested":     {M: map[string]*AttributeValue{"list": {L: []*AttributeValue{{S: new("z")}}}}},
	}, false, ConditionInput{})
	if err != nil {
		t.Fatal(err)
	}

	return s
}

type listAppendErrorCase struct {
	name    string
	expr    string
	values  map[string]AttributeValue
	wantMsg string
}

func listAppendErrorCases() []listAppendErrorCase {
	return append(listAppendOperandTypeCases(), listAppendMissingOperandCases()...)
}

func listAppendOperandTypeCases() []listAppendErrorCase {
	const prefix = "Invalid UpdateExpression: Incorrect operand type for operator or function; " +
		"operator or function: list_append, operand type: "

	list := AttributeValue{L: []*AttributeValue{{S: new("y")}}}

	return []listAppendErrorCase{
		{
			name:    "first operand is a string attribute",
			expr:    "SET tags = list_append(name, :v)",
			values:  map[string]AttributeValue{":v": list},
			wantMsg: msgIncorrectOperandType,
		},
		{
			name:    "second operand is a number attribute",
			expr:    "SET tags = list_append(tags, count)",
			wantMsg: msgIncorrectOperandType,
		},
		{
			name:    "placeholder is a string",
			expr:    "SET tags = list_append(tags, :v)",
			values:  map[string]AttributeValue{":v": {S: new("y")}},
			wantMsg: prefix + "S",
		},
		{
			name:    "placeholder is a map",
			expr:    "SET tags = list_append(:v, tags)",
			values:  map[string]AttributeValue{":v": {M: map[string]*AttributeValue{}}},
			wantMsg: prefix + "M",
		},
		{
			name:    "if_not_exists default is not a list",
			expr:    "SET other = list_append(if_not_exists(other, :v), tags)",
			values:  map[string]AttributeValue{":v": {BOOL: new(true)}},
			wantMsg: msgIncorrectOperandType,
		},
	}
}

func listAppendMissingOperandCases() []listAppendErrorCase {
	const (
		msgMissing   = "The provided expression refers to an attribute that does not exist in the item"
		msgUndefined = updateExpressionPrefix +
			"An expression attribute value used in expression is not defined; attribute value: :undefined"
	)

	list := AttributeValue{L: []*AttributeValue{{S: new("y")}}}

	return []listAppendErrorCase{
		{
			name:    "attribute does not exist",
			expr:    "SET tags = list_append(missing, :v)",
			values:  map[string]AttributeValue{":v": list},
			wantMsg: msgMissing,
		},
		{
			name:    "second attribute does not exist",
			expr:    "SET tags = list_append(tags, missing)",
			wantMsg: msgMissing,
		},
		{
			name:    "nested attribute does not exist",
			expr:    "SET tags = list_append(nested.nope, :v)",
			values:  map[string]AttributeValue{":v": list},
			wantMsg: msgMissing,
		},
		{
			name:    "if_not_exists on a missing attribute with an undefined default",
			expr:    "SET tags = list_append(if_not_exists(missing, :undefined), :v)",
			values:  map[string]AttributeValue{":v": list},
			wantMsg: msgUndefined,
		},
		{
			name:    "value placeholder is not defined",
			expr:    "SET tags = list_append(tags, :undefined)",
			wantMsg: msgUndefined,
		},
		{
			name: "wrong number of operands",
			expr: "SET tags = list_append(tags)",
			wantMsg: "Invalid UpdateExpression: Incorrect number of operands for operator or function; " +
				"operator or function: list_append, number of operands: 1",
		},
	}
}

func TestUpdateItem_ListAppendInvalidOperands(t *testing.T) {
	t.Parallel()

	const table = "list-append-errors"

	for _, tt := range listAppendErrorCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newListAppendStorage(t, table)
			key := Item{"pk": {S: new("a")}}

			_, err := s.UpdateItem(t.Context(), table, key, tt.expr, nil, tt.values, ReturnValuesAllNew, ConditionInput{})

			var tErr *TableError
			if !errors.As(err, &tErr) {
				t.Fatalf("err = %v, want a *TableError", err)
			}

			if tErr.Code != errCodeValidation || tErr.Message != tt.wantMsg {
				t.Errorf("err = %q %q, want %q %q", tErr.Code, tErr.Message, errCodeValidation, tt.wantMsg)
			}

			got, err := s.GetItem(t.Context(), table, key)
			if err != nil {
				t.Fatal(err)
			}

			if tags := got[testAttrTags].L; len(tags) != 1 || *tags[0].S != "x" {
				t.Errorf("tags = %v, want the item left as [x]", got[testAttrTags])
			}
		})
	}
}

func TestUpdateItem_ListAppendFailureLeavesItemUnchanged(t *testing.T) {
	t.Parallel()

	const table = "list-append-atomic"

	s := newListAppendStorage(t, table)
	key := Item{"pk": {S: new("a")}}

	_, err := s.UpdateItem(t.Context(), table, key,
		"SET #n = :n, tags = list_append(missing, :v)", map[string]string{"#n": testAttrName},
		map[string]AttributeValue{":n": {S: new("changed")}, ":v": {L: []*AttributeValue{}}},
		ReturnValuesAllNew, ConditionInput{})
	if err == nil {
		t.Fatal("expected a ValidationException")
	}

	got, err := s.GetItem(t.Context(), table, key)
	if err != nil {
		t.Fatal(err)
	}

	if *got[testAttrName].S != "n" {
		t.Errorf("name = %q, want the earlier assignment rolled back to n", *got[testAttrName].S)
	}
}

func TestUpdateItem_ListAppendNestedPathAndEmptyLists(t *testing.T) {
	t.Parallel()

	const table = "list-append-nested"

	s := newListAppendStorage(t, table)
	key := Item{"pk": {S: new("a")}}

	got, err := s.UpdateItem(t.Context(), table, key,
		"SET dup = list_append(nested.list, :e), empty = list_append(:e, :e)", nil,
		map[string]AttributeValue{":e": {L: []*AttributeValue{}}},
		ReturnValuesAllNew, ConditionInput{})
	if err != nil {
		t.Fatal(err)
	}

	if l := got["dup"].L; len(l) != 1 || *l[0].S != "z" {
		t.Errorf("dup = %v, want [z]", got["dup"])
	}

	if got["empty"].L == nil || len(got["empty"].L) != 0 {
		t.Errorf("empty = %v, want an empty list", got["empty"])
	}
}

func TestTransactWriteItems_ListAppendInvalidOperandRejectsTransaction(t *testing.T) {
	t.Parallel()

	const table = "list-append-transact"

	s := newListAppendStorage(t, table)
	key := Item{"pk": {S: new("a")}}

	_, err := s.TransactWriteItems(t.Context(), []TransactWriteItem{
		{Update: &TransactUpdate{
			TableName:                 table,
			Key:                       key,
			UpdateExpression:          "SET #n = :n",
			ExpressionAttributeNames:  map[string]string{"#n": testAttrName},
			ExpressionAttributeValues: map[string]AttributeValue{":n": {S: new("changed")}},
		}},
		{Update: &TransactUpdate{
			TableName:        table,
			Key:              Item{"pk": {S: new("b")}},
			UpdateExpression: "SET tags = list_append(tags, tags)",
		}},
	})

	var tErr *TableError
	if !errors.As(err, &tErr) || tErr.Code != errCodeValidation {
		t.Fatalf("err = %v, want a ValidationException", err)
	}

	got, err := s.GetItem(t.Context(), table, key)
	if err != nil {
		t.Fatal(err)
	}

	if *got[testAttrName].S != "n" {
		t.Errorf("name = %q, want the first update not applied", *got[testAttrName].S)
	}
}
