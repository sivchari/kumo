package eventbridge

import (
	"testing"
)

// TestMatchEventPattern_ValueTypes covers values whose type differs from the
// operand's, and $or branches that are not patterns.
func TestMatchEventPattern_ValueTypes(t *testing.T) {
	t.Parallel()

	const detail = `{"none": null, "number": 7, "flag": true, "empty": "", "prefix": "p", "other": "o"}`

	tests := []struct {
		name    string
		pattern string
		want    bool
	}{
		{name: "null is not below a number", pattern: `{"none": [{"numeric": ["<", 5]}]}`},
		{name: "null is not the empty prefix", pattern: `{"none": [{"prefix": ""}]}`},
		{name: "null is not the empty string", pattern: `{"none": [""]}`},
		{name: "null matches null", pattern: `{"none": [null]}`, want: true},
		{name: "number is anything but a string", pattern: `{"number": [{"anything-but": "x"}]}`, want: true},
		{name: "number is anything but strings", pattern: `{"number": [{"anything-but": ["7", "x"]}]}`, want: true},
		{name: "string is anything but a number", pattern: `{"other": [{"anything-but": 7}]}`, want: true},
		{name: "null is anything but a string", pattern: `{"none": [{"anything-but": "x"}]}`, want: true},
		{name: "boolean is anything but numbers", pattern: `{"flag": [{"anything-but": [1]}]}`, want: true},
		{name: "number is not anything but itself", pattern: `{"number": [{"anything-but": [7]}]}`},
		{name: "null in $or does not match", pattern: `{"$or": [null, {"number": [8]}]}`},
		{name: "empty object in $or does not match", pattern: `{"$or": [{}, {"number": [8]}]}`},
		{name: "reserved name makes $or a field", pattern: `{"$or": [{"prefix": ["p"]}, {"other": ["o"]}]}`},
		{name: "nested reserved name makes $or a field", pattern: `{"$or": [{"x": {"numeric": [1]}}, {"other": ["o"]}]}`},
		{name: "or of fields", pattern: `{"$or": [{"number": [8]}, {"other": ["o"]}]}`, want: true},
	}

	event := decodeEnvelope([]byte(`{"detail": ` + detail + `}`))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pattern := `{"detail": ` + tt.pattern + `}`
			if got := matchEventPattern(pattern, event); got != tt.want {
				t.Errorf("matchEventPattern(%s) = %v, want %v", pattern, got, tt.want)
			}
		})
	}
}
