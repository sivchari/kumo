package eventpattern

import (
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
)

// The comparison operators of an event pattern.
const (
	opAnythingBut      = "anything-but"
	opCIDR             = "cidr"
	opEqualsIgnoreCase = "equals-ignore-case"
	opExists           = "exists"
	opNumeric          = "numeric"
	opPrefix           = "prefix"
	opSuffix           = "suffix"
	opWildcard         = "wildcard"
)

// wildcardByte matches any run of characters, and wildcardEscape makes the
// following wildcardByte or wildcardEscape literal.
const (
	wildcardByte   = '*'
	wildcardEscape = '\\'
)

var (
	errWildcardEscape      = errors.New(`only \* and \\ can be escaped in a wildcard`)
	errConsecutiveWildcard = errors.New("consecutive wildcard characters are not supported")
)

// matchContentFilter dispatches to the appropriate content filter matcher.
// A filter object has exactly one key indicating the filter type.
func matchContentFilter(filter map[string]any, value any) bool {
	for op, arg := range filter {
		return matchValueFilter(op, arg, value)
	}

	return false
}

// matchValueFilter applies the operator op, which compares a value, to one.
func matchValueFilter(op string, arg, value any) bool {
	switch op {
	case opPrefix:
		return matchAffixFilter(arg, value, strings.HasPrefix)
	case opSuffix:
		return matchAffixFilter(arg, value, strings.HasSuffix)
	case opEqualsIgnoreCase:
		return matchStringFilter(arg, value, strings.EqualFold)
	case opWildcard:
		return matchWildcard(arg, value)
	case opCIDR:
		return matchStringFilter(arg, value, matchCIDR)
	case opNumeric:
		return matchNumericFilter(arg, value)
	case opAnythingBut:
		return matchAnythingButFilter(arg, value)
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

// matchAffixFilter handles prefix and suffix, whose operand is a string or
// {"equals-ignore-case": "..."}.
func matchAffixFilter(arg, value any, has func(value, affix string) bool) bool {
	nested, ok := arg.(map[string]any)
	if !ok {
		return matchStringFilter(arg, value, has)
	}

	return len(nested) == 1 && matchStringFilter(nested[opEqualsIgnoreCase], value, func(value, affix string) bool {
		return has(strings.ToLower(value), strings.ToLower(affix))
	})
}

// matchAnythingButFilter handles {"anything-but": ...}, whose operand is a
// value, a list of values, or an operator with the strings to exclude. A value
// of another type than the excluded ones is anything but them.
func matchAnythingButFilter(arg, value any) bool {
	if nested, ok := arg.(map[string]any); ok {
		return matchAnythingButOperator(nested, value)
	}

	list, ok := arg.([]any)
	if !ok {
		list = []any{arg}
	}

	for _, excluded := range list {
		switch excluded.(type) {
		case string, float64, json.Number:
		default:
			return false
		}

		if excludes(excluded, value) {
			return false
		}
	}

	return true
}

// excludes reports whether value is the one anything-but excludes. A number that
// a float64 cannot hold exactly is refused by PutRule, so it comes from a rule
// stored before that check and is compared rounded, as it was then.
func excludes(excluded, value any) bool {
	if _, refused := excluded.(json.Number); !refused {
		return reflect.DeepEqual(excluded, value)
	}

	operand, operandOK := roundedNumber(excluded)
	actual, actualOK := roundedNumber(value)

	return operandOK && actualOK && operand == actual
}

// matchAnythingButOperator handles anything-but over prefix, suffix, wildcard
// and equals-ignore-case, which exclude one string or any of a list.
func matchAnythingButOperator(operator map[string]any, value any) bool {
	if len(operator) != 1 {
		return false
	}

	for op, arg := range operator {
		switch op {
		case opPrefix, opSuffix, opWildcard, opEqualsIgnoreCase:
		default:
			return false
		}

		list, ok := arg.([]any)
		if !ok {
			list = []any{arg}
		}

		return !slices.ContainsFunc(list, func(excluded any) bool {
			return matchValueFilter(op, excluded, value)
		})
	}

	return false
}

// matchNumericFilter handles {"numeric": [op, num, op, num, ...]}.
// Supported ops: =, !=, >, >=, <, <=.
//
// A rule with an operand that PutRule refuses was stored before that check, and
// compares rounded numbers as it did then.
func matchNumericFilter(arg, value any) bool {
	terms, ok := arg.([]any)
	if !ok || len(terms)%2 != 0 {
		return false
	}

	actual, ok := numericValue(value, slices.ContainsFunc(terms, refusedOperand))
	if !ok {
		return false
	}

	for i := 0; i < len(terms); i += 2 {
		op, opOK := terms[i].(string)
		operand, operandOK := roundedNumber(terms[i+1])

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

// matchCIDR reports whether value is an IPv4 or IPv6 address within block.
func matchCIDR(value, block string) bool {
	prefix, err := netip.ParsePrefix(block)
	if err != nil {
		return false
	}

	address, err := netip.ParseAddr(value)

	return err == nil && prefix.Contains(address)
}

// wildcardParts splits a wildcard pattern at its unescaped asterisks into the
// literal strings between them.
func wildcardParts(pattern string) ([]string, error) {
	var (
		parts   []string
		literal []byte
	)

	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case wildcardEscape:
			i++
			if i == len(pattern) || (pattern[i] != wildcardByte && pattern[i] != wildcardEscape) {
				return nil, errWildcardEscape
			}

			literal = append(literal, pattern[i])
		case wildcardByte:
			if len(parts) > 0 && len(literal) == 0 && pattern[i-1] == wildcardByte {
				return nil, errConsecutiveWildcard
			}

			parts = append(parts, string(literal))
			literal = literal[:0]
		default:
			literal = append(literal, pattern[i])
		}
	}

	return append(parts, string(literal)), nil
}

// wildcard is a parsed wildcard operand, the literal strings between its
// unescaped asterisks, each of which stands for any run of characters.
type wildcard []string

// parseOperand returns the parsed form of a wildcard operand, a string. Any
// other value, or a string that cannot be parsed, is returned as it is and
// matches nothing.
func parseOperand(operand any) any {
	text, ok := operand.(string)
	if !ok {
		return operand
	}

	parts, err := wildcardParts(text)
	if err != nil {
		return operand
	}

	return wildcard(parts)
}

// compileFilter parses the wildcards of a content filter in place, so that they
// are not parsed again for every value they are compared with.
func compileFilter(filter map[string]any) {
	if operand, ok := filter[opWildcard]; ok {
		filter[opWildcard] = parseOperand(operand)
	}

	excluded, ok := filter[opAnythingBut].(map[string]any)
	if !ok {
		return
	}

	switch operand := excluded[opWildcard].(type) {
	case string:
		excluded[opWildcard] = parseOperand(operand)
	case []any:
		for i, element := range operand {
			operand[i] = parseOperand(element)
		}
	}
}

// matchWildcard applies a parsed wildcard operand to a value.
func matchWildcard(arg, value any) bool {
	parts, parsed := arg.(wildcard)
	actual, ok := value.(string)

	return parsed && ok && parts.matches(actual)
}

// matches reports whether value matches the wildcard.
func (parts wildcard) matches(value string) bool {
	last := len(parts) - 1
	if last == 0 {
		return value == parts[0]
	}

	value, ok := strings.CutPrefix(value, parts[0])
	if !ok {
		return false
	}

	value, ok = strings.CutSuffix(value, parts[last])
	if !ok {
		return false
	}

	for _, part := range parts[1:last] {
		if _, value, ok = strings.Cut(value, part); !ok {
			return false
		}
	}

	return true
}
