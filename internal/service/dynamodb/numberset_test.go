package dynamodb

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestRepeatsNumberInSet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		document string
		want     bool
	}{
		{"same spelling", `{"Item":{"a":{"NS":["2","2"]}}}`, true},
		{"equal values", `{"Item":{"a":{"NS":["1","1.0"]}}}`, true},
		{"inside a map and a list", `{"Item":{"a":{"M":{"b":{"L":[{"NS":["10","1E1"]}]}}}}}`, true},
		{"in a batch", `{"RequestItems":{"t":[{"PutRequest":{"Item":{"a":{"NS":["0","-0"]}}}}]}}`, true},
		{"different values", `{"Item":{"a":{"NS":["1","2"]}}}`, false},
		{"string set", `{"Item":{"a":{"SS":["1","1.0"]}}}`, false},
		{"an attribute named NS", `{"Item":{"NS":{"L":[{"S":"1"},{"S":"1"}]}}}`, false},
		{"not JSON", `{"NS":[`, false},
		{"empty", ``, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := repeatsNumberInSet([]byte(tt.document)); got != tt.want {
				t.Errorf("repeatsNumberInSet(%s) = %v, want %v", tt.document, got, tt.want)
			}
		})
	}
}

// Earlier versions accepted such sets, so decoding a saved one must succeed.
func TestAttributeValueUnmarshal_DropsRepeatedNumbers(t *testing.T) {
	t.Parallel()

	var av AttributeValue
	if err := json.Unmarshal([]byte(`{"NS":["3","1","1.0","3"]}`), &av); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	if want := []string{"3", "1"}; !slices.Equal(av.NS, want) {
		t.Errorf("NS = %v, want %v", av.NS, want)
	}
}

func TestParseIonItem_RepeatedNumberInSet(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		`$ion_1_0 {Item:{pk:"a",n:$dynamodb_NS::[1,1.0]}}`,
		`$ion_1_0 {Item:{pk:"a",m:{l:[$dynamodb_NS::[10.,1d1]]}}}`,
	} {
		_, err := parseIonItem([]byte(line))

		var tableErr *TableError
		if !errors.As(err, &tableErr) || tableErr.Message != msgRepeatedNumber {
			t.Errorf("parseIonItem(%s) error = %v, want %q", line, err, msgRepeatedNumber)
		}
	}

	if _, err := parseIonItem([]byte(`$ion_1_0 {Item:{pk:"a",n:$dynamodb_NS::[1,2]}}`)); err != nil {
		t.Errorf("parseIonItem() of different numbers error = %v", err)
	}
}

func TestParseDynamoDBJSONItem_RepeatedNumberInSet(t *testing.T) {
	t.Parallel()

	_, err := parseDynamoDBJSONItem([]byte(`{"Item":{"pk":{"S":"a"},"n":{"NS":["1","1.0"]}}}`))
	if err == nil {
		t.Fatal("parseDynamoDBJSONItem() error = nil, want an error")
	}
}
