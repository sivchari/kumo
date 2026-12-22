package eventbridge

import (
	"testing"
)

// TestMatchEventPattern_Exists covers exists on missing parents, empty arrays
// and intermediate nodes.
func TestMatchEventPattern_Exists(t *testing.T) {
	t.Parallel()

	const detail = `{"leaf": null, "node": {"child": 1}, "empty": [], "list": [1], "objects": [{"a": 1}, {"b": 2}]}`

	tests := []struct {
		name    string
		pattern string
		want    bool
	}{
		{name: "null leaf exists", pattern: `{"leaf": [{"exists": true}]}`, want: true},
		{name: "absent below a missing parent", pattern: `{"none": {"child": [{"exists": false}]}}`, want: true},
		{name: "absent two levels below a missing parent", pattern: `{"none": {"x": {"child": [{"exists": false}]}}}`, want: true},
		{name: "present below a missing parent", pattern: `{"none": {"child": [{"exists": true}]}}`},
		{name: "value below a missing parent", pattern: `{"none": {"child": [1]}}`},
		{name: "absent below an empty array", pattern: `{"empty": {"child": [{"exists": false}]}}`, want: true},
		{name: "empty array is absent", pattern: `{"empty": [{"exists": false}]}`, want: true},
		{name: "empty array is not present", pattern: `{"empty": [{"exists": true}]}`},
		{name: "array is present", pattern: `{"list": [{"exists": true}]}`, want: true},
		{name: "array is not absent", pattern: `{"list": [{"exists": false}]}`},
		{name: "object is not a leaf", pattern: `{"node": [{"exists": true}]}`},
		{name: "object is absent as a leaf", pattern: `{"node": [{"exists": false}]}`, want: true},
		{name: "member of one object in an array", pattern: `{"objects": {"b": [2]}}`, want: true},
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
