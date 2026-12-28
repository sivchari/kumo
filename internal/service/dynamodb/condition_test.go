package dynamodb

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// conditionItem holds one attribute of each datatype.
const conditionItem = `{
	"s":{"S":"kumo"},"n":{"N":"10"},"b":{"B":"a3Vtbw=="},"yes":{"BOOL":true},"nothing":{"NULL":true},
	"ss":{"SS":["a","b"]},"ns":{"NS":["1","2"]},"bs":{"BS":["YQ==","Yg=="]},
	"l":{"L":[{"S":"x"},{"M":{"k":{"N":"7"}}}]},"m":{"M":{"k":{"S":"v"},"j":{"N":"1"}}},
	"a.b":{"S":"dotted"}
}`

// conditionValues holds the values the expressions of the table use.
const conditionValues = `{
	":kumo":{"S":"kumo"},":ku":{"S":"ku"},":um":{"S":"um"},":l":{"S":"l"},":a":{"S":"a"},":x":{"S":"x"},
	":two":{"N":"2"},":nine":{"N":"9"},":ten":{"N":"1E1"},":eleven":{"N":"11"},":seven":{"N":"7"},
	":one":{"N":"1"},":four":{"N":"4"},":tenString":{"S":"10"},":bytes":{"B":"a3U="},
	":ssReversed":{"SS":["b","a"]},":lReversed":{"L":[{"M":{"k":{"N":"7"}}},{"S":"x"}]},
	":m":{"M":{"j":{"N":"1.0"},"k":{"S":"v"}}},":S":{"S":"S"},":SS":{"S":"SS"},":L":{"S":"L"},":NULL":{"S":"NULL"},
	":true":{"BOOL":true},":dotted":{"S":"dotted"}
}`

// conditionCases lists what expressions over conditionItem evaluate to.
var conditionCases = []struct {
	expression string
	want       bool
}{
	// Comparators order numbers by magnitude and strings and binary by bytes.
	{"n = :ten", true},
	{"n <> :ten", false},
	{"n > :nine", true},
	{"n < :nine", false},
	{"n >= :ten", true},
	{"n <= :nine", false},
	{"s > :ku", true},
	{"b > :bytes", true},
	// Values of different types are never equal nor ordered.
	{"n = :tenString", false},
	{"n <> :tenString", true},
	{"n < :tenString", false},
	{"yes = :true", true},
	// Sets ignore order, lists keep it, maps compare by value.
	{"ss = :ssReversed", true},
	{"l = :lReversed", false},
	{"m = :m", true},
	// A missing attribute.
	{"gone = :ten", false},
	{"attribute_exists(gone)", false},
	{"attribute_not_exists(gone)", true},
	{"attribute_exists(m.#k)", true},
	{"attribute_exists(l[2])", false},
	{"attribute_exists(n[0])", false},
	// Document paths.
	{"l[1].#k = :seven", true},
	{"m.#kk = :one AND m.#k <> :one", true},
	{"#dotted = :dotted", true},
	// BETWEEN includes both ends; IN takes any operand.
	{"n BETWEEN :ten AND :eleven", true},
	{"n BETWEEN :nine AND :ten", true},
	{"n BETWEEN :one AND :nine", false},
	{"n IN (:one, :two, :ten)", true},
	{"n IN (:one, :two)", false},
	// Functions.
	{"attribute_type(s, :S)", true},
	{"attribute_type(ss, :SS)", true},
	{"attribute_type(ss, :L)", false},
	{"attribute_type(nothing, :NULL)", true},
	{"begins_with(s, :ku)", true},
	{"begins_with(s, :um)", false},
	{"begins_with(b, :bytes)", true},
	{"contains(s, :um)", true},
	{"contains(ss, :a)", true},
	{"contains(ss, :x)", false},
	{"contains(ns, :two)", true},
	{"contains(l, :x)", true},
	{"contains(s, :x)", false},
	{"size(s) = :four", true},
	{"size(b) = :four", true},
	{"size(ss) = :two", true},
	{"size(ns) = :two", true},
	{"size(bs) = :two", true},
	{"size(l) = :two", true},
	{"size(m) = :two", true},
	{"size(gone) < :two", false},
	// NOT binds before AND, and AND before OR.
	{"n = :ten OR s = :x AND s = :x", true},
	{"(n = :ten OR s = :x) AND s = :x", false},
	{"NOT s = :x AND n = :ten", true},
	{"NOT (s = :kumo AND n = :ten)", false},
	// Keywords in any case, separated by any white space.
	{"n = :ten\nand\ts = :kumo\r\nor s = :x", true},
	{"not n between :one and :nine", true},
}

func TestEvaluateCondition(t *testing.T) {
	t.Parallel()

	var (
		item   Item
		values map[string]AttributeValue
	)

	if err := json.Unmarshal([]byte(conditionItem), &item); err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal([]byte(conditionValues), &values); err != nil {
		t.Fatal(err)
	}

	// Names that are prefixes of one another, and one that holds a dot.
	names := map[string]string{"#k": "k", "#kk": "j", "#dotted": "a.b"}

	for _, tt := range conditionCases {
		t.Run(tt.expression, func(t *testing.T) {
			t.Parallel()

			got, err := evaluateCondition(item, ConditionInput{Expression: tt.expression, ExprNames: names, ExprValues: values})
			if err != nil || got != tt.want {
				t.Errorf("evaluateCondition(%q) = %v, %v, want %v", tt.expression, got, err, tt.want)
			}
		})
	}
}

func TestEvaluateCondition_InOperandLimit(t *testing.T) {
	t.Parallel()

	operands := make([]string, maxInOperands+1)
	values := make(map[string]AttributeValue, len(operands))

	for i := range operands {
		operands[i] = ":v" + strconv.Itoa(i)
		values[operands[i]] = AttributeValue{S: new("v")}
	}

	const want = "The IN operator is provided with too many operands; number of operands: 101"

	_, err := evaluateCondition(Item{}, ConditionInput{
		Expression: "s IN (" + strings.Join(operands, ", ") + ")",
		ExprValues: values,
	})
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}
