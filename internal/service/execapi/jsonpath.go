package execapi

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// selectJSON returns what path selects in the JSON document body. A path is
// names and indexes, such as "$.pets[0].name"; "$" and "" select the document.
func selectJSON(body []byte, path string) (any, bool) {
	var value any

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}

	steps := strings.FieldsFunc(strings.TrimPrefix(path, "$"), func(r rune) bool {
		return r == '.' || r == '[' || r == ']'
	})

	for _, step := range steps {
		next, ok := member(value, step)
		if !ok {
			return nil, false
		}

		value = next
	}

	return value, true
}

// member returns the member of an object called step, or the element of an
// array at the index step.
func member(value any, step string) (any, bool) {
	switch value := value.(type) {
	case map[string]any:
		next, ok := value[step]

		return next, ok
	case []any:
		i, err := strconv.Atoi(step)
		if err != nil || i < 0 || i >= len(value) {
			return nil, false
		}

		return value[i], true
	default:
		return nil, false
	}
}

// encodeJSON returns value as a JSON document.
func encodeJSON(value any) string {
	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		return ""
	}

	return strings.TrimSuffix(out.String(), "\n")
}

// jsonText returns value as it is if it is a string, and as JSON otherwise.
func jsonText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}

	return encodeJSON(value)
}
