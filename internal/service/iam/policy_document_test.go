package iam

import (
	"net/url"
	"testing"
)

func TestEncodePolicyDocument(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "unreserved stay literal", in: "AZaz09-._~", want: "AZaz09-._~"},
		{name: "space is percent-20", in: "a b", want: "a%20b"},
		{name: "plus is escaped", in: "a+b", want: "a%2Bb"},
		{name: "wildcard is escaped", in: "s3:*", want: "s3%3A%2A"},
		{
			name: "json document",
			in:   `{"Version": "2012-10-17"}`,
			want: "%7B%22Version%22%3A%20%222012-10-17%22%7D",
		},
		{name: "slash is escaped", in: `{"a": "b+c/d~e"}`, want: "%7B%22a%22%3A%20%22b%2Bc%2Fd~e%22%7D"},
		{name: "multibyte", in: "日本", want: "%E6%97%A5%E6%9C%AC"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := encodePolicyDocument(tt.in)
			if got != tt.want {
				t.Errorf("encodePolicyDocument(%q) = %q, want %q", tt.in, got, tt.want)
			}

			// Clients (terraform-provider-aws) recover the document with QueryUnescape.
			back, err := url.QueryUnescape(got)
			if err != nil || back != tt.in {
				t.Errorf("round trip = %q, %v; want %q", back, err, tt.in)
			}
		})
	}
}
