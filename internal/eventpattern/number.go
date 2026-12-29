package eventpattern

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
)

const (
	// maxExactInteger is the largest magnitude that numeric matching compares.
	maxExactInteger = 1 << 53
	// exactDigits is the number of significant digits a float64 always holds.
	exactDigits = 15
)

// inNumericRange reports whether numeric matching compares a value.
func inNumericRange(value float64) bool {
	return math.Abs(value) <= maxExactInteger
}

// roundedNumber returns the float64 nearest to a decoded number.
func roundedNumber(value any) (float64, bool) {
	switch value := value.(type) {
	case float64:
		return value, true
	case json.Number:
		number, err := value.Float64()

		return number, err == nil
	}

	return 0, false
}

// refusedOperand reports whether a decoded operand is a number that Check does
// not take for numeric matching.
func refusedOperand(operand any) bool {
	switch operand := operand.(type) {
	case float64:
		return !inNumericRange(operand)
	case json.Number:
		return true
	}

	return false
}

// numericValue returns what numeric matching compares an event value with. Only
// a rounded comparison takes a number that is out of range or that a float64
// cannot hold exactly.
func numericValue(value any, rounded bool) (float64, bool) {
	if rounded {
		return roundedNumber(value)
	}

	number, ok := value.(float64)

	return number, ok && inNumericRange(number)
}

// exactNumber returns the value of a number that a float64 holds exactly.
func exactNumber(number json.Number) (float64, bool) {
	value, err := number.Float64()
	if err != nil {
		return 0, false
	}

	// Comparing exactly is slow, and events can hold many numbers.
	if len(number) <= exactDigits && !strings.ContainsAny(number.String(), "eE") {
		return value, true
	}

	if value == 0 {
		// A number too small for a float64 rounds to zero as well, and its
		// exponent is too large to compare it exactly.
		mantissa, _, _ := strings.Cut(strings.ToLower(number.String()), "e")

		return 0, !strings.ContainsAny(mantissa, "123456789")
	}

	written, writtenOK := new(big.Rat).SetString(number.String())
	held, heldOK := new(big.Rat).SetString(strconv.FormatFloat(value, 'g', -1, 64))

	return value, writtenOK && heldOK && written.Cmp(held) == 0
}

// Decode decodes a JSON object, a document or a stored pattern, for matching,
// and returns nil for anything that is not one. A number that a float64 holds
// exactly becomes one. Any other stays a json.Number, which only the same
// literal matches.
func Decode(data []byte) map[string]any {
	if !json.Valid(data) {
		return nil
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil
	}

	convertNumbers(object)

	return object
}

// convertNumbers replaces the exact numbers within a decoded value.
func convertNumbers(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for name, member := range value {
			value[name] = convertNumbers(member)
		}
	case []any:
		for i, element := range value {
			value[i] = convertNumbers(element)
		}
	case json.Number:
		if number, ok := exactNumber(value); ok {
			return number
		}
	}

	return value
}
