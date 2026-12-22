package eventbridge

import (
	"testing"
)

// TestMatchEventPattern_LargeNumber verifies that a number too large for a
// float64 is not taken for a number, and matches the literal written the same
// way.
func TestMatchEventPattern_LargeNumber(t *testing.T) {
	t.Parallel()

	const huge = "1e400"

	tests := []struct {
		name      string
		condition string
		want      bool
	}{
		{name: "numeric", condition: `[{"numeric": [">", 0]}]`},
		{name: "literal written the same", condition: `[1e400]`, want: true},
		{name: "anything-but a number", condition: `[{"anything-but": [5]}]`, want: true},
		{name: "exists", condition: `[{"exists": true}]`, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			event := decodeEnvelope([]byte(`{"n": ` + huge + `}`))
			if got := matchEventPattern(`{"n": `+tt.condition+`}`, event); got != tt.want {
				t.Errorf("matchEventPattern(%s) = %v, want %v", tt.condition, got, tt.want)
			}
		})
	}
}
