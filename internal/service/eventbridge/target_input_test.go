package eventbridge

import "testing"

// TestBuildTargetInput_Selection verifies what a target receives for its Input,
// InputPath and InputTransformer.
func TestBuildTargetInput_Selection(t *testing.T) {
	t.Parallel()

	const event = `{"source":"my.app","detail":{"id":"o-1","items":[{"id":"a"},["b","c"]],"note":null,"nested":{"k":"v"}}}`

	tests := []struct {
		name   string
		target Target
		want   string
	}{
		{name: "whole event", want: event},
		{name: "constant input", target: Target{Input: `{"static":true}`}, want: `{"static":true}`},
		{name: "path of the root", target: Target{InputPath: "$"}, want: event},
		{name: "path of an object", target: Target{InputPath: "$.detail.nested"}, want: `{"k":"v"}`},
		{name: "path of a string", target: Target{InputPath: "$.detail.id"}, want: `"o-1"`},
		{name: "path through an index", target: Target{InputPath: "$.detail.items[0].id"}, want: `"a"`},
		{name: "path through two indices", target: Target{InputPath: "$.detail.items[1][1]"}, want: `"c"`},
		{name: "path of a null", target: Target{InputPath: "$.detail.note"}, want: `null`},
		{name: "path past the last element", target: Target{InputPath: "$.detail.items[2]"}, want: `[]`},
		{name: "path that selects nothing", target: Target{InputPath: "$.detail.missing"}, want: `[]`},
		{
			name: "transformer",
			target: Target{InputTransformer: &InputTransformer{
				InputPathsMap: map[string]string{"id": "$.detail.id", "nested": "$.detail.nested", "gone": "$.detail.gone"},
				InputTemplate: `{"id":<id>,"again":<id>,"nested":<nested>,"gone":<gone>}`,
			}},
			want: `{"id":"o-1","again":"o-1","nested":{"k":"v"},"gone":null}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := buildTargetInput([]byte(event), &tt.target); string(got) != tt.want {
				t.Errorf("buildTargetInput() = %s, want %s", got, tt.want)
			}
		})
	}
}
