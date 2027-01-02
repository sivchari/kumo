package sesv2

import "testing"

func TestRenderTemplate(t *testing.T) {
	const (
		ada   = `{"name":"Ada"}`
		items = `{"items":["a"]}`
		text  = "Hello"
	)

	tests := []struct {
		name, source, data, want string
		wantError                bool
	}{
		{name: "spaces and repeats", source: "Hi {{ name }} {{name}}", data: ada, want: "Hi Ada Ada"},
		{name: "large number and boolean", source: "{{count}} {{active}}", data: `{"count":9007199254740993,"active":false}`, want: "9007199254740993 false"},
		{name: "null", source: "[{{name}}]", data: `{"name":null}`, want: "[]"},
		{name: "braces in a value", source: "{{name}}", data: `{"name":"{{other}}"}`, want: "{{other}}"},
		{name: "no data", source: text, want: text},
		{name: "this", source: "{{this.name}}", data: ada, want: "Ada"},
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
	}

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
