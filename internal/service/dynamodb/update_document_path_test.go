package dynamodb

import (
	"reflect"
	"slices"
	"testing"
)

func applyUpdate(item Item, expr string, names map[string]string, values map[string]AttributeValue) (Item, error) {
	return NewMemoryStorage("http://localhost:4566").applyUpdateExpression(item, expr, names, values)
}

func nestedUpdateItem() Item {
	return Item{
		"pk":        docStr("k"),
		attrPrefs:   docMap(map[string]AttributeValue{attrLang: docStr("en")}),
		attrLabels:  docList(docStr("a"), docStr("b"), docStr("c")),
		attrDotted:  docNum("1"),
		attrMetrics: docMap(map[string]AttributeValue{attrHits: docNum("5"), attrMembers: {SS: []string{"x", "y"}}}),
	}
}

var nestedUpdateNames = map[string]string{
	"#p":    attrPrefs,
	"#k":    attrSkin,
	"#dot":  attrDotted,
	"#hits": attrHits,
	"#mem":  attrMembers,
	"#m":    attrMetrics,
}

type nestedUpdateCase struct {
	name   string
	expr   string
	values map[string]AttributeValue
	set    map[string]AttributeValue // attributes that differ from nestedUpdateItem
	remove []string                  // attributes absent from the result
}

func prefsWithSkin(skin string) AttributeValue {
	return docMap(map[string]AttributeValue{attrLang: docStr("en"), attrSkin: docStr(skin)})
}

func metrics(hits string, members []string) AttributeValue {
	fields := map[string]AttributeValue{attrHits: docNum(hits)}
	if members != nil {
		fields[attrMembers] = AttributeValue{SS: members}
	}

	return docMap(fields)
}

func nestedUpdateCases() []nestedUpdateCase {
	return slices.Concat(nestedSetCases(), nestedAddDeleteRemoveCases())
}

func nestedSetCases() []nestedUpdateCase {
	return []nestedUpdateCase{
		{
			name: "SET nested name keeps siblings",
			expr: "SET #p.#k = :v", values: map[string]AttributeValue{":v": docStr("dark")},
			set: map[string]AttributeValue{attrPrefs: prefsWithSkin("dark")},
		},
		{
			name: "SET attribute name containing a dot",
			expr: "SET #dot = :v", values: map[string]AttributeValue{":v": docNum("2")},
			set: map[string]AttributeValue{attrDotted: docNum("2")},
		},
		{
			name: "SET list element",
			expr: "SET labels[1] = :v", values: map[string]AttributeValue{":v": docStr("B")},
			set: map[string]AttributeValue{attrLabels: docList(docStr("a"), docStr("B"), docStr("c"))},
		},
		{
			name: "SET list index past the end appends",
			expr: "SET labels[10] = :v", values: map[string]AttributeValue{":v": docStr("d")},
			set: map[string]AttributeValue{attrLabels: docList(docStr("a"), docStr("b"), docStr("c"), docStr("d"))},
		},
		{
			name: "SET nested arithmetic",
			expr: "SET #m.#hits = #m.#hits + :n", values: map[string]AttributeValue{":n": docNum("2")},
			set: map[string]AttributeValue{attrMetrics: metrics("7", []string{"x", "y"})},
		},
		{
			name:   "SET if_not_exists on a nested path",
			expr:   "SET #p.#k = if_not_exists(#p.#k, :v), #p.lang = if_not_exists(#p.lang, :other)",
			values: map[string]AttributeValue{":v": docStr("dflt"), ":other": docStr("fr")},
			set:    map[string]AttributeValue{attrPrefs: prefsWithSkin("dflt")},
		},
		{
			name:   "SET list_append on a nested path",
			expr:   "SET #p.log = list_append(if_not_exists(#p.log, :empty), :e)",
			values: map[string]AttributeValue{":empty": docList(), ":e": docList(docStr("e"))},
			set: map[string]AttributeValue{attrPrefs: docMap(map[string]AttributeValue{
				attrLang: docStr("en"), "log": docList(docStr("e")),
			})},
		},
	}
}

func nestedAddDeleteRemoveCases() []nestedUpdateCase {
	return []nestedUpdateCase{
		{
			name: "ADD number to a nested path",
			expr: "ADD #m.#hits :n", values: map[string]AttributeValue{":n": docNum("3")},
			set: map[string]AttributeValue{attrMetrics: metrics("8", []string{"x", "y"})},
		},
		{
			name: "ADD to a missing nested key creates it",
			expr: "ADD #m.fresh :n", values: map[string]AttributeValue{":n": docNum("3")},
			set: map[string]AttributeValue{attrMetrics: docMap(map[string]AttributeValue{
				attrHits: docNum("5"), attrMembers: {SS: []string{"x", "y"}}, "fresh": docNum("3"),
			})},
		},
		{
			name: "ADD elements to a nested set",
			expr: "ADD #m.#mem :v", values: map[string]AttributeValue{":v": {SS: []string{"z"}}},
			set: map[string]AttributeValue{attrMetrics: metrics("5", []string{"x", "y", "z"})},
		},
		{
			name: "DELETE elements from a nested set",
			expr: "DELETE #m.#mem :v", values: map[string]AttributeValue{":v": {SS: []string{"x"}}},
			set: map[string]AttributeValue{attrMetrics: metrics("5", []string{"y"})},
		},
		{
			name: "DELETE the last elements removes the nested set",
			expr: "DELETE #m.#mem :v", values: map[string]AttributeValue{":v": {SS: []string{"x", "y"}}},
			set: map[string]AttributeValue{attrMetrics: metrics("5", nil)},
		},
		{
			name: "REMOVE nested key and list element",
			expr: "REMOVE #p.lang, labels[0], #dot, absent, #p.absent.deeper",
			set: map[string]AttributeValue{
				attrPrefs:  docMap(nil),
				attrLabels: docList(docStr("b"), docStr("c")),
			},
			remove: []string{attrDotted},
		},
	}
}

// SET #p.#k = :val must write into the Prefs map, not create a top-level
// attribute named "Prefs.skin".
func TestApplyUpdateExpression_NestedPaths(t *testing.T) {
	t.Parallel()

	for _, tt := range nestedUpdateCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			want := nestedUpdateItem()
			for name, val := range tt.set {
				want[name] = val
			}

			for _, name := range tt.remove {
				delete(want, name)
			}

			stored := nestedUpdateItem()

			got, err := applyUpdate(stored, tt.expr, nestedUpdateNames, tt.values)
			if err != nil {
				t.Fatalf("applyUpdateExpression(%q) error = %v", tt.expr, err)
			}

			if !reflect.DeepEqual(got, want) {
				t.Errorf("applyUpdateExpression(%q) = %v, want %v", tt.expr, got, want)
			}

			if !reflect.DeepEqual(stored, nestedUpdateItem()) {
				t.Error("applyUpdateExpression modified the stored item")
			}
		})
	}
}

func TestApplyUpdateExpression_InvalidDocumentPath(t *testing.T) {
	t.Parallel()

	const want = "The document path provided in the update expression is invalid for update"

	item := Item{
		"pk":      docStr("k"),
		"str":     docStr("x"),
		attrItems: docList(docNum("1")),
	}

	for _, expr := range []string{
		"SET absent.x = :v",
		"SET str.x = :v",
		"SET items.x = :v",
		"SET str[0] = :v",
		"ADD absent.x :n",
	} {
		_, err := applyUpdate(item, expr, nil, map[string]AttributeValue{":v": docStr("v"), ":n": docNum("1")})
		assertValidationError(t, expr, err, want)
	}
}

func TestApplyUpdateExpression_UndefinedName(t *testing.T) {
	t.Parallel()

	_, err := applyUpdate(Item{"pk": docStr("k")}, "SET #nope.x = :v", nil, map[string]AttributeValue{":v": docStr("v")})
	assertValidationError(t, "SET #nope.x", err,
		"Invalid UpdateExpression: An expression attribute name used in the document path is not defined; attribute name: #nope")
}

// SET operands read the item as it was before the update.
func TestApplyUpdateExpression_SwapReadsOriginalItem(t *testing.T) {
	t.Parallel()

	got, err := applyUpdate(Item{"a": docNum("1"), "b": docNum("2")}, "SET a = b + :z, b = a + :z", nil,
		map[string]AttributeValue{":z": docNum("0")})
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, Item{"a": docNum("2"), "b": docNum("1")}) {
		t.Errorf("got %v", got)
	}
}

func TestValidateUpdateExpressionDoesNotTouchKeys_NestedNames(t *testing.T) {
	t.Parallel()

	keys := []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}}
	names := map[string]string{"#k": "pk", "#o": "other"}

	for _, tt := range []struct {
		expr    string
		wantErr bool
	}{
		{"SET #k = :v", true},
		{"SET #k.x = :v", true},
		{"REMOVE #k[0]", true},
		{"ADD #k :v", true},
		{"SET #o.#k = :v", false},
		{"SET pk2 = :v, #o = #k", false},
	} {
		err := validateUpdateExpressionDoesNotTouchKeys(tt.expr, names, keys)
		if (err != nil) != tt.wantErr {
			t.Errorf("validateUpdateExpressionDoesNotTouchKeys(%q) error = %v, wantErr %v", tt.expr, err, tt.wantErr)
		}
	}
}
