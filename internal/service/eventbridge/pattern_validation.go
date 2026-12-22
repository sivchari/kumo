package eventbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const errInvalidEventPattern = "InvalidEventPatternException"

const (
	// maxEventPatternLength is the longest EventPattern PutRule takes.
	maxEventPatternLength = 4096
	// maxOrCombinations bounds the product of the sizes of the $or lists.
	maxOrCombinations = 1000
)

var (
	errNotOneObject  = errors.New("the pattern must be a single JSON object")
	errEmptyObject   = errors.New("empty objects are not allowed")
	errEmptyArray    = errors.New("empty arrays are not allowed")
	errNotContainer  = errors.New("a field must be an object or an array")
	errNotLiteral    = errors.New("a match value must be a string, number, true, false, null or a match expression")
	errOneOperator   = errors.New("only one key is allowed in a match expression")
	errNotString     = errors.New("the operand must be a string")
	errNotCIDR       = errors.New("cidr takes an address and a mask shorter than the address")
	errExistsOperand = errors.New("exists takes true or false")
	errNumericRange  = errors.New("numeric takes =, <, <=, > or >= with a number, or a lower and then an upper bound")
	errNumber        = errors.New("the number cannot be compared exactly")
	errAnythingBut   = errors.New("anything-but takes a string, a number, a list of only strings or only numbers, or prefix, suffix, wildcard or equals-ignore-case")
)

// validateEventPattern checks that PutRule can accept an EventPattern, and
// returns an InvalidEventPatternException otherwise. Matching does not depend
// on it, so that a rule stored before a check existed keeps working.
func validateEventPattern(pattern string) error {
	if err := checkEventPattern(pattern); err != nil {
		return &ServiceError{Code: errInvalidEventPattern, Message: "Event pattern is not valid. Reason: " + err.Error()}
	}

	return nil
}

func checkEventPattern(pattern string) error {
	if utf8.RuneCountInString(pattern) > maxEventPatternLength {
		return fmt.Errorf("the pattern is longer than %d characters", maxEventPatternLength)
	}

	decoder := json.NewDecoder(strings.NewReader(pattern))
	// Numbers keep their text, to tell whether a float64 holds them exactly.
	decoder.UseNumber()

	var root map[string]any
	if err := decoder.Decode(&root); err != nil || root == nil {
		return errNotOneObject
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errNotOneObject
	}

	combinations := 1

	return checkObject(root, &combinations)
}

// checkObject checks a pattern object. combinations accumulates the number of
// rules that the $or lists expand to.
func checkObject(object map[string]any, combinations *int) error {
	if len(object) == 0 {
		return errEmptyObject
	}

	for name, condition := range object {
		if name == orOperator {
			if alternatives, ok := orAlternatives(condition); ok {
				if err := checkOr(alternatives, combinations); err != nil {
					return err
				}

				continue
			}
		}

		if err := checkCondition(condition, combinations); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}

	return nil
}

func checkOr(alternatives []map[string]any, combinations *int) error {
	*combinations *= len(alternatives)
	if *combinations > maxOrCombinations {
		return fmt.Errorf("$or results in more than %d rule combinations", maxOrCombinations)
	}

	for _, alternative := range alternatives {
		if err := checkObject(alternative, combinations); err != nil {
			return err
		}
	}

	return nil
}

// checkCondition checks a nested pattern or the array of values of a field.
func checkCondition(condition any, combinations *int) error {
	switch condition := condition.(type) {
	case map[string]any:
		return checkObject(condition, combinations)
	case []any:
		if len(condition) == 0 {
			return errEmptyArray
		}

		for _, element := range condition {
			if err := checkElement(element); err != nil {
				return err
			}
		}

		return nil
	}

	return errNotContainer
}

func checkElement(element any) error {
	switch element := element.(type) {
	case []any:
		return errNotLiteral
	case map[string]any:
		if len(element) != 1 {
			return errOneOperator
		}

		for op, arg := range element {
			return checkOperator(op, arg)
		}
	}

	return nil
}

func checkOperator(op string, arg any) error {
	switch op {
	case opPrefix, opSuffix:
		return checkAffix(arg)
	case opEqualsIgnoreCase:
		return checkString(arg)
	case opWildcard:
		return checkWildcard(arg)
	case opCIDR:
		return checkCIDR(arg)
	case opExists:
		if _, ok := arg.(bool); !ok {
			return errExistsOperand
		}

		return nil
	case opNumeric:
		return checkNumeric(arg)
	case opAnythingBut:
		return checkAnythingBut(arg)
	}

	return fmt.Errorf("unrecognized match type %s", op)
}

func checkString(arg any) error {
	if _, ok := arg.(string); !ok {
		return errNotString
	}

	return nil
}

// checkAffix checks the operand of prefix or suffix, a string or
// {"equals-ignore-case": "..."}.
func checkAffix(arg any) error {
	nested, ok := arg.(map[string]any)
	if !ok {
		return checkString(arg)
	}

	if len(nested) != 1 {
		return errOneOperator
	}

	return checkString(nested[opEqualsIgnoreCase])
}

func checkWildcard(arg any) error {
	pattern, ok := arg.(string)
	if !ok {
		return errNotString
	}

	_, err := wildcardParts(pattern)

	return err
}

func checkCIDR(arg any) error {
	block, ok := arg.(string)
	if !ok {
		return errNotCIDR
	}

	prefix, err := netip.ParsePrefix(block)
	if err != nil || prefix.Bits() >= prefix.Addr().BitLen() {
		return errNotCIDR
	}

	return nil
}

// checkNumber returns the value of a number that a float64 holds exactly.
func checkNumber(arg any) (float64, error) {
	number, ok := arg.(json.Number)
	if !ok {
		return 0, errNumericRange
	}

	value, err := number.Float64()
	if err != nil {
		return 0, errNumber
	}

	written, writtenOK := new(big.Rat).SetString(number.String())
	held, heldOK := new(big.Rat).SetString(strconv.FormatFloat(value, 'g', -1, 64))

	if !writtenOK || !heldOK || written.Cmp(held) != 0 {
		return 0, errNumber
	}

	return value, nil
}

// checkNumeric checks ["=", n], a single bound, or a lower and an upper bound.
func checkNumeric(arg any) error {
	terms, ok := arg.([]any)

	switch {
	case ok && len(terms) == 2:
		_, err := checkTerm(terms, "=", "<", "<=", ">", ">=")

		return err
	case ok && len(terms) == 4:
		low, err := checkTerm(terms[:2], ">", ">=")
		if err != nil {
			return err
		}

		high, err := checkTerm(terms[2:], "<", "<=")
		if err != nil {
			return err
		}

		if low >= high {
			return errNumericRange
		}

		return nil
	}

	return errNumericRange
}

// checkTerm checks an operator of the allowed ones followed by its number.
func checkTerm(term []any, allowed ...string) (float64, error) {
	op, ok := term[0].(string)
	if !ok || !slices.Contains(allowed, op) {
		return 0, errNumericRange
	}

	return checkNumber(term[1])
}

func checkAnythingBut(arg any) error {
	switch arg := arg.(type) {
	case string:
		return nil
	case json.Number:
		_, err := checkNumber(arg)

		return err
	case []any:
		return checkExcludedList(arg)
	case map[string]any:
		return checkAnythingButOperator(arg)
	}

	return errAnythingBut
}

// checkExcludedList checks a non-empty list of only strings or only numbers.
func checkExcludedList(list []any) error {
	if len(list) == 0 {
		return errEmptyArray
	}

	_, strs := list[0].(string)

	for _, excluded := range list {
		if _, ok := excluded.(string); ok != strs {
			return errAnythingBut
		}

		if !strs {
			if _, err := checkNumber(excluded); err != nil {
				return errAnythingBut
			}
		}
	}

	return nil
}

func checkAnythingButOperator(operator map[string]any) error {
	if len(operator) != 1 {
		return errOneOperator
	}

	for op, arg := range operator {
		list, isList := arg.([]any)
		if !isList {
			list = []any{arg}
		}

		if len(list) == 0 {
			return errEmptyArray
		}

		for _, operand := range list {
			if err := checkExcludedString(op, operand); err != nil {
				return err
			}
		}
	}

	return nil
}

// checkExcludedString checks one string that anything-but excludes with op.
func checkExcludedString(op string, operand any) error {
	text, ok := operand.(string)

	switch {
	case op != opPrefix && op != opSuffix && op != opWildcard && op != opEqualsIgnoreCase:
		return errAnythingBut
	case !ok:
		return errNotString
	case (op == opPrefix || op == opSuffix) && text == "":
		return errNotString
	case op == opWildcard:
		return checkWildcard(text)
	}

	return nil
}
