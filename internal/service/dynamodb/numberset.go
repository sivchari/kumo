package dynamodb

import (
	"bytes"
	"encoding/json"
	"slices"
)

const msgRepeatedNumber = "One or more parameter values were invalid: Input collection contains duplicates."

// repeatsNumberInSet reports whether data, a document in DynamoDB JSON, holds a
// number set with two members of one value, such as 1 and 1.0.
//
// It reads the document as it was sent: a decoded AttributeValue has already
// lost the repeats, so that sets saved by earlier versions stay loadable.
func repeatsNumberInSet(data []byte) bool {
	// Most documents hold no number set, which spares decoding them again.
	if !bytes.Contains(data, []byte(`"NS"`)) {
		return false
	}

	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		return false
	}

	return valueRepeatsNumber(document)
}

// valueRepeatsNumber looks for such a set in a decoded JSON value. Only a
// number set has an array under "NS": an attribute of that name has an object.
func valueRepeatsNumber(value any) bool {
	switch value := value.(type) {
	case []any:
		return slices.ContainsFunc(value, valueRepeatsNumber)
	case map[string]any:
		for name, member := range value {
			if set, ok := member.([]any); ok && name == "NS" && setRepeatsNumber(set) {
				return true
			}

			if valueRepeatsNumber(member) {
				return true
			}
		}
	}

	return false
}

// setRepeatsNumber reports whether two members of a number set have one value.
func setRepeatsNumber(set []any) bool {
	seen := make(map[string]bool, len(set))

	for _, member := range set {
		number, ok := member.(string)
		if !ok {
			continue
		}

		number = canonicalNumber(number)
		if seen[number] {
			return true
		}

		seen[number] = true
	}

	return false
}

// uniqueNumbers returns the numbers without repeats, in their order.
func uniqueNumbers(numbers []string) []string {
	seen := make(map[string]bool, len(numbers))

	return slices.DeleteFunc(numbers, func(number string) bool {
		repeated := seen[number]
		seen[number] = true

		return repeated
	})
}
