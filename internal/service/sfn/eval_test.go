package sfn

import (
	"encoding/json"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// evaluateRule evaluates a Choice rule against an input, both as JSON.
func evaluateRule(t *testing.T, rule, input string) (bool, error) {
	t.Helper()

	var (
		parsed choiceRule
		data   map[string]any
	)

	if err := json.Unmarshal([]byte(rule), &parsed); err != nil {
		t.Fatalf("rule %s: %v", rule, err)
	}

	if err := json.Unmarshal([]byte(input), &data); err != nil {
		t.Fatalf("input %s: %v", input, err)
	}

	return evaluateChoiceRule(&parsed, data)
}

// Every ordering operator, with a literal and with a Path operand, against a
// value below, equal to and above the operand.
func TestEvaluateChoiceRule_Comparisons(t *testing.T) {
	t.Parallel()

	types := []struct{ name, below, equal, operand, above string }{
		{"String", `"a"`, `"b"`, `"b"`, `"c"`},
		{"Numeric", `-3`, `2`, `2.0`, `10`},
		// In time order the offsets reverse the order of the strings.
		{
			"Timestamp", `"2020-06-01T05:00:00+09:00"`, `"2020-06-01T09:00:00+09:00"`,
			`"2020-06-01T00:00:00Z"`, `"2020-05-31T23:00:00-05:00"`,
		},
	}
	operators := map[string][3]bool{
		"Equals":            {false, true, false},
		"LessThan":          {true, false, false},
		"LessThanEquals":    {true, true, false},
		"GreaterThan":       {false, false, true},
		"GreaterThanEquals": {false, true, true},
	}

	for _, typ := range types {
		for operator, want := range operators {
			literal := fmt.Sprintf(`{"Variable": "$.v", "%s%s": %s}`, typ.name, operator, typ.operand)
			path := fmt.Sprintf(`{"Variable": "$.v", "%s%sPath": "$.o"}`, typ.name, operator)

			for _, rule := range []string{literal, path} {
				for i, value := range []string{typ.below, typ.equal, typ.above} {
					input := fmt.Sprintf(`{"v": %s, "o": %s}`, value, typ.operand)

					got, err := evaluateRule(t, rule, input)
					if err != nil || got != want[i] {
						t.Errorf("%s with %s = %v, %v, want %v", rule, input, got, err, want[i])
					}
				}
			}
		}
	}
}

func TestEvaluateChoiceRule_Operators(t *testing.T) {
	t.Parallel()

	rules := []struct{ rule, matches, differs string }{
		{`"And": [{"Variable": "$.n", "NumericGreaterThan": 0}, {"Variable": "$.n", "NumericLessThan": 9}]`, `{"n": 5}`, `{"n": 20}`},
		{`"Or": [{"Variable": "$.n", "NumericLessThan": 0}, {"Variable": "$.n", "NumericGreaterThan": 9}]`, `{"n": 20}`, `{"n": 5}`},
		{`"Not": {"Variable": "$.n", "NumericEquals": 1}`, `{"n": 2}`, `{"n": 1}`},
		{`"Variable": "$.v", "BooleanEquals": false`, `{"v": false}`, `{"v": "false"}`},
		{`"Variable": "$.v", "BooleanEqualsPath": "$.o"`, `{"v": true, "o": true}`, `{"v": true, "o": false}`},
		{`"Variable": "$.v", "IsPresent": false`, `{}`, `{"v": null}`},
		{`"Variable": "$.v", "IsNull": false`, `{"v": 0}`, `{"v": null}`},
		{`"Variable": "$.v", "IsNumeric": false`, `{"v": "1"}`, `{"v": 2}`},
		{`"Variable": "$.v", "IsString": false`, `{"v": 1}`, `{"v": "x"}`},
		{`"Variable": "$.v", "IsBoolean": false`, `{"v": "true"}`, `{"v": true}`},
		{`"Variable": "$.v", "IsTimestamp": false`, `{"v": "tomorrow"}`, `{"v": "2020-01-01T00:00:00Z"}`},
		{`"Variable": "$.v", "NumericEquals": 1`, `{"v": 1}`, `{"v": "1"}`},
		{`"Variable": "$.v", "NumericEqualsPath": "$.o"`, `{"v": 0, "o": 0}`, `{"v": 0, "o": "0"}`},
		{`"Variable": "$.v", "StringMatches": "log.txt"`, `{"v": "log.txt"}`, `{"v": "log.txt.gz"}`},
		{`"Variable": "$.v", "StringMatches": "log-*.txt"`, `{"v": "log-1.txt"}`, `{"v": "log-1.csv"}`},
		{`"Variable": "$.v", "StringMatches": "a*mid*z"`, `{"v": "a-mid-z"}`, `{"v": "a-z"}`},
		{`"Variable": "$.v", "StringMatches": "ab*ba"`, `{"v": "abba"}`, `{"v": "aba"}`},
		{`"Variable": "$.v", "StringMatches": "a\\*b"`, `{"v": "a*b"}`, `{"v": "axb"}`},
	}

	for _, r := range rules {
		rule := "{" + r.rule + "}"

		for input, want := range map[string]bool{r.matches: true, r.differs: false} {
			got, err := evaluateRule(t, rule, input)
			if err != nil || got != want {
				t.Errorf("%s with %s = %v, %v, want %v", rule, input, got, err, want)
			}
		}
	}
}

// A rule that cannot be evaluated fails the execution instead of not matching.
func TestEvaluateChoiceRule_Errors(t *testing.T) {
	t.Parallel()

	rules := map[string]string{
		"missing Variable":             `{"Variable": "$.nope", "NumericEquals": 1}`,
		"missing operand Path":         `{"Variable": "$.v", "NumericEqualsPath": "$.nope"}`,
		"missing string operand Path":  `{"Variable": "$.s", "StringEqualsPath": "$.nope"}`,
		"unknown StringMatches escape": `{"Variable": "$.s", "StringMatches": "a\\b"}`,
	}

	for name, rule := range rules {
		if got, err := evaluateRule(t, rule, `{"v": 1, "s": "ab"}`); err == nil {
			t.Errorf("%s: got %v, want an error", name, got)
		}
	}
}

func TestResolveEffectiveInput_RejectsPaths(t *testing.T) {
	t.Parallel()

	states := []string{
		`{"InputPath": "$x"}`,
		`{"InputPath": "x"}`,
		`{"Parameters": {"v.$": "$$.Execution.Id"}}`,
		`{"Parameters": {"v.$": 1}}`,
	}

	for _, definition := range states {
		var state stateDefinition
		if err := json.Unmarshal([]byte(definition), &state); err != nil {
			t.Fatal(err)
		}

		got, err := resolveEffectiveInput(state.InputPath, state.Parameters, `{"x": 1}`, nil)
		if err == nil {
			t.Errorf("%s: got %s, want an error", definition, got)
		}
	}
}

func TestApplyResultPath_DoesNotFit(t *testing.T) {
	t.Parallel()

	for path, input := range map[string]string{`"$.a"`: `[1]`, `"$.a.b"`: `{"a": 1}`} {
		got, err := applyResultPath(json.RawMessage(path), input, `2`)
		if err == nil || executionErrorCode(err) != "States.ResultPathMatchFailure" {
			t.Errorf("%s on %s: got %s, %v, want States.ResultPathMatchFailure", path, input, got, err)
		}
	}
}

func TestWaitDuration(t *testing.T) {
	t.Parallel()

	// The bubble's clock starts at midnight UTC on 2000-01-01.
	const input = `{"s": 7, "at": "2000-01-01T00:00:09Z", "word": "soon"}`

	synctest.Test(t, func(t *testing.T) {
		tests := []struct {
			state   string
			want    time.Duration
			wantErr bool
		}{
			{state: `{"Seconds": 30}`, want: 30 * time.Second},
			{state: `{"SecondsPath": "$.s"}`, want: 7 * time.Second},
			{state: `{"Timestamp": "2000-01-01T09:01:00+09:00"}`, want: time.Minute},
			{state: `{"Timestamp": "1999-01-01T00:00:00Z"}`},
			{state: `{"TimestampPath": "$.at"}`, want: 9 * time.Second},
			{state: `{"Seconds": -1}`, wantErr: true},
			{state: `{"SecondsPath": "$.word"}`, wantErr: true},
			{state: `{"Timestamp": "soon"}`, wantErr: true},
		}

		for _, tt := range tests {
			var state stateDefinition
			if err := json.Unmarshal([]byte(tt.state), &state); err != nil {
				t.Fatal(err)
			}

			got, err := waitDuration(&state, input)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("%s: got %v, %v, want %v (error %v)", tt.state, got, err, tt.want, tt.wantErr)
			}
		}
	})
}
