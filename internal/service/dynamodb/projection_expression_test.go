package dynamodb

import (
	"reflect"
	"testing"
)

// A projection keeps the parts of nested values its paths name, list elements
// in their stored order. Paths that only share a prefix of a name, or a parent,
// do not overlap.
func TestProjectionExpressionNestedPaths(t *testing.T) {
	t.Parallel()

	const settings = "settings"

	item := Item{
		"id": {S: new("1")},
		settings: {M: map[string]*AttributeValue{
			"theme": {S: new("dark")},
			"lang":  {S: new("en")},
		}},
		"tags": {L: []*AttributeValue{{S: new("a")}, {S: new("b")}, {S: new("c")}}},
	}

	proj, err := parseProjectionExpression("#s.theme, tags[2], tags[0], settings.missing, tags[9], id, idx",
		map[string]string{"#s": settings})
	if err != nil {
		t.Fatalf("parseProjectionExpression: %v", err)
	}

	want := Item{
		"id":     {S: new("1")},
		settings: {M: map[string]*AttributeValue{"theme": {S: new("dark")}}},
		"tags":   {L: []*AttributeValue{{S: new("a")}, {S: new("c")}}},
	}
	if got := proj.project(item); !reflect.DeepEqual(got, want) {
		t.Errorf("projected item = %s, want %s", mustJSON(t, got), mustJSON(t, want))
	}
}
