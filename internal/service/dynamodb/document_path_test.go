package dynamodb

import (
	"errors"
	"reflect"
	"testing"
)

const (
	attrPrefs   = "Prefs"
	attrLang    = "lang"
	attrSkin    = "skin"
	attrItems   = "items"
	attrLabels  = "labels"
	attrHits    = "hits"
	attrMembers = "members"
	attrMetrics = "metrics"
	attrDotted  = "x.y"
)

func docStr(s string) AttributeValue { return AttributeValue{S: &s} }

func docNum(n string) AttributeValue { return AttributeValue{N: &n} }

func docMap(fields map[string]AttributeValue) AttributeValue {
	m := make(map[string]*AttributeValue, len(fields))

	for k := range fields {
		v := fields[k]
		m[k] = &v
	}

	return AttributeValue{M: m}
}

func docList(values ...AttributeValue) AttributeValue {
	l := make([]*AttributeValue, len(values))
	for i := range values {
		l[i] = &values[i]
	}

	return AttributeValue{L: l}
}

func seg(name string) pathSegment { return pathSegment{name: name, index: -1} }

func idx(i int) pathSegment { return pathSegment{index: i} }

func TestParseDocumentPath(t *testing.T) {
	t.Parallel()

	names := map[string]string{"#m": attrPrefs, "#k": attrSkin, "#dot": "a.b", "#idx": "list[0]"}

	tests := []struct {
		name  string
		token string
		want  []pathSegment
	}{
		{"top level", "a", []pathSegment{seg("a")}},
		{"nested", "a.b.c", []pathSegment{seg("a"), seg("b"), seg("c")}},
		{"index", "a[2].b[0][1]", []pathSegment{seg("a"), idx(2), seg("b"), idx(0), idx(1)}},
		{"names resolve per segment", "#m.#k", []pathSegment{seg(attrPrefs), seg(attrSkin)}},
		{"name containing a dot stays one segment", "#dot.c", []pathSegment{seg("a.b"), seg("c")}},
		{"name containing a bracket stays one segment", "#idx[1]", []pathSegment{seg("list[0]"), idx(1)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseDocumentPath(tt.token, names, updateExpressionPrefix)
			if err != nil {
				t.Fatalf("parseDocumentPath(%q) error = %v", tt.token, err)
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseDocumentPath(%q) = %v, want %v", tt.token, got, tt.want)
			}
		})
	}
}

func TestParseDocumentPath_Errors(t *testing.T) {
	t.Parallel()

	for _, token := range []string{"", "a..b", "a[", "a[x]", "a[-1]", ".a"} {
		if _, err := parseDocumentPath(token, nil, updateExpressionPrefix); !errors.Is(err, errMalformedDocumentPath) {
			t.Errorf("parseDocumentPath(%q) error = %v, want errMalformedDocumentPath", token, err)
		}
	}

	const undefined = "An expression attribute name used in the document path is not defined; attribute name: #x"

	for _, prefix := range []string{projectionExpressionPrefix, updateExpressionPrefix} {
		_, err := parseDocumentPath("a.#x", nil, prefix)
		assertValidationError(t, "a.#x", err, prefix+undefined)
	}
}

func setPathItem() Item {
	return Item{
		"pk":      docStr("k"),
		attrPrefs: docMap(map[string]AttributeValue{attrLang: docStr("en")}),
		attrItems: docList(docNum("1"), docMap(map[string]AttributeValue{"x": docNum("2")})),
	}
}

func TestSetPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path []pathSegment
		want Item
	}{
		{
			"new top level attribute",
			[]pathSegment{seg("flat.name")},
			Item{"flat.name": docStr("v")},
		},
		{
			"new key in nested map",
			[]pathSegment{seg(attrPrefs), seg(attrSkin)},
			Item{attrPrefs: docMap(map[string]AttributeValue{attrLang: docStr("en"), attrSkin: docStr("v")})},
		},
		{
			"replace list element",
			[]pathSegment{seg(attrItems), idx(0)},
			Item{attrItems: docList(docStr("v"), docMap(map[string]AttributeValue{"x": docNum("2")}))},
		},
		{
			"index past the end appends",
			[]pathSegment{seg(attrItems), idx(9)},
			Item{attrItems: docList(docNum("1"), docMap(map[string]AttributeValue{"x": docNum("2")}), docStr("v"))},
		},
		{
			"map inside a list",
			[]pathSegment{seg(attrItems), idx(1), seg("y")},
			Item{attrItems: docList(docNum("1"), docMap(map[string]AttributeValue{"x": docNum("2"), "y": docStr("v")}))},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := setPathItem()

			// The nested containers are shared, as they are in a stored item.
			shared := Item{attrPrefs: item[attrPrefs], attrItems: item[attrItems]}

			v := docStr("v")
			if err := setPath(item, tt.path, &v); err != nil {
				t.Fatalf("setPath() error = %v", err)
			}

			for name, want := range tt.want {
				if !reflect.DeepEqual(item[name], want) {
					t.Errorf("%s = %v, want %v", name, item[name], want)
				}
			}

			if original := setPathItem(); !reflect.DeepEqual(shared, Item{attrPrefs: original[attrPrefs], attrItems: original[attrItems]}) {
				t.Error("setPath modified a container shared with the source value")
			}
		})
	}
}

func TestSetPath_InvalidPath(t *testing.T) {
	t.Parallel()

	const want = "The document path provided in the update expression is invalid for update"

	newItem := func() Item {
		return Item{
			"s":       docStr("x"),
			"m":       docMap(map[string]AttributeValue{"n": docNum("1")}),
			attrItems: docList(docNum("1")),
		}
	}

	tests := []struct {
		name string
		path []pathSegment
	}{
		{"missing parent", []pathSegment{seg("absent"), seg("x")}},
		{"missing nested parent", []pathSegment{seg("m"), seg("absent"), seg("x")}},
		{"name segment on a string", []pathSegment{seg("s"), seg("x")}},
		{"name segment on a list", []pathSegment{seg(attrItems), seg("x")}},
		{"index segment on a map", []pathSegment{seg("m"), idx(0)}},
		{"index segment on a number", []pathSegment{seg("m"), seg("n"), idx(0)}},
		{"index past the end of an intermediate list", []pathSegment{seg(attrItems), idx(5), seg("x")}},
		{"leading index", []pathSegment{idx(0)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			v := docStr("v")
			err := setPath(newItem(), tt.path, &v)
			assertValidationError(t, tt.name, err, want)
		})
	}
}

func TestRemovePath(t *testing.T) {
	t.Parallel()

	newItem := func() Item {
		return Item{
			attrPrefs: docMap(map[string]AttributeValue{attrLang: docStr("en"), attrSkin: docStr("dark")}),
			attrItems: docList(docNum("1"), docNum("2"), docNum("3")),
		}
	}

	tests := []struct {
		name string
		path []pathSegment
		want Item
	}{
		{
			"nested map key",
			[]pathSegment{seg(attrPrefs), seg(attrSkin)},
			Item{attrPrefs: docMap(map[string]AttributeValue{attrLang: docStr("en")}), attrItems: newItem()[attrItems]},
		},
		{
			"list element shifts the rest",
			[]pathSegment{seg(attrItems), idx(0)},
			Item{attrPrefs: newItem()[attrPrefs], attrItems: docList(docNum("2"), docNum("3"))},
		},
		{"top level", []pathSegment{seg(attrItems)}, Item{attrPrefs: newItem()[attrPrefs]}},
		{"missing top level", []pathSegment{seg("absent")}, newItem()},
		{"missing nested key", []pathSegment{seg(attrPrefs), seg("absent")}, newItem()},
		{"missing parent", []pathSegment{seg("absent"), seg("x")}, newItem()},
		{"index past the end", []pathSegment{seg(attrItems), idx(7)}, newItem()},
		{"name segment on a list", []pathSegment{seg(attrItems), seg("x")}, newItem()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := newItem()
			shared := Item{attrPrefs: item[attrPrefs], attrItems: item[attrItems]}

			removePath(item, tt.path)

			if !reflect.DeepEqual(item, tt.want) {
				t.Errorf("removePath() item = %v, want %v", item, tt.want)
			}

			if !reflect.DeepEqual(shared, newItem()) {
				t.Error("removePath modified a container shared with the source value")
			}
		})
	}
}

func TestGetPath(t *testing.T) {
	t.Parallel()

	item := Item{
		"m":       docMap(map[string]AttributeValue{"a": docList(docNum("1"), docNum("2"))}),
		attrItems: docList(docStr("x")),
	}

	if got, ok := getPath(item, []pathSegment{seg("m"), seg("a"), idx(1)}); !ok || !reflect.DeepEqual(got, docNum("2")) {
		t.Errorf("getPath(m.a[1]) = %v, %v, want 2, true", got, ok)
	}

	for _, path := range [][]pathSegment{
		{seg("absent")},
		{seg("m"), seg("absent")},
		{seg("m"), seg("a"), idx(2)},
		{seg(attrItems), seg("x")},
		{seg("m"), idx(0)},
		{idx(0)},
		nil,
	} {
		if got, ok := getPath(item, path); ok {
			t.Errorf("getPath(%v) = %v, true, want not found", path, got)
		}
	}
}
