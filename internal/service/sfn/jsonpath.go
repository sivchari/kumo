package sfn

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// pathStep is one selector of a Path: a field name, an array index, every
// child, or a slice of an array.
type pathStep struct {
	name     string
	index    *int
	wildcard bool
	slice    bool
	from, to *int
}

// selectsMany reports whether the step can select more than one value.
func (s pathStep) selectsMany() bool {
	return s.wildcard || s.slice
}

// parsePath parses "$" followed by ".name", "['name']", "[n]", "[from:to]",
// "[*]" and ".*" selectors. Filters, unions and deep scans are not supported.
func parsePath(path string) ([]pathStep, error) {
	rest, ok := strings.CutPrefix(path, "$")
	if !ok {
		return nil, fmt.Errorf("unsupported JSONPath %q: must start with $", path)
	}

	var steps []pathStep

	for rest != "" {
		dotted := rest[0] == '.'
		if dotted {
			rest = rest[1:]
		}

		var (
			step pathStep
			err  error
		)

		switch {
		// "$.a.['b c']" is how the Developer Guide writes a bracket after a dot.
		case strings.HasPrefix(rest, "["):
			step, rest, err = parseBracketStep(rest[1:])
		case dotted:
			step, rest, err = parseDotStep(rest)
		default:
			err = fmt.Errorf("unexpected %q", rest)
		}

		if err != nil {
			return nil, fmt.Errorf("unsupported JSONPath %q: %w", path, err)
		}

		steps = append(steps, step)
	}

	return steps, nil
}

// parseDotStep parses the name that follows a dot, where a backslash takes the
// next character literally.
func parseDotStep(rest string) (pathStep, string, error) {
	var name strings.Builder

	end := 0
	for ; end < len(rest) && rest[end] != '.' && rest[end] != '['; end++ {
		if rest[end] == '\\' && end+1 < len(rest) {
			end++
		}

		name.WriteByte(rest[end])
	}

	if name.Len() == 0 {
		return pathStep{}, "", fmt.Errorf("empty field name")
	}

	if name.String() == "*" {
		return pathStep{wildcard: true}, rest[end:], nil
	}

	return pathStep{name: name.String()}, rest[end:], nil
}

// parseBracketStep parses what follows "[".
func parseBracketStep(rest string) (pathStep, string, error) {
	if rest != "" && (rest[0] == '\'' || rest[0] == '"') {
		return parseQuotedStep(rest)
	}

	selector, rest, ok := strings.Cut(rest, "]")
	if !ok {
		return pathStep{}, "", fmt.Errorf("unclosed [")
	}

	if selector == "*" {
		return pathStep{wildcard: true}, rest, nil
	}

	if from, to, isSlice := strings.Cut(selector, ":"); isSlice {
		step := pathStep{slice: true}

		var fromOK, toOK bool

		step.from, fromOK = optionalIndex(from)
		step.to, toOK = optionalIndex(to)

		if !fromOK || !toOK {
			return pathStep{}, "", fmt.Errorf("invalid slice %q", selector)
		}

		return step, rest, nil
	}

	index, err := strconv.Atoi(selector)
	if err != nil {
		return pathStep{}, "", fmt.Errorf("invalid selector %q", selector)
	}

	return pathStep{index: &index}, rest, nil
}

// parseQuotedStep parses "'name']", starting at the quote.
func parseQuotedStep(rest string) (pathStep, string, error) {
	quote := rest[0]

	var name strings.Builder

	for i := 1; i < len(rest); i++ {
		switch {
		case rest[i] == '\\' && i+1 < len(rest):
			i++
		case rest[i] == quote:
			after, ok := strings.CutPrefix(rest[i+1:], "]")
			if !ok {
				return pathStep{}, "", fmt.Errorf("unclosed [")
			}

			return pathStep{name: name.String()}, after, nil
		}

		name.WriteByte(rest[i])
	}

	return pathStep{}, "", fmt.Errorf("unclosed quote")
}

// optionalIndex parses a bound of a slice, nil when it is left out.
func optionalIndex(s string) (*int, bool) {
	if s == "" {
		return nil, true
	}

	index, err := strconv.Atoi(s)

	return &index, err == nil
}

// elementIndex resolves an index, which counts from the end when negative.
func elementIndex(index, length int) (int, bool) {
	if index < 0 {
		index += length
	}

	return index, index >= 0 && index < length
}

// sliceBound resolves a bound of a slice, clamped to the array.
func sliceBound(bound *int, fallback, length int) int {
	if bound == nil {
		return fallback
	}

	i := *bound
	if i < 0 {
		i += length
	}

	return min(max(i, 0), length)
}

// apply returns the values the step selects in node.
func (s pathStep) apply(node any) ([]any, error) {
	object, isObject := node.(map[string]any)
	list, isList := node.([]any)

	switch {
	case s.wildcard:
		if isObject {
			values := make([]any, 0, len(object))
			for _, key := range slices.Sorted(maps.Keys(object)) {
				values = append(values, object[key])
			}

			return values, nil
		}

		return list, nil
	case s.slice:
		from := sliceBound(s.from, 0, len(list))

		return list[from:max(from, sliceBound(s.to, len(list), len(list)))], nil
	case s.index != nil:
		i, ok := elementIndex(*s.index, len(list))
		if !isList || !ok {
			return nil, fmt.Errorf("no element %d", *s.index)
		}

		return []any{list[i]}, nil
	default:
		if !isObject {
			return nil, fmt.Errorf("cannot access field %q on non-object", s.name)
		}

		value, ok := object[s.name]
		if !ok {
			return nil, fmt.Errorf("field %q not found", s.name)
		}

		return []any{value}, nil
	}
}

// resolveAnyJSONPath resolves a Path against an already-decoded JSON value of
// any shape. A Path that can select several values yields them as an array,
// leaving out the branches it does not match.
func resolveAnyJSONPath(path string, data any) (any, error) {
	path, data = selectScope(path, data)

	steps, err := parsePath(path)
	if err != nil {
		return nil, err
	}

	nodes := []any{data}
	many := false

	for _, step := range steps {
		many = many || step.selectsMany()
		next := []any{}

		for _, node := range nodes {
			values, err := step.apply(node)
			if err != nil && !many {
				return nil, fmt.Errorf("jsonPath %q: %w", path, err)
			}

			next = append(next, values...)
		}

		nodes = next
	}

	if many {
		return nodes, nil
	}

	return nodes[0], nil
}

// setAtPath returns node with value at the Reference Path steps, creating the
// missing objects. ok is false if the path does not fit node.
func setAtPath(node any, steps []pathStep, value any) (any, bool) {
	if len(steps) == 0 {
		return value, true
	}

	step := steps[0]

	if step.index != nil {
		list, isList := node.([]any)

		i, ok := elementIndex(*step.index, len(list))
		if !isList || !ok {
			return nil, false
		}

		list[i], ok = setAtPath(list[i], steps[1:], value)

		return list, ok
	}

	if node == nil {
		node = map[string]any{}
	}

	object, ok := node.(map[string]any)
	if !ok {
		return nil, false
	}

	object[step.name], ok = setAtPath(object[step.name], steps[1:], value)

	return object, ok
}
