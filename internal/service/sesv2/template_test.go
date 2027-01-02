package sesv2

import "testing"

type renderCase struct {
	name, source, data, want string
	wantError                bool
}

const (
	ada   = `{"name":"Ada"}`
	items = `{"items":["a"]}`
)

func checkRendering(t *testing.T, tests []renderCase) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := renderTemplate(&EmailTemplateContent{Subject: tt.source}, tt.data)

			switch {
			case tt.wantError:
				if err == nil {
					t.Errorf("rendered %q, want an error", got.Subject)
				}
			case err != nil:
				t.Error(err)
			case got.Subject != tt.want:
				t.Errorf("rendered %q, want %q", got.Subject, tt.want)
			}
		})
	}
}

func TestRenderTemplate(t *testing.T) {
	const text = "Hello"

	checkRendering(t, []renderCase{
		{name: "spaces and repeats", source: "Hi {{ name }} {{name}}", data: ada, want: "Hi Ada Ada"},
		{name: "large number and boolean", source: "{{count}} {{active}}", data: `{"count":9007199254740993,"active":false}`, want: "9007199254740993 false"},
		{name: "null", source: "[{{name}}]", data: `{"name":null}`, want: "[]"},
		{name: "braces in a value", source: "{{name}}", data: `{"name":"{{other}}"}`, want: "{{other}}"},
		{name: "no data", source: text, want: text},
		{name: "this", source: "{{this.name}}", data: ada, want: "Ada"},
		{name: "bare this is not a scalar", source: "{{this}}", data: ada, wantError: true},
		{name: "raw value", source: "{{{name}}} {{{ name }}}", data: `{"name":"<b>"}`, want: "<b> <b>"},
		{name: "raw helper", source: "{{{#if name}}}", data: ada, wantError: true},
		{name: "array index", source: "{{items.0}} {{items.[1].name}}", data: `{"items":["a",{"name":"b"}]}`, want: "a b"},
		{name: "escaped", source: `\{{name}} {{name}}`, data: ada, want: "{{name}} Ada"},
		{name: "escaped backslash", source: `\\{{name}}`, data: ada, want: `\Ada`},
		{name: "index out of range", source: "{{items.1}}", data: items, wantError: true},
		{name: "index not a number", source: "{{items.x}}", data: items, wantError: true},
		{name: "unterminated bracket", source: "{{items.[0}}", data: items, wantError: true},
		{name: "unclosed placeholder", source: "{{name", wantError: true},
		{name: "object value", source: "{{user}}", data: `{"user":{}}`, wantError: true},
		{name: "null data", source: text, data: `null`, wantError: true},
		{name: "data after the object", source: text, data: `{} {}`, wantError: true},
	})
}

func TestRenderTemplate_Blocks(t *testing.T) {
	const conditions = "{{#if a}}a{{else}}A{{/if}}{{#if b}}b{{else}}B{{/if}}{{#if c}}c{{else}}C{{/if}}{{#if d}}d{{else}}D{{/if}}"

	checkRendering(t, []renderCase{
		{name: "if by value", source: conditions, data: `{"a":"x","b":1,"c":[0],"d":{}}`, want: "abcd"},
		{name: "if by empty value", source: conditions, data: `{"a":"","b":0,"c":[],"d":null}`, want: "ABCD"},
		{name: "if without the value", source: conditions, data: `{}`, want: "ABCD"},
		{name: "each of a list", source: "{{#each items}}<{{this}}>{{else}}none{{/each}}", data: `{"items":["a","b"]}`, want: "<a><b>"},
		{name: "each of an object", source: "{{#each o}}{{n}}{{/each}}", data: `{"o":{"b":{"n":2},"a":{"n":1}}}`, want: "12"},
		{name: "each of nothing", source: "{{#each items}}x{{else}}none{{/each}}", data: `{"items":[]}`, want: "none"},
		{name: "each does not look outside", source: "{{#each items}}{{name}}{{/each}}", data: `{"items":[{}],"name":"Ada"}`, wantError: true},
		{name: "standalone lines", source: "a\n  {{#if x}}  \r\nb\n{{else}}\nc\n{{/if}}\nd", data: `{"x":true}`, want: "a\nb\nd"},
		{name: "adjacent standalone lines", source: "{{#if x}}\n{{#each x}}\n{{this}}\n{{/each}}\n{{/if}}\n", data: `{"x":["a"]}`, want: "a\n"},
		{name: "tags within a line", source: "a {{#if x}}b{{/if}}\nc", data: `{"x":true}`, want: "a b\nc"},
	})
}

func TestRenderTemplate_Partials(t *testing.T) {
	checkRendering(t, []renderCase{
		{name: "partial", source: `{{#* inline "who"}}{{name}}{{/inline}}{{> who}} and {{>who}}`, data: ada, want: "Ada and Ada"},
		{name: "partial of the item", source: `{{#* inline 'who'}}{{name}};{{/inline}}{{#each all}}{{> who}}{{/each}}`, data: `{"all":[{"name":"a"},{"name":"b"}]}`, want: "a;b;"},
		{name: "undefined partial", source: "{{> who}}", wantError: true},
		{name: "partial calling itself", source: `{{#* inline "p"}}{{> p}}{{/inline}}{{> p}}`, wantError: true},
		{name: "partial calling itself twice", source: `{{#* inline "p"}}{{> p}}{{> p}}{{/inline}}{{> p}}`, wantError: true},
		{name: "unnamed partial", source: "{{#* inline who}}{{/inline}}", wantError: true},
	})
}

func TestRenderTemplate_Unsupported(t *testing.T) {
	checkRendering(t, []renderCase{
		{name: "unclosed block", source: "{{#if x}}", wantError: true},
		{name: "other block closed", source: "{{#if x}}{{/each}}", wantError: true},
		{name: "end without a block", source: "{{/if}}", wantError: true},
		{name: "else without a block", source: "{{else}}", wantError: true},
		{name: "else twice", source: "{{#if x}}{{else}}{{else}}{{/if}}", wantError: true},
		{name: "condition of another form", source: "{{#if a b}}{{/if}}", wantError: true},
		{name: "unsupported helper", source: "{{#unless x}}{{/unless}}", wantError: true},
		{name: "parent path", source: "{{#each items}}{{../name}}{{/each}}", data: items, wantError: true},
		{name: "loop variable", source: "{{#each items}}{{@index}}{{/each}}", data: items, wantError: true},
		{name: "error in a branch not taken", source: "{{#if x}}{{a b}}{{/if}}", wantError: true},
	})
}
