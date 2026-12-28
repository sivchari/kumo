package secretsmanager

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
)

func TestGetRandomPassword_CharacterTypes(t *testing.T) {
	t.Parallel()

	upper, lower, digit := unicode.IsUpper, unicode.IsLower, unicode.IsDigit
	mark := func(r rune) bool { return strings.ContainsRune(punctuation, r) }

	tests := []struct {
		name    string
		req     body
		want    []func(rune) bool // types every password must contain
		exclude string
	}{
		{
			name: "every type by default",
			req:  body{memberLength: 4},
			want: []func(rune) bool{upper, lower, digit, mark},
		},
		{
			name:    "excluded characters stay out",
			req:     body{memberLength: 4, memberExclude: "ABCDEFGHIJKLMNOPQRSTUVWXY"},
			want:    []func(rune) bool{upper, lower, digit, mark},
			exclude: "ABCDEFGHIJKLMNOPQRSTUVWXY",
		},
		{
			name:    "a type with every character excluded",
			req:     body{memberLength: 3, memberExclude: "0123456789"},
			want:    []func(rune) bool{upper, lower, mark},
			exclude: "0123456789",
		},
	}

	// The characters are random, so one password proves little.
	const passwords = 200

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := New(NewMemoryStorage(""), "")

			for range passwords {
				var resp GetRandomPasswordResponse

				w := call(t, svc, actionGetRandomPassword, tt.req)
				if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
					t.Fatalf("response %q: %v", w.Body.String(), err)
				}

				for i, has := range tt.want {
					if !strings.ContainsFunc(resp.RandomPassword, has) {
						t.Fatalf("password %q lacks type %d", resp.RandomPassword, i)
					}
				}

				if tt.exclude != "" && strings.ContainsAny(resp.RandomPassword, tt.exclude) {
					t.Fatalf("password %q has an excluded character", resp.RandomPassword)
				}
			}
		})
	}
}
