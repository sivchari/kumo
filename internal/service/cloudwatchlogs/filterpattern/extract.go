package filterpattern

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
)

// Fields returns what reads the fields of a message as the space-delimited
// pattern names them: "$name" for a field the pattern names, and "$" with the
// 1-based position of the field for any other. It returns nil for a pattern of
// another form and for one that Parse refuses.
func Fields(pattern string) func(message string) map[string]string {
	parsed, err := parseFieldList(strings.TrimSpace(pattern))
	if err != nil {
		return nil
	}

	return parsed.extract
}

// extract reads a message that matches the pattern. Without "...", the last
// field of the pattern takes all that is left of the message.
func (f *fields) extract(message string) map[string]string {
	split := splitFields(message)
	if len(split) < len(f.before)+len(f.after) {
		return nil
	}

	if !f.open && len(split) > len(f.before) {
		last := len(f.before) - 1
		split[last].value = message[split[last].start:]
		split = split[:len(f.before)]
	}

	tail := len(split) - len(f.after)
	values := make(map[string]string, len(split))

	for i, field := range split {
		name := ""

		switch {
		case i < len(f.before):
			name = f.before[i].name
		case i >= tail:
			name = f.after[i-tail].name
		}

		if name == "" {
			name = strconv.Itoa(i + 1)
		}

		values["$"+name] = field.value
	}

	return values
}

// Leaves returns the values of a JSON log event, keyed by their selectors, and
// none for a message that is not a JSON object.
func Leaves(message string) map[string]string {
	values := map[string]string{}
	addLeaves(values, "$", decodeObject(message))

	return values
}

func addLeaves(values map[string]string, path string, value any) {
	switch container := value.(type) {
	case map[string]any:
		for name, child := range container {
			addLeaves(values, path+"."+name, child)
		}
	case []any:
		for i, child := range container {
			addLeaves(values, path+"["+strconv.Itoa(i)+"]", child)
		}
	default:
		if text, ok := leafText(value); ok {
			values[path] = text
		}
	}
}

// Select returns the value that a selector such as $.users[0].id names in a
// JSON log event, or $3 in the fields of any message. It reports false when
// there is no such value, or it is an object, an array or null.
func Select(selector, message string) (string, bool) {
	position, err := strconv.Atoi(strings.TrimPrefix(selector, "$"))
	if err == nil {
		split := splitFields(message)
		if position < 1 || position > len(split) {
			return "", false
		}

		return split[position-1].value, true
	}

	p := &jsonParser{scanner: scanner{text: selector}}

	path, err := p.selector()
	if err != nil || strings.TrimFunc(p.rest(), unicode.IsSpace) != "" || path.wildcard() {
		return "", false
	}

	values, _ := path.values(decodeObject(message))
	if len(values) != 1 {
		return "", false
	}

	return leafText(values[0])
}

// leafText writes a value of a JSON log event as AWS matches texts against it.
func leafText(value any) (string, bool) {
	switch v := value.(type) {
	case bool:
		return strconv.FormatBool(v), true
	case string:
		return v, true
	case json.Number:
		s, _ := scalarOf(v)

		return s.text, true
	default:
		return "", false
	}
}
