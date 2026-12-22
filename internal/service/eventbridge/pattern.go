package eventbridge

import (
	"encoding/json"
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
		return true
	}

	var pattern map[string]any
	if err := json.Unmarshal([]byte(patternJSON), &pattern); err != nil {
		return false
	}

	return matchObject(pattern, event)
}

// matchObject checks if the fields of value satisfy every field of the pattern.
// A value that is not an object has no fields.
func matchObject(pattern map[string]any, value any) bool {
	fields, _ := value.(map[string]any)

	for key, condition := range pattern {
		if key == orOperator {
			if alternatives, ok := orAlternatives(condition); ok {
				matches := func(alternative map[string]any) bool { return matchObject(alternative, value) }
				if !slices.ContainsFunc(alternatives, matches) {
					return false
				}

				continue
			}
		}

		field, exists := fields[key]
		if !matchField(condition, field, exists) {
			return false
		}
	}

	return true
}

// orAlternatives returns the patterns an $or lists, and reports false when the
// value does not have the shape of the operator, two or more objects, which
// makes $or an ordinary field name.
func orAlternatives(condition any) ([]map[string]any, bool) {
	list, ok := condition.([]any)
	if !ok || len(list) < 2 {
		return nil, false
	}

	alternatives := make([]map[string]any, len(list))

	for i, element := range list {
		alternative, ok := element.(map[string]any)
		if !ok && element != nil {
			return nil, false
		}

		alternatives[i] = alternative
	}

	return alternatives, true
}

// matchField checks if a field value (or its absence) matches its condition, a
// nested pattern or an array of pattern elements. An array value matches when
// any of its elements does, and an empty one is like a missing field.
func matchField(condition, value any, exists bool) bool {
	if elements, ok := value.([]any); ok {
		if len(elements) == 0 {
			return matchField(condition, nil, false)
		}

		return slices.ContainsFunc(elements, func(element any) bool {
			return matchField(condition, element, true)
		})
	}

	switch condition := condition.(type) {
	case map[string]any:
		// A nested pattern requires the field to exist as an object.
		return exists && matchObject(condition, value)
	case []any:
		return slices.ContainsFunc(condition, func(element any) bool {
			return matchPatternElement(element, value, exists)
		})
	}

	return false
}

// matchPatternElement matches a single pattern element (literal value or content filter object).
func matchPatternElement(element, value any, exists bool) bool {
	if filter, ok := element.(map[string]any); ok {
		return matchContentFilter(filter, value, exists)
	}

	return exists && reflect.DeepEqual(element, value)
}
