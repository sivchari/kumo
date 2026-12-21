package dynamodb

import (
	"encoding/json"
	"strings"
	"testing"
)

// awsIonExample is the Ion export line the DynamoDB developer guide shows.
const awsIonExample = `$ion_1_0 {
    Item:{
        Authors:$dynamodb_SS::["Author1","Author2"],
        Dimensions:"8.5 x 11.0 x 1.5",
        ISBN:"333-3333333333",
        Id:103.,
        InPublication:false,
        PageCount:6d2,
        Price:2d3,
        ProductCategory:"Book",
        Title:"Book 103 Title"
    }
}`

func mustJSON(t *testing.T, v any) string {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}

	return string(data)
}

func TestParseIonItem_AWSExample(t *testing.T) {
	t.Parallel()

	item, err := parseIonItem([]byte(awsIonExample))
	if err != nil {
		t.Fatalf("parseIonItem() error = %v", err)
	}

	want := `{"Authors":{"SS":["Author1","Author2"]},"Dimensions":{"S":"8.5 x 11.0 x 1.5"},` +
		`"ISBN":{"S":"333-3333333333"},"Id":{"N":"103"},"InPublication":{"BOOL":false},` +
		`"PageCount":{"N":"600"},"Price":{"N":"2000"},"ProductCategory":{"S":"Book"},"Title":{"S":"Book 103 Title"}}`

	if got := mustJSON(t, item); got != want {
		t.Errorf("parseIonItem() = %s, want %s", got, want)
	}
}

func TestParseIonItem_Values(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"string escapes", `{Item:{a:"x\ny\"z\u00e9"}}`, `{"a":{"S":"x\ny\"zé"}}`},
		{"quoted field name", `{Item:{'a b':"v"}}`, `{"a b":{"S":"v"}}`},
		{"string field name", `{Item:{"a":"v"}}`, `{"a":{"S":"v"}}`},
		{"negative decimal", `{Item:{a:-1.50}}`, `{"a":{"N":"-1.5"}}`},
		{"exponent", `{Item:{a:1.5d-3,b:2e2}}`, `{"a":{"N":"0.0015"},"b":{"N":"200"}}`},
		{"hex integer", `{Item:{a:0x1F}}`, `{"a":{"N":"31"}}`},
		{"underscored integer", `{Item:{a:1_000}}`, `{"a":{"N":"1000"}}`},
		{"number set", `{Item:{a:$dynamodb_NS::[1.,2.5]}}`, `{"a":{"NS":["1","2.5"]}}`},
		{"binary set", `{Item:{a:$dynamodb_BS::[{{AQI=}},{{Aw==}}]}}`, `{"a":{"BS":["AQI=","Aw=="]}}`},
		{"blob", `{Item:{a:{{AQID}}}}`, `{"a":{"B":"AQID"}}`},
		{"empty blob", `{Item:{a:{{}}}}`, `{"a":{"B":""}}`},
		{"null and typed null", `{Item:{a:null,b:null.string}}`, `{"a":{"NULL":true},"b":{"NULL":true}}`},
		{"nested containers", `{Item:{a:{b:[1.,"x",{c:true}]}}}`, `{"a":{"M":{"b":{"L":[{"N":"1"},{"S":"x"},{"M":{"c":{"BOOL":true}}}]}}}}`},
		{"empty list and struct", `{Item:{a:[],b:{}}}`, `{"a":{"L":[]},"b":{"M":{}}}`},
		{"comments", "// leading\n{Item:{a:/* inline */1.}}", `{"a":{"N":"1"}}`},
		{"unknown annotation", `{Item:{a:foo::"v"}}`, `{"a":{"S":"v"}}`},
		{"symbol value", `{Item:{a:sym}}`, `{"a":{"S":"sym"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item, err := parseIonItem([]byte(tt.input))
			if err != nil {
				t.Fatalf("parseIonItem(%q) error = %v", tt.input, err)
			}

			if got := mustJSON(t, item); got != tt.want {
				t.Errorf("parseIonItem(%q) = %s, want %s", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseIonItem_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
	}{
		{"empty", ``},
		{"not a struct", `"text"`},
		{"no Item", `{Other:{a:1.}}`},
		{"Item not a struct", `{Item:1.}`},
		{"two values", `{Item:{a:1.}} {Item:{a:2.}}`},
		{"timestamp", `{Item:{a:2020-01-01T00:00:00Z}}`},
		{"s-expression", `{Item:{a:(1 2)}}`},
		{"clob", `{Item:{a:{{"text"}}}}`},
		{"long string", `{Item:{a:'''text'''}}`},
		{"nan", `{Item:{a:nan}}`},
		{"infinity", `{Item:{a:+inf}}`},
		{"number out of range", `{Item:{a:1d200}}`},
		{"unterminated string", `{Item:{a:"text}}`},
		{"unterminated struct", `{Item:{a:1.}`},
		{"unterminated comment", `{Item:{a:1./*}}`},
		{"missing colon", `{Item:{a 1.}}`},
		{"bad escape", `{Item:{a:"\q"}}`},
		{"empty set", `{Item:{a:$dynamodb_SS::[]}}`},
		{"mixed set", `{Item:{a:$dynamodb_SS::["x",1.]}}`},
		{"bad blob", `{Item:{a:{{!!}}}}`},
		{"too deep", `{Item:{a:` + strings.Repeat("[", maxIonDepth+1) + strings.Repeat("]", maxIonDepth+1) + `}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if item, err := parseIonItem([]byte(tt.input)); err == nil {
				t.Errorf("parseIonItem(%q) = %v, want an error", tt.input, item)
			}
		})
	}
}

func TestAppendIonItem_RoundTrip(t *testing.T) {
	t.Parallel()

	str := func(s string) *string { return &s }
	flag := func(b bool) *bool { return &b }

	item := Item{
		"pk":      {S: str("k1")},
		"quoted":  {S: str("line\nbreak \"q\" \\ \t tab \x01 é 日本")},
		"n":       {N: str("123")},
		"neg":     {N: str("-0.5")},
		"big":     {N: str("1E+10")},
		"zero":    {N: str("0")},
		"b":       {B: []byte{0, 1, 2, 255}},
		"emptyb":  {B: []byte{}},
		"ss":      {SS: []string{"a", "b"}},
		"ns":      {NS: []string{"1", "2.5"}},
		"bs":      {BS: [][]byte{{1}, {2, 3}}},
		"yes":     {BOOL: flag(true)},
		"no":      {BOOL: flag(false)},
		"nil":     {NULL: flag(true)},
		"l":       {L: []*AttributeValue{{S: str("x")}, {N: str("1")}, {L: []*AttributeValue{}}}},
		"m":       {M: map[string]*AttributeValue{"inner": {S: str("v")}, "with space": {N: str("2")}}},
		"null":    {S: str("keyword field name")},
		"a-b.c":   {S: str("punctuated field name")},
		"1number": {S: str("leading digit field name")},
		"":        {S: str("empty field name")},
	}

	line := appendIonItem(nil, item)

	if !strings.HasPrefix(string(line), ionVersionMarker+" {Item:{") || !strings.HasSuffix(string(line), "}}\n") {
		t.Fatalf("appendIonItem() = %q, want an Ion version marker and a closed Item struct", line)
	}

	if strings.Count(string(line), "\n") != 1 {
		t.Fatalf("appendIonItem() = %q, want a single line", line)
	}

	got, err := parseIonItem(line)
	if err != nil {
		t.Fatalf("parseIonItem(%q) error = %v", line, err)
	}

	// Numbers are stored in their canonical form, so compare against what the
	// same item holds after a trip through the parser's number handling.
	want := mustJSON(t, item)
	want = strings.ReplaceAll(want, `"1E+10"`, `"10000000000"`)

	if gotJSON := mustJSON(t, got); gotJSON != want {
		t.Errorf("round trip = %s, want %s", gotJSON, want)
	}
}

func TestAppendIonItem_DocumentedShapes(t *testing.T) {
	t.Parallel()

	str := func(s string) *string { return &s }

	item := Item{
		"Authors": {SS: []string{"Author1", "Author2"}},
		"Id":      {N: str("103")},
		"Price":   {N: str("2E+3")},
		"Title":   {S: str("Book 103 Title")},
	}

	want := `$ion_1_0 {Item:{Authors:$dynamodb_SS::["Author1","Author2"],Id:103.,Price:2d3,Title:"Book 103 Title"}}` + "\n"

	if got := string(appendIonItem(nil, item)); got != want {
		t.Errorf("appendIonItem() = %q, want %q", got, want)
	}
}
