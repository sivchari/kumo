package eventbridge

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
)

// orOperator is the pattern key whose value lists alternative sets of fields.
const orOperator = "$or"

// decodeEnvelope decodes the envelope of an event for matching, so that it is
// parsed once however many rules it is matched against.
func decodeEnvelope(envelope []byte) map[string]any {
	var event map[string]any
	if err := json.Unmarshal(envelope, &event); err != nil {
		return nil
	}

	return event
}

// matchEventPattern checks if the decoded envelope of an event matches an
// EventPattern. An EventPattern has the structure of the events it matches, with
// an array of acceptable values at each leaf. Pattern array elements can be
// literals (string, number, true, false, null) or one of these filters:
//
//	{"prefix": "x"}, {"suffix": {"equals-ignore-case": "y"}},
//	{"equals-ignore-case": "abc"}, {"wildcard": "a*c"}, {"cidr": "10.0.0.0/24"},
//	{"anything-but": ["x", "y"]}, {"anything-but": {"prefix": "x"}},
//	{"numeric": [">", 0, "<", 10]}, {"exists": true}.
//
// An event matches if ALL keys in the pattern match.
func matchEventPattern(patternJSON string, event map[string]any) bool {
	if patternJSON == "" {
		// A rule without a pattern only runs on its schedule.
		return false
	}

	var pattern map[string]any
	if err := json.Unmarshal([]byte(patternJSON), &pattern); err != nil {
		return false
	}

	compilePattern(pattern)

	return matchObject([]map[string]any{pattern}, event)
}

// compilePattern prepares the content filters of a pattern for matching.
func compilePattern(pattern map[string]any) {
	for name, condition := range pattern {
		if name == orOperator {
			if alternatives, ok := orAlternatives(condition); ok {
				for _, alternative := range alternatives {
					compilePattern(alternative)
				}

				continue
			}
		}

		switch condition := condition.(type) {
		case map[string]any:
			compilePattern(condition)
		case []any:
			for _, element := range condition {
				if filter, ok := element.(map[string]any); ok {
					compileFilter(filter)
				}
			}
		}
	}
}

// matchObject checks if one object satisfies all the patterns at once.
//
// An $or is expanded into its alternatives, as aws/event-ruler compiles it into
// one rule for each, so that the fields an alternative names have to be found
// in the same array element as the fields beside the $or.
func matchObject(patterns []map[string]any, value any) bool {
	for i, pattern := range patterns {
		alternatives, ok := orAlternatives(pattern[orOperator])
		if !ok {
			continue
		}

		rest := maps.Clone(pattern)
		delete(rest, orOperator)

		return slices.ContainsFunc(alternatives, func(alternative map[string]any) bool {
			expanded := append(slices.Clone(patterns), alternative)
			expanded[i] = rest

			return matchObject(expanded, value)
		})
	}

	return matchFields(patterns, value)
}

// matchFields checks the fields of patterns that have no $or. A value that is
// not an object has no fields. The nested patterns of a field are matched
// together, so that one array element has to satisfy all of them.
func matchFields(patterns []map[string]any, value any) bool {
	fields, _ := value.(map[string]any)
	nested := map[string][]map[string]any{}

	for _, pattern := range patterns {
		for name, condition := range pattern {
			if object, ok := condition.(map[string]any); ok {
				nested[name] = append(nested[name], object)

				continue
			}

			field, exists := fields[name]
			if !matchLeaf(condition, field, exists) {
				return false
			}
		}
	}

	for name, objects := range nested {
		if !matchNested(objects, fields[name]) {
			return false
		}
	}

	return true
}

// orAlternatives returns the patterns an $or lists. It reports false when the
// value is not two or more non-empty objects without a reserved field name, in
// which case EventBridge takes $or for an ordinary field name.
func orAlternatives(condition any) ([]map[string]any, bool) {
	list, ok := condition.([]any)
	if !ok || len(list) < 2 {
		return nil, false
	}

	alternatives := make([]map[string]any, len(list))

	for i, element := range list {
		alternative, ok := element.(map[string]any)
		if !ok || len(alternative) == 0 || hasReservedName(alternative) {
			return nil, false
		}

		alternatives[i] = alternative
	}

	return alternatives, true
}

// isReservedName reports whether a field inside $or cannot be named name,
// because it is an operator or kept for a future one. The list is the one of
// aws/event-ruler.
func isReservedName(name string) bool {
	switch name {
	case "exact", opEqualsIgnoreCase, opPrefix, opSuffix, opAnythingBut, opExists,
		opWildcard, opNumeric, opCIDR, "=", "<", "<=", ">", ">=",
		"regex", "not-wildcard", "not-equals-ignore-case", "date-after",
		"date-on-or-after", "date-before", "date-on-or-before", "in-date-range",
		"ip-address-in-range", "ip-address-not-in-range":
		return true
	}

	return false
}

// hasReservedName reports whether a field of the pattern, at any depth, has a
// reserved name.
func hasReservedName(pattern map[string]any) bool {
	for name, condition := range pattern {
		if isReservedName(name) {
			return true
		}

		if nested, ok := condition.(map[string]any); ok && hasReservedName(nested) {
			return true
		}
	}

	return false
}

// matchLeaf checks if a field value (or its absence) matches a condition that
// is not a nested pattern, an array of pattern elements.
func matchLeaf(condition, value any, exists bool) bool {
	elements, ok := condition.([]any)
	if !ok {
		return false
	}

	leaves := leafValues(value, exists)

	return slices.ContainsFunc(elements, func(element any) bool {
		return matchPatternElement(element, leaves)
	})
}

// matchNested checks if any object that a field holds matches the nested
// patterns. A field without one, such as a missing field or an empty array,
// still satisfies the conditions on the absence of its members.
func matchNested(patterns []map[string]any, value any) bool {
	if elements, ok := value.([]any); ok && len(elements) > 0 {
		return slices.ContainsFunc(elements, func(element any) bool {
			return matchNested(patterns, element)
		})
	}

	return matchObject(patterns, value)
}

// leafValues returns the values that the field of a leaf condition holds: the
// elements of an array, or the value itself. An object is not a leaf.
func leafValues(value any, exists bool) []any {
	if !exists {
		return nil
	}

	switch value := value.(type) {
	case map[string]any:
		return nil
	case []any:
		var leaves []any
		for _, element := range value {
			leaves = append(leaves, leafValues(element, true)...)
		}

		return leaves
	}

	return []any{value}
}

// matchPatternElement matches a single pattern element, a literal value or a
// content filter object, against the values of a field. The field exists when
// it has any.
func matchPatternElement(element any, leaves []any) bool {
	filter, ok := element.(map[string]any)
	if !ok {
		return slices.ContainsFunc(leaves, func(leaf any) bool { return reflect.DeepEqual(element, leaf) })
	}

	if arg, ok := filter[opExists]; ok {
		want, isBool := arg.(bool)

		return isBool && want == (len(leaves) > 0)
	}

	return slices.ContainsFunc(leaves, func(leaf any) bool { return matchContentFilter(filter, leaf) })
}
