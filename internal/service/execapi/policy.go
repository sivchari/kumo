package execapi

import (
	"encoding/json"
	"strings"
)

// actionInvoke is the IAM action a caller needs to invoke a method or route.
const actionInvoke = "execute-api:invoke"

// Allows reports whether the document permits invoking arn: a matching Allow and
// no matching Deny.
func (d PolicyDocument) Allows(arn string) bool {
	allowed := false

	for _, statement := range d.Statement {
		if !statement.matches(arn) {
			continue
		}

		switch statement.Effect {
		case "Deny":
			return false
		case "Allow":
			allowed = true
		}
	}

	return allowed
}

// matches reports whether the statement is about invoking arn. A statement
// without an Action is taken to be about it.
func (s PolicyStatement) matches(arn string) bool {
	return s.matchesAction() && matchesAny(rawToStrings(s.Resource), arn)
}

func (s PolicyStatement) matchesAction() bool {
	actions := rawToStrings(s.Action)
	for i := range actions {
		actions[i] = strings.ToLower(actions[i]) // IAM actions ignore case
	}

	return len(s.Action) == 0 || matchesAny(actions, actionInvoke)
}

// matchesAny reports whether s matches one of the IAM patterns.
func matchesAny(patterns []string, s string) bool {
	for _, pattern := range patterns {
		if wildcardMatch(pattern, s) {
			return true
		}
	}

	return false
}

// rawToStrings normalizes a JSON value that may be a string or an array of
// strings into a slice.
func rawToStrings(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}

	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return []string{single}
	}

	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		return many
	}

	return nil
}

// wildcardMatch reports whether s matches an IAM pattern where '*' matches any
// sequence of characters and '?' matches any single character.
func wildcardMatch(pattern, s string) bool {
	var (
		i, j int
		star = -1
		mark int
	)

	for i < len(s) {
		switch {
		case j < len(pattern) && (pattern[j] == '?' || pattern[j] == s[i]):
			i++
			j++
		case j < len(pattern) && pattern[j] == '*':
			star = j
			mark = i
			j++
		case star != -1:
			j = star + 1
			mark++
			i = mark
		default:
			return false
		}
	}

	for j < len(pattern) && pattern[j] == '*' {
		j++
	}

	return j == len(pattern)
}
