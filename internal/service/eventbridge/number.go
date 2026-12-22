package eventbridge

import (
	"bytes"
	"encoding/json"
)

// decodeObject decodes a JSON object for matching, and returns nil for anything
// that is not one. A number too large for a float64 stays a json.Number, which
// only the same literal matches.
func decodeObject(data []byte) map[string]any {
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

// convertNumbers replaces the numbers within a decoded value that a float64 can
// hold.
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
		if number, err := value.Float64(); err == nil {
			return number
		}
	}

	return value
}
