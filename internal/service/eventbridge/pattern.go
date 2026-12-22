package eventbridge

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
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
// literals (string/number) or content filter objects:
//
//	{"prefix": "x"}, {"suffix": "y"}, {"exists": true},
//	{"anything-but": [...]}, {"numeric": [">", 0, "<", 10]},
//	{"equals-ignore-case": "abc"}.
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

// matchContentFilter dispatches to the appropriate content filter matcher.
// A filter object has exactly one key indicating the filter type.
func matchContentFilter(filter map[string]any, value any, exists bool) bool {
	for op, arg := range filter {
		switch op {
		case "exists":
			want, ok := arg.(bool)

			return ok && want == exists
		case "prefix":
			return exists && matchStringFilter(arg, value, strings.HasPrefix)
		case "suffix":
			return exists && matchStringFilter(arg, value, strings.HasSuffix)
		case "anything-but":
			return exists && matchAnythingButFilter(arg, value)
		case "numeric":
			return exists && matchNumericFilter(arg, value)
		case "equals-ignore-case":
			return exists && matchStringFilter(arg, value, strings.EqualFold)
		}
	}

	return false
}

// matchStringFilter applies a comparison of two strings, and matches nothing
// when either of the operand and the value is not a string.
func matchStringFilter(arg, value any, compare func(value, operand string) bool) bool {
	operand, operandOK := arg.(string)
	actual, actualOK := value.(string)

	return operandOK && actualOK && compare(actual, operand)
}

// matchAnythingButFilter handles {"anything-but": "x"} or {"anything-but": ["x", "y"]}.
func matchAnythingButFilter(arg, value any) bool {
	list, ok := arg.([]any)
	if !ok {
		list = []any{arg}
	}

	for _, excluded := range list {
		switch excluded.(type) {
		case string:
			if _, ok := value.(string); !ok {
				return false
			}
		case float64:
			if _, ok := value.(float64); !ok {
				return false
			}
		default:
			return false
		}

		if reflect.DeepEqual(excluded, value) {
			return false
		}
	}

	return true
}

// matchNumericFilter handles {"numeric": [op, num, op, num, ...]}.
// Supported ops: =, !=, >, >=, <, <=.
func matchNumericFilter(arg, value any) bool {
	actual, ok := value.(float64)
	if !ok {
		return false
	}

	terms, ok := arg.([]any)
	if !ok || len(terms)%2 != 0 {
		return false
	}

	for i := 0; i < len(terms); i += 2 {
		op, opOK := terms[i].(string)
		operand, operandOK := terms[i+1].(float64)

		if !opOK || !operandOK || !numericCompare(actual, op, operand) {
			return false
		}
	}

	return true
}

func numericCompare(actual float64, op string, operand float64) bool {
	switch op {
	case "=":
		return actual == operand
	case "!=":
		return actual != operand
	case ">":
		return actual > operand
	case ">=":
		return actual >= operand
	case "<":
		return actual < operand
	case "<=":
		return actual <= operand
	}

	return false
}
