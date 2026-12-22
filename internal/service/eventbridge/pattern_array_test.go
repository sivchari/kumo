package eventbridge

import (
	"testing"
)

// TestMatchEventPattern_ArrayConsistency verifies that the fields an $or names
// are found in the same array element as the fields beside it.
func TestMatchEventPattern_ArrayConsistency(t *testing.T) {
	t.Parallel()

	const (
		split  = `{"d": {"i": [{"a": "1"}, {"b": "2"}]}}`
		joined = `{"d": {"i": [{"a": "1", "b": "2"}, {"c": "3"}]}}`
		beside = `{"d": {"i": [{"a": "1"}, {"b": "2"}]}, "x": "y"}`
	)

	const outside = `{"d": {"i": {"a": ["1"]}}, "$or": [{"d": {"i": {"b": ["2"]}}}, {"x": ["y"]}]}`

	tests := []struct {
		name    string
		pattern string
		event   string
		want    bool
	}{
		{name: "different elements", pattern: outside, event: split},
		{name: "one element", pattern: outside, event: joined, want: true},
		{name: "alternative outside the array", pattern: outside, event: beside, want: true},
		{name: "or inside the elements", pattern: `{"d": {"i": {"a": ["1"], "$or": [{"b": ["2"]}, {"c": ["3"]}]}}}`, event: split},
		{name: "or above the array", pattern: `{"d": {"i": {"a": ["1"]}, "$or": [{"i": {"b": ["2"]}}, {"i": {"c": ["3"]}}]}}`, event: split},
		{name: "two ors over one element", pattern: `{"$or": [{"d": {"i": {"a": ["1"]}}}, {"x": ["z"]}], "d": {"$or": [{"i": {"b": ["2"]}}, {"x": ["z"]}]}}`, event: joined, want: true},
		{name: "two ors over different elements", pattern: `{"$or": [{"d": {"i": {"a": ["1"]}}}, {"x": ["z"]}], "d": {"$or": [{"i": {"b": ["2"]}}, {"x": ["z"]}]}}`, event: split},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := matchEventPattern(tt.pattern, decodeEnvelope([]byte(tt.event))); got != tt.want {
				t.Errorf("matchEventPattern(%s) = %v, want %v on %s", tt.pattern, got, tt.want, tt.event)
			}
		})
	}
}
