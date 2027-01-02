package elbv2

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Requests are read from the Query form, not from the JSON body the dispatcher
// makes of it: that conversion turns "8081" into a number and "true" into a
// boolean before the type of the member is known.

// structMembers returns the members of the structure name, keyed without its
// prefix, and nil when the form has none.
func structMembers(form url.Values, name string) url.Values {
	var out url.Values

	for key, values := range form {
		if rest, ok := strings.CutPrefix(key, name+"."); ok {
			if out == nil {
				out = url.Values{}
			}

			out[rest] = values
		}
	}

	return out
}

// listEntries returns the entries of name.<kind>.N in the order of N. The
// number only orders the entries, so a huge one allocates nothing.
func listEntries(form url.Values, name, kind string) []url.Values {
	byNumber := map[int]url.Values{}

	for key, values := range form {
		rest, ok := strings.CutPrefix(key, name+"."+kind+".")
		if !ok {
			continue
		}

		number, member, _ := strings.Cut(rest, ".")

		n, err := strconv.Atoi(number)
		if err != nil {
			continue
		}

		if byNumber[n] == nil {
			byNumber[n] = url.Values{}
		}

		byNumber[n][member] = values
	}

	out := make([]url.Values, 0, len(byNumber))
	for _, n := range slices.Sorted(maps.Keys(byNumber)) {
		out = append(out, byNumber[n])
	}

	return out
}

// memberList returns the structures of the list name.
func memberList(form url.Values, name string) []url.Values {
	return listEntries(form, name, "member")
}

// stringList returns the strings of the list name.
func stringList(form url.Values, name string) []string {
	entries := memberList(form, name)
	out := make([]string, 0, len(entries))

	for _, entry := range entries {
		// A scalar entry has no member name below its number.
		out = append(out, entry.Get(""))
	}

	return out
}

// stringMap returns the entries of the map name, and nil when it has none.
func stringMap(form url.Values, name string) map[string]string {
	var out map[string]string

	for _, entry := range listEntries(form, name, "entry") {
		if out == nil {
			out = map[string]string{}
		}

		out[entry.Get("key")] = entry.Get("value")
	}

	return out
}

// intMember returns the integer at key, and zero when the form has none.
func intMember(form url.Values, key string) (int, error) {
	raw := form.Get(key)
	if raw == "" {
		return 0, nil
	}

	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, &Error{Code: errValidation, Message: fmt.Sprintf("%s must be an integer, got '%s'", key, raw)}
	}

	return n, nil
}

// boolMember returns the boolean at key, and false when the form has none.
func boolMember(form url.Values, key string) (bool, error) {
	raw := form.Get(key)
	if raw == "" {
		return false, nil
	}

	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, &Error{Code: errValidation, Message: fmt.Sprintf("%s must be a boolean, got '%s'", key, raw)}
	}

	return b, nil
}
