package cognito

import (
	"errors"
	"strings"
	"testing"
)

func TestParseUserFilter(t *testing.T) {
	t.Parallel()

	longest := `name = "` + strings.Repeat("é", maxFilterLength-len(`name = ""`)) + `"`

	tests := []struct {
		filter string
		want   userFilter
	}{
		{filter: ""},
		{filter: `email = "a@example.com"`, want: userFilter{attribute: attrNameEmail, value: "a@example.com"}},
		{filter: `email^="a"`, want: userFilter{attribute: attrNameEmail, value: "a", prefix: true}},
		{filter: `"email"^="testuser"`, want: userFilter{attribute: attrNameEmail, value: "testuser", prefix: true}},
		{filter: `  given_name   =   "Jon"  `, want: userFilter{attribute: "given_name", value: "Jon"}},
		{filter: `name = "Conan \"Bo\" O'Brien"`, want: userFilter{attribute: attrNameFullName, value: `Conan "Bo" O'Brien`}},
		{filter: `name = "a\\"`, want: userFilter{attribute: attrNameFullName, value: `a\`}},
		{filter: `name = "a\b"`, want: userFilter{attribute: attrNameFullName, value: `a\b`}},
		{filter: `name = "a = b"`, want: userFilter{attribute: attrNameFullName, value: "a = b"}},
		{filter: `name = ""`, want: userFilter{attribute: attrNameFullName}},
		{filter: `cognito:user_status = "CONFIRMED"`, want: userFilter{attribute: "cognito:user_status", value: "CONFIRMED"}},
	}

	for _, tt := range tests {
		got, err := parseUserFilter(tt.filter)
		if err != nil || got != tt.want {
			t.Errorf("parseUserFilter(%q) = %+v, %v, want %+v", tt.filter, got, err, tt.want)
		}
	}

	if _, err := parseUserFilter(longest); err != nil {
		t.Errorf("parseUserFilter of %d characters: %v", maxFilterLength, err)
	}
}

func TestParseUserFilter_Errors(t *testing.T) {
	t.Parallel()

	const (
		unparsable = "Error while parsing filter."
		tooLong    = "Filter must be at most 256 characters."
	)

	tests := []struct {
		filter, want string
	}{
		{filter: "   ", want: unparsable},
		{filter: `email = a@example.com`, want: unparsable},
		{filter: `email = 'a'`, want: unparsable},
		{filter: `email = "a`, want: unparsable},
		{filter: `email = "a\"`, want: unparsable},
		{filter: `email = "a"b"`, want: unparsable},
		{filter: `email != "a"`, want: unparsable},
		{filter: `email "a"`, want: unparsable},
		{filter: `= "a"`, want: unparsable},
		{filter: `"email = "a"`, want: unparsable},
		{filter: `email = "a" name = "b"`, want: unparsable},
		{filter: `custom:tier = "gold"`, want: "Invalid search attribute: custom:tier"},
		{filter: `address = "x"`, want: "Invalid search attribute: address"},
		{filter: `Email = "a"`, want: "Invalid search attribute: Email"},
		{filter: `name = "` + strings.Repeat("a", maxFilterLength) + `"`, want: tooLong},
	}

	for _, tt := range tests {
		_, err := parseUserFilter(tt.filter)

		var svcErr *ServiceError
		if !errors.As(err, &svcErr) || svcErr.Code != errInvalidParameter || svcErr.Message != tt.want {
			t.Errorf("parseUserFilter(%q) error = %v, want %s %q", tt.filter, err, errInvalidParameter, tt.want)
		}
	}
}

func TestUserFilter_Matches(t *testing.T) {
	t.Parallel()

	user := &User{
		Username:   "Alice",
		Sub:        "1f2e-AB",
		Enabled:    true,
		UserStatus: UserStatusConfirmed,
		Attributes: []UserAttribute{{Name: attrNameEmail, Value: "Alice@Example.com"}, {Name: "given_name", Value: "Alice"}},
	}

	tests := []struct {
		filter string
		want   bool
	}{
		{filter: "", want: true},
		{filter: `username = "Alice"`, want: true},
		{filter: `username = "alice"`},
		{filter: `username ^= "Al"`, want: true},
		{filter: `username ^= "al"`},
		{filter: `email = "alice@example.com"`, want: true},
		{filter: `email ^= "ALICE@"`, want: true},
		{filter: `email = "alice"`},
		{filter: `status = "Enabled"`, want: true},
		{filter: `status = "enabled"`},
		{filter: `status = "Disabled"`},
		{filter: `cognito:user_status = "confirmed"`, want: true},
		{filter: `cognito:user_status ^= "CONF"`, want: true},
		{filter: `sub = "1f2e-ab"`, want: true},
		{filter: `given_name ^= ""`, want: true},
		{filter: `family_name ^= ""`},
	}

	for _, tt := range tests {
		filter, err := parseUserFilter(tt.filter)
		if err != nil {
			t.Fatalf("parseUserFilter(%q): %v", tt.filter, err)
		}

		if got := filter.matches(user); got != tt.want {
			t.Errorf("%q matches = %v, want %v", tt.filter, got, tt.want)
		}
	}
}
