package eventbridge

import (
	"testing"
	"time"
)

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
			want: `{"id":"o-1","again":"o-1","nested":{"k":"v"},"gone":""}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := buildTargetInput([]byte(event), &tt.target, matchedRule{}); string(got) != tt.want {
				t.Errorf("buildTargetInput() = %s, want %s", got, tt.want)
			}
		})
	}
}

const transformerEvent = `{"detail":{"state":"RUNNING","said":"a \"<state>\" <b> & c","order":{"id":"o-1"},` +
	`"list":["a",2],"n":2,"none":null},"source":"my.app"}`

type templateCase struct {
	name     string
	template string
	want     string
}

// assertTemplates renders each template against transformerEvent.
func assertTemplates(t *testing.T, tests []templateCase) {
	t.Helper()

	paths := map[string]string{
		"state": "$.detail.state", "said": "$.detail.said", "order": "$.detail.order",
		"list": "$.detail.list", "n": "$.detail.n", "none": "$.detail.none", "gone": "$.detail.gone",
	}
	rule := matchedRule{
		arn:        "arn:aws:events:us-east-1:000000000000:rule/example",
		name:       "example",
		ingestedAt: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC),
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			transformer := &InputTransformer{InputPathsMap: paths, InputTemplate: tt.template}

			if got := string(applyInputTransformer([]byte(transformerEvent), transformer, rule)); got != tt.want {
				t.Errorf("applyInputTransformer() = %s, want %s", got, tt.want)
			}
		})
	}
}

// TestApplyInputTransformer_Template verifies how a variable is written
// depending on where it stands in the template.
func TestApplyInputTransformer_Template(t *testing.T) {
	t.Parallel()

	assertTemplates(t, []templateCase{
		{name: "quoted string", template: `"<source> is <state>"`, want: `"<source> is RUNNING"`},
		{
			name:     "escaped quotes",
			template: `"instance \"<state>\" is <state>"`,
			want:     `"instance \"RUNNING\" is RUNNING"`,
		},
		{
			name:     "quoted and bare variables",
			template: `{"bare": <state>, "quoted": "<state>", "n": <n>, "text": "<n> of <list>"}`,
			want:     `{"bare": "RUNNING", "quoted": "RUNNING", "n": 2, "text": "2 of [a,2]"}`,
		},
		{
			name:     "object in a string loses its quotes",
			template: `{"o": <order>, "s": "order <order>"}`,
			want:     `{"o": {"id":"o-1"}, "s": "order {id:o-1}"}`,
		},
		{
			name:     "value holding a variable is not read again",
			template: `{"said": <said>, "state": <state>}`,
			want:     `{"said": "a \"<state>\" <b> & c", "state": "RUNNING"}`,
		},
		{
			name:     "a value in a string is not escaped",
			template: `"<said>"`,
			want:     `"a "<state>" <b> & c"`,
		},
		{
			name:     "null and missing",
			template: `{"none": <none>, "gone": <gone>, "text": "[<gone>]"}`,
			want:     `{"none": null, "gone": "", "text": "[]"}`,
		},
		{
			name:     "undeclared and unclosed",
			template: `"<other> <<state>> < <state"`,
			want:     `"<other> <RUNNING> < <state"`,
		},
	})
}

// TestApplyInputTransformer_Reserved verifies the variables that EventBridge
// fills itself.
func TestApplyInputTransformer_Reserved(t *testing.T) {
	t.Parallel()

	assertTemplates(t, []templateCase{
		{
			name:     "reserved rule",
			template: `{"arn": <aws.events.rule-arn>, "text": "<aws.events.rule-name> triggered"}`,
			want:     `{"arn": "arn:aws:events:us-east-1:000000000000:rule/example", "text": "example triggered"}`,
		},
		{
			name:     "reserved ingestion time",
			template: `{"at": <aws.events.event.ingestion-time>}`,
			want:     `{"at": "2030-01-02T03:04:05Z"}`,
		},
		{
			name:     "reserved event without detail",
			template: `{"e": <aws.events.event>}`,
			want:     `{"e": {"source":"my.app"}}`,
		},
		{name: "reserved whole event", template: `<aws.events.event.json>`, want: transformerEvent},
	})
}
