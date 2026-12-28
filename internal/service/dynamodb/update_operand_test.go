package dynamodb

import (
	"reflect"
	"testing"
)

const (
	undefinedValueMsg = updateExpressionPrefix +
		"An expression attribute value used in expression is not defined; attribute value: :nope"
	updatePrefix = updateExpressionPrefix
	txnTable     = "txn-missing-operand"
)

func operandTestItem() Item {
	return Item{
		"pk":      docStr("k"),
		"b":       docNum("4"),
		"str":     docStr("text"),
		"nums":    docList(docNum("1")),
		attrPrefs: docMap(map[string]AttributeValue{attrHits: docNum("10"), attrLang: docStr("en")}),
	}
}

func TestApplyUpdateExpression_PathOperand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		expr string
		path []pathSegment
		want AttributeValue
	}{
		{"top level attribute", "SET a = b", []pathSegment{seg("a")}, docNum("4")},
		{"nested path", "SET a = Prefs.hits", []pathSegment{seg("a")}, docNum("10")},
		{"name placeholder", "SET #t = #p.#h", []pathSegment{seg("dest")}, docNum("10")},
		{"whole map", "SET a = Prefs", []pathSegment{seg("a")}, operandTestItem()[attrPrefs]},
		{"list element", "SET a = nums[0]", []pathSegment{seg("a")}, docNum("1")},
		{"into nested path", "SET Prefs.copy = b", []pathSegment{seg(attrPrefs), seg("copy")}, docNum("4")},
		{"if_not_exists falls back to the path", "SET a = if_not_exists(b, :v)", []pathSegment{seg("a")}, docNum("4")},
		{"if_not_exists falls back to the default", "SET a = if_not_exists(absent, :v)", []pathSegment{seg("a")}, docStr("dflt")},
	}

	names := map[string]string{"#t": "dest", "#p": attrPrefs, "#h": attrHits}
	values := map[string]AttributeValue{":v": docStr("dflt")}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stored := operandTestItem()

			got, err := applyUpdate(stored, tt.expr, names, values)
			if err != nil {
				t.Fatalf("applyUpdateExpression(%q) error = %v", tt.expr, err)
			}

			if v, ok := getPath(got, tt.path); !ok || !reflect.DeepEqual(v, tt.want) {
				t.Errorf("applyUpdateExpression(%q) %v = %v, %v, want %v", tt.expr, tt.path, v, ok, tt.want)
			}

			if !reflect.DeepEqual(stored, operandTestItem()) {
				t.Error("applyUpdateExpression modified the stored item")
			}
		})
	}
}

func TestApplyUpdateExpression_ArithmeticOperands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		expr string
		want string
	}{
		{"path plus value", "SET a = b + :n", "7"},
		{"path minus value", "SET a = b - :n", "1"},
		{"value plus path", "SET a = :n + b", "7"},
		{"path plus path", "SET a = b + Prefs.hits", "14"},
		{"no spaces around the operator", "SET a = b+:n", "7"},
		{"if_not_exists with a missing path", "SET a = if_not_exists(absent, :n) + :n", "6"},
		{"if_not_exists with an existing path", "SET a = if_not_exists(b, :n) + :n", "7"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := applyUpdate(operandTestItem(), tt.expr, nil, map[string]AttributeValue{":n": docNum("3")})
			if err != nil {
				t.Fatalf("applyUpdateExpression(%q) error = %v", tt.expr, err)
			}

			if !reflect.DeepEqual(got["a"], docNum(tt.want)) {
				t.Errorf("applyUpdateExpression(%q) a = %v, want %s", tt.expr, got["a"], tt.want)
			}
		})
	}
}

func TestApplyUpdateExpression_OperandErrors(t *testing.T) {
	t.Parallel()

	const (
		missing  = "The provided expression refers to an attribute that does not exist in the item"
		badType  = "An operand in the update expression has an incorrect data type"
		badApp   = updatePrefix + "Incorrect operand type for operator or function; operator or function: list_append, operand type: S"
		badFunc  = updatePrefix + "Invalid function name; function: size"
		badArity = updatePrefix + "Incorrect number of operands for operator or function; operator or function: if_not_exists, number of operands: 1"
		notPath  = updatePrefix + "Operator or function requires a document path; operator or function: if_not_exists"
	)

	tests := []struct {
		name string
		expr string
		want string
	}{
		{"missing path operand", "SET a = absent", missing},
		{"missing nested path operand", "SET a = Prefs.absent", missing},
		{"missing parent of a path operand", "SET a = absent.child", missing},
		{"missing left arithmetic operand", "SET a = absent + :n", missing},
		{"missing right arithmetic operand", "SET a = :n - absent", missing},
		{"missing operand under if_not_exists default", "SET a = if_not_exists(absent, other) + :n", missing},
		{"string left arithmetic operand", "SET a = str + :n", badType},
		{"string right arithmetic operand", "SET a = :n + str", badType},
		{"string value arithmetic operand", "SET a = b + :s", badType},
		{"map arithmetic operand", "SET a = Prefs + :n", badType},
		{"undefined value placeholder", "SET a = :nope", undefinedValueMsg},
		{"undefined value placeholder in arithmetic", "SET a = b + :nope", undefinedValueMsg},
		{"undefined value placeholder in if_not_exists", "SET a = if_not_exists(absent, :nope)", undefinedValueMsg},
		{"undefined value placeholder in ADD", "ADD b :nope", undefinedValueMsg},
		{"undefined value placeholder in DELETE", "DELETE b :nope", undefinedValueMsg},
		{"list_append of a string", "SET a = list_append(str, nums)", badApp},
		{"unknown function", "SET a = size(str)", badFunc},
		{"if_not_exists arity", "SET a = if_not_exists(b)", badArity},
		{"if_not_exists of a value", "SET a = if_not_exists(:n, :n)", notPath},
	}

	values := map[string]AttributeValue{":n": docNum("3"), ":s": docStr("s")}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stored := operandTestItem()

			_, err := applyUpdate(stored, tt.expr, nil, values)
			assertValidationError(t, tt.expr, err, tt.want)

			if !reflect.DeepEqual(stored, operandTestItem()) {
				t.Error("applyUpdateExpression modified the stored item")
			}
		})
	}
}

// A transaction whose update expression cannot be evaluated must be rejected
// before any of its actions is applied.
func TestTransactWriteItems_UpdateMissingOperand(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	if _, err := s.CreateTable(ctx, &CreateTableRequest{
		TableName:            txnTable,
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
	}); err != nil {
		t.Fatal(err)
	}

	key := Item{"pk": docStr("k")}

	if _, err := s.PutItem(ctx, txnTable, Item{"pk": docStr("k"), "n": docNum("1")}, false, ConditionInput{}); err != nil {
		t.Fatal(err)
	}

	_, err := s.TransactWriteItems(ctx, []TransactWriteItem{
		{Update: &TransactUpdate{
			TableName:                 txnTable,
			Key:                       key,
			UpdateExpression:          "SET n = :inc",
			ExpressionAttributeValues: map[string]AttributeValue{":inc": docNum("9")},
		}},
		{Update: &TransactUpdate{
			TableName:        txnTable,
			Key:              key,
			UpdateExpression: "SET m = absent + :inc",
			ExpressionAttributeValues: map[string]AttributeValue{
				":inc": docNum("1"),
			},
		}},
	})
	assertValidationError(t, "transaction", err,
		"The provided expression refers to an attribute that does not exist in the item")

	got, err := s.GetItem(ctx, txnTable, key)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got["n"], docNum("1")) {
		t.Errorf("n = %v, want the update to be rolled back to 1", got["n"])
	}
}
