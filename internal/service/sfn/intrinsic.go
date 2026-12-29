package sfn

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	intrinsicPrefix             = "States."
	errorStatesIntrinsicFailure = "States.IntrinsicFailure"
	// maxIntrinsicDepth is how many functions may be nested in one field.
	maxIntrinsicDepth = 10
)

// intrinsicCall is a parsed intrinsic function invocation.
type intrinsicCall struct {
	name string
	args []intrinsicArg
}

// intrinsicArg is a literal, a path or a nested call.
type intrinsicArg struct {
	literal any
	path    string
	call    *intrinsicCall
}

// quotedString is a string literal with its escapes, which States.Format needs
// to tell an escaped brace from a placeholder.
type quotedString string

// intrinsicParser reads an invocation from left to right.
type intrinsicParser struct {
	rest string
}

// parseIntrinsic parses a field value that invokes an intrinsic function.
func parseIntrinsic(expression string) (*intrinsicCall, error) {
	p := &intrinsicParser{rest: expression}

	call, err := p.call(1)
	if err != nil {
		return nil, fmt.Errorf("intrinsic function %q: %w", expression, err)
	}

	if strings.TrimSpace(p.rest) != "" {
		return nil, fmt.Errorf("intrinsic function %q: unexpected %q", expression, p.rest)
	}

	return call, nil
}

func (p *intrinsicParser) skipSpace() {
	p.rest = strings.TrimLeft(p.rest, " \t\n\r")
}

// consume reports whether c comes next, and passes it.
func (p *intrinsicParser) consume(c byte) bool {
	p.skipSpace()

	if p.rest == "" || p.rest[0] != c {
		return false
	}

	p.rest = p.rest[1:]

	return true
}

func (p *intrinsicParser) call(depth int) (*intrinsicCall, error) {
	if depth > maxIntrinsicDepth {
		return nil, fmt.Errorf("more than %d nested functions", maxIntrinsicDepth)
	}

	name, rest, ok := strings.Cut(p.rest, "(")
	name = strings.TrimSpace(name)

	if _, known := intrinsicFunctions[name]; !ok || !known {
		return nil, fmt.Errorf("unknown function %q", name)
	}

	p.rest = rest
	call := &intrinsicCall{name: name}

	if p.consume(')') {
		return call, nil
	}

	for {
		arg, err := p.argument(depth)
		if err != nil {
			return nil, err
		}

		call.args = append(call.args, arg)

		if p.consume(')') {
			return call, nil
		}

		if !p.consume(',') {
			return nil, fmt.Errorf("expected \",\" or \")\" at %q", p.rest)
		}
	}
}

func (p *intrinsicParser) argument(depth int) (intrinsicArg, error) {
	p.skipSpace()

	switch {
	case strings.HasPrefix(p.rest, "'"):
		literal, err := p.quoted()

		return intrinsicArg{literal: literal}, err
	case strings.HasPrefix(p.rest, "$"):
		return intrinsicArg{path: p.path()}, nil
	case strings.HasPrefix(p.rest, intrinsicPrefix):
		call, err := p.call(depth + 1)

		return intrinsicArg{call: call}, err
	}

	end := strings.IndexAny(p.rest, ",)")
	if end < 0 {
		return intrinsicArg{}, errors.New("unclosed \"(\"")
	}

	var literal any
	if err := decodeJSON([]byte(p.rest[:end]), &literal); err != nil {
		return intrinsicArg{}, fmt.Errorf("invalid argument %q", p.rest[:end])
	}

	p.rest = p.rest[end:]

	return intrinsicArg{literal: literal}, nil
}

// quoted reads an apostrophe-delimited string, keeping its escapes.
func (p *intrinsicParser) quoted() (quotedString, error) {
	for i := 1; i < len(p.rest); i++ {
		switch p.rest[i] {
		case '\\':
			if i+1 >= len(p.rest) || !strings.ContainsRune(`'{}\`, rune(p.rest[i+1])) {
				return "", errors.New("invalid escape")
			}

			i++
		case '\'':
			literal := quotedString(p.rest[1:i])
			p.rest = p.rest[i+1:]

			return literal, nil
		}
	}

	return "", errors.New("unclosed string")
}

// path reads a path argument, which ends at a "," or ")" outside brackets.
func (p *intrinsicParser) path() string {
	brackets := 0
	quote := byte(0)
	end := 0

	for ; end < len(p.rest); end++ {
		c := p.rest[end]

		switch {
		case c == '\\':
			end++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case brackets > 0 && (c == '\'' || c == '"'):
			quote = c
		case c == '[':
			brackets++
		case c == ']':
			brackets--
		case brackets == 0 && (c == ',' || c == ')'):
			path := strings.TrimSpace(p.rest[:end])
			p.rest = p.rest[end:]

			return path
		}
	}

	path := strings.TrimSpace(p.rest)
	p.rest = ""

	return path
}

// unescape returns the value of a string literal.
func (q quotedString) unescape() string {
	var out strings.Builder

	for i := 0; i < len(q); i++ {
		if q[i] == '\\' {
			i++
		}

		out.WriteByte(q[i])
	}

	return out.String()
}

// evaluateIntrinsic invokes the function of expression, whose path arguments
// apply to scope. A function that cannot be invoked is States.IntrinsicFailure.
func evaluateIntrinsic(expression string, scope pathScope) (any, error) {
	call, err := parseIntrinsic(expression)
	if err != nil {
		return nil, &failStateError{errorName: errorStatesIntrinsicFailure, cause: err.Error()}
	}

	return call.evaluate(scope)
}

func (c *intrinsicCall) evaluate(scope pathScope) (any, error) {
	args := make([]any, len(c.args))

	for i, arg := range c.args {
		var err error

		switch {
		case arg.call != nil:
			args[i], err = arg.call.evaluate(scope)
		case arg.path != "":
			args[i], err = resolveAnyJSONPath(arg.path, scope)
		default:
			args[i] = arg.literal
		}

		if err != nil {
			return nil, err
		}
	}

	// Only States.Format reads the escapes of a literal.
	if c.name != intrinsicFormat {
		for i := range args {
			if q, ok := args[i].(quotedString); ok {
				args[i] = q.unescape()
			}
		}
	}

	function := intrinsicFunctions[c.name]

	if len(args) < function.minArgs || function.maxArgs >= 0 && len(args) > function.maxArgs {
		return nil, &failStateError{
			errorName: errorStatesIntrinsicFailure,
			cause:     fmt.Sprintf("%s: wrong number of arguments (%d)", c.name, len(args)),
		}
	}

	value, err := function.invoke(args)
	if err != nil {
		return nil, &failStateError{errorName: errorStatesIntrinsicFailure, cause: fmt.Sprintf("%s: %v", c.name, err)}
	}

	return value, nil
}

// resolveFailField resolves ErrorPath or CausePath of a Fail state, which is a
// path or an intrinsic function that gives a string.
func resolveFailField(path, input string) (string, error) {
	if !strings.HasPrefix(path, intrinsicPrefix) {
		return resolveStringPath(path, input)
	}

	var data any
	if err := decodeJSON([]byte(input), &data); err != nil {
		return "", fmt.Errorf("parse input: %w", err)
	}

	value, err := evaluateIntrinsic(path, pathScope{data: data})
	if err != nil {
		return "", err
	}

	s, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%q did not give a string", path)
	}

	return s, nil
}

// validatePayloadTemplates checks the intrinsic functions that the Payload
// Templates of a state invoke.
func (v *definitionValidator) validatePayloadTemplates(state *stateDefinition, location string) {
	var itemSelector any
	if len(state.ItemSelector) > 0 {
		// A selector that is not an object is reported when it runs.
		_ = json.Unmarshal(state.ItemSelector, &itemSelector)
	}

	v.validateIntrinsics(state.Parameters, location+"/Parameters")
	v.validateIntrinsics(state.ResultSelector, location+"/ResultSelector")
	v.validateIntrinsics(itemSelector, location+"/ItemSelector")
}

func (v *definitionValidator) validateIntrinsics(template any, location string) {
	switch value := template.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			expression, ok := value[key].(string)
			if ok && strings.HasSuffix(key, ".$") && strings.HasPrefix(expression, intrinsicPrefix) {
				if _, err := parseIntrinsic(expression); err != nil {
					v.addError(codeSchemaValidationFailed, location+"/"+key, err.Error())
				}
			}

			v.validateIntrinsics(value[key], location+"/"+key)
		}
	case []any:
		for i, item := range value {
			v.validateIntrinsics(item, fmt.Sprintf("%s[%d]", location, i))
		}
	}
}

// naturalString is the text of a value inside another string: a string is not
// quoted.
func naturalString(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case nil, bool, json.Number, int:
		encoded, err := encodeCompact(v)

		return encoded, err
	default:
		return "", errors.New("an array or object cannot be part of a string")
	}
}
