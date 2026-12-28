package cognito

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxFilterLength is the most characters that a ListUsers filter may have.
const maxFilterLength = 256

// The searchable attributes that are properties of a user, not attributes of
// its profile, and the full name.
const (
	filterUsername   = "username"
	filterStatus     = "status"
	filterUserStatus = "cognito:user_status"
	attrNameFullName = "name"
)

// userFilterPattern splits a filter into the quote before its attribute, the
// attribute, the quote after it, the operator and the value, in which a
// backslash escapes what follows.
var userFilterPattern = regexp.MustCompile(`^\s*("?)([^\s"=^]+)("?)\s*(\^?=)\s*"((?:[^"\\]|\\.)*)"\s*$`)

// filterEscapes undoes the escapes of a filter value. A backslash before any
// other character stands for itself.
var filterEscapes = strings.NewReplacer(`\"`, `"`, `\\`, `\`)

// searchableAttributes are the attributes that ListUsers filters on. Custom
// attributes are not among them.
var searchableAttributes = []string{
	filterUsername, attrNameEmail, attrNamePhoneNumber, attrNameFullName, "given_name", "family_name",
	"preferred_username", filterUserStatus, filterStatus, attrNameSub,
}

// userFilter selects the users that ListUsers returns. The zero value selects
// all of them.
type userFilter struct {
	attribute string
	value     string
	prefix    bool
}

// parseUserFilter reads a ListUsers filter, such as email ^= "admin". An empty
// one selects all users; one that cannot be read, or that names an attribute
// that is not searchable, is an InvalidParameterException.
func parseUserFilter(filter string) (userFilter, error) {
	invalid := func(message string) (userFilter, error) {
		return userFilter{}, &ServiceError{Code: errInvalidParameter, Message: message}
	}

	if filter == "" {
		return userFilter{}, nil
	}

	if utf8.RuneCountInString(filter) > maxFilterLength {
		return invalid(fmt.Sprintf("Filter must be at most %d characters.", maxFilterLength))
	}

	parts := userFilterPattern.FindStringSubmatch(filter)
	if len(parts) == 0 || parts[1] != parts[3] {
		return invalid("Error while parsing filter.")
	}

	if !slices.Contains(searchableAttributes, parts[2]) {
		return invalid("Invalid search attribute: " + parts[2])
	}

	return userFilter{attribute: parts[2], value: filterEscapes.Replace(parts[5]), prefix: parts[4] == "^="}, nil
}

// matches reports whether the filter selects user. All but username and status
// are compared without regard to case.
func (f userFilter) matches(user *User) bool {
	if f.attribute == "" {
		return true
	}

	got, ok := f.valueOf(user)
	if !ok {
		return false
	}

	want := f.value
	if f.attribute != filterUsername && f.attribute != filterStatus {
		got, want = strings.ToLower(got), strings.ToLower(want)
	}

	if f.prefix {
		return strings.HasPrefix(got, want)
	}

	return got == want
}

// valueOf returns what the filter compares of user, and whether user has it.
func (f userFilter) valueOf(user *User) (string, bool) {
	switch f.attribute {
	case filterUsername:
		return user.Username, true
	case filterUserStatus:
		return string(user.UserStatus), true
	case filterStatus:
		if user.Enabled {
			return "Enabled", true
		}

		return "Disabled", true
	}

	// The attributes that responses give, which include sub.
	for _, attribute := range userAttributesOutput(user) {
		if attribute.Name == f.attribute {
			return attribute.Value, true
		}
	}

	return "", false
}
