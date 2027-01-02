package ses

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// params are the fields of a request of the Query protocol under their
// flattened names, such as "ConfigurationSet.Name".
type params map[string]any

// readParams decodes the fields of r, answering it if they cannot be read.
func readParams(w http.ResponseWriter, r *http.Request) (params, bool) {
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()

	var p params
	if err := decoder.Decode(&p); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return nil, false
	}

	return p, true
}

// text returns the field name as it was sent, or "" if it was not.
func (p params) text(name string) string {
	return fieldText(p[name])
}

// flag reports whether the field name is true.
func (p params) flag(name string) bool {
	return p.text(name) == strconv.FormatBool(true)
}

// count returns the field name as a number from 0 to limit.
func (p params) count(name string, limit int32) int32 {
	n, err := strconv.ParseInt(p.text(name), 10, 32)
	if err != nil {
		return 0
	}

	return max(0, min(int32(n), limit))
}

// list returns the members of the list name.
func (p params) list(name string) []string {
	values, _ := p[name].([]any)

	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, fieldText(value))
	}

	return result
}

// members returns the members of the list of structs name.
func (p params) members(name string) []params {
	values, _ := p[name].([]any)
	result := make([]params, 0, len(values))

	for _, value := range values {
		if fields, ok := value.(map[string]any); ok {
			result = append(result, fields)
		}
	}

	return result
}

// fieldText undoes the typing of a form value: every value is sent as text.
func fieldText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	default:
		return ""
	}
}
