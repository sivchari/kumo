package eventbridge

import (
	"testing"
)

// TestMatchEventPattern_NumberRange verifies which event numbers numeric takes
// for numbers, and that large numbers are not rounded into one another
// elsewhere.
func TestMatchEventPattern_NumberRange(t *testing.T) {
	t.Parallel()

	const (
		positive = `[{"numeric": [">", 0]}]`
		zero     = `[{"numeric": ["=", 0]}]`
		other    = `[{"anything-but": [5]}]`
		large    = `[{"anything-but": [5, 9007199254740994]}]`
		beyond   = "9007199254740994"
		huge     = "1e400"
	)

	tests := []struct {
		name      string
		condition string
		number    string
		want      bool
	}{
		{name: "largest exact integer", condition: positive, number: "9007199254740992", want: true},
		{name: "integer a double rounds", condition: positive, number: "9007199254740993"},
		{name: "exact integer out of range", condition: positive, number: beyond},
		{name: "large literal written another way", condition: `[9007199254740994]`, number: "9.007199254740994e15", want: true},
		{name: "large excluded number", condition: large, number: beyond},
		{name: "other number beside a large one", condition: large, number: "7", want: true},
		{name: "small excluded number beside a large one", condition: large, number: "5"},
		{name: "rounded neighbour of a large one", condition: large, number: "9007199254740993", want: true},
		{name: "decimal", condition: positive, number: "0.1", want: true},
		{name: "too many digits", condition: positive, number: "0.10000000000000000001"},
		{name: "too large for a double", condition: positive, number: huge},
		{name: "too small for a double", condition: zero, number: "1e-999999999"},
		{name: "zero with an exponent", condition: zero, number: "0.0e999999999", want: true},
		{name: "literal is not rounded", condition: `[9007199254740992]`, number: "9007199254740993"},
		{name: "literal written the same", condition: `[1e400]`, number: huge, want: true},
		{name: "literal written another way", condition: `[10]`, number: "1e1", want: true},
		{name: "anything-but a number", condition: other, number: huge, want: true},
		{name: "exists", condition: `[{"exists": true}]`, number: huge, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			event := decodeEnvelope([]byte(`{"n": ` + tt.number + `}`))
			if got := matchEventPattern(`{"n": `+tt.condition+`}`, event); got != tt.want {
				t.Errorf("matchEventPattern(%s) = %v, want %v for %s", tt.condition, got, tt.want, tt.number)
			}
		})
	}
}

// TestBuildTargetInput_LargeNumber verifies that InputPath and InputTransformer
// pass on a number that a float64 cannot hold.
func TestBuildTargetInput_LargeNumber(t *testing.T) {
	t.Parallel()

	body := []byte(`{"detail": {"n": 1e400, "id": 9007199254740993}}`)

	tests := []struct {
		name   string
		target Target
		want   string
	}{
		{name: "input path", target: Target{InputPath: "$.detail"}, want: `{"id":9007199254740993,"n":1e400}`},
		{
			name:   "input transformer",
			target: Target{InputTransformer: &InputTransformer{InputPathsMap: map[string]string{"n": "$.detail.n"}, InputTemplate: `{"n":<n>}`}},
			want:   `{"n":1e400}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := string(buildTargetInput(body, &tt.target)); got != tt.want {
				t.Errorf("buildTargetInput = %s, want %s", got, tt.want)
			}
		})
	}
}
