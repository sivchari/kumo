package filterpattern

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	// maxWildcards is how many wildcard selectors a pattern can hold.
	maxWildcards = 3
	// anyChild is the wildcard of a selector.
	anyChild = "*"
)

// condition reports whether a JSON log event holds what a pattern asks for.
type condition func(event map[string]any) bool

// jsonParser reads the expression between the braces of a JSON pattern.
type jsonParser struct {
	scanner

	wildcards int
}

// parseJSON parses a pattern such as { $.status = 200 && $.tags[*] = "a" }.
func parseJSON(pattern string) (Matcher, error) {
	if len(pattern) < 2 || !strings.HasSuffix(pattern, "}") {
		return nil, &Error{Detail: "If a filter pattern starts with '{' it must end with '}'"}
	}

	p := &jsonParser{scanner: scanner{text: pattern[1 : len(pattern)-1]}}

	matches, err := p.or()
	if err != nil {
		return nil, err
	}

	if !p.done() || p.wildcards > maxWildcards {
		return nil, syntaxError()
	}

	if err := p.checkRegexes(); err != nil {
		return nil, err
	}

	return func(message string) bool {
		event := decodeObject(message)

		return event != nil && matches(event)
	}, nil
}

// or parses conditions joined by "||", which binds less than "&&".
func (p *jsonParser) or() (condition, error) {
	left, err := p.and()

	for err == nil && p.eat("||") {
		var right condition

		right, err = p.and()
		first := left
		left = func(event map[string]any) bool { return first(event) || right(event) }
	}

	return left, err
}

func (p *jsonParser) and() (condition, error) {
	left, err := p.primary()

	for err == nil && p.eat("&&") {
		var right condition

		right, err = p.primary()
		first := left
		left = func(event map[string]any) bool { return first(event) && right(event) }
	}

	return left, err
}

// primary parses a condition on a selector, or an expression in parentheses.
func (p *jsonParser) primary() (condition, error) {
	if p.eat("(") {
		inner, err := p.or()
		if err == nil && !p.eat(")") {
			err = syntaxError()
		}

		return inner, err
	}

	path, err := p.selector()
	if err != nil {
		return nil, err
	}

	switch p.keyword() {
	case "":
		compare, err := p.comparison()
		if err != nil {
			return nil, err
		}

		return path.compare(compare), nil
	case "IS":
		return p.is(path)
	case "NOT":
		if p.keyword() != "EXISTS" {
			return nil, syntaxError()
		}

		return func(event map[string]any) bool {
			values, _ := path.values(event)

			return len(values) == 0
		}, nil
	default:
		return nil, syntaxError()
	}
}

// keyword consumes a word such as IS, in any case, and returns it in upper case.
func (p *jsonParser) keyword() string {
	p.skipSpace()

	return strings.ToUpper(p.word(unicode.IsLetter))
}

// is parses the rest of an IS NULL, IS TRUE or IS FALSE condition.
func (p *jsonParser) is(path selector) (condition, error) {
	var holds func(any) bool

	switch word := p.keyword(); word {
	case "NULL":
		holds = func(value any) bool {
			elements, isArray := value.([]any)

			// AWS finds a null in an array that the selector names.
			return value == nil || (isArray && !path.wildcard() && slices.Contains(elements, nil))
		}
	case "TRUE", "FALSE":
		holds = func(value any) bool {
			b, ok := value.(bool)

			return ok && b == (word == "TRUE")
		}
	case "NOT":
		return nil, invalidTerm(word)
	default:
		return nil, syntaxError()
	}

	return func(event map[string]any) bool {
		values, _ := path.values(event)

		return slices.ContainsFunc(values, holds)
	}, nil
}

// step is one part of a selector: a field name, an index or a wildcard.
type step string

// selector points at values of a JSON log event.
type selector []step

// selector parses a selector such as $.users[0].email or $.['a.b'].
func (p *jsonParser) selector() (selector, error) {
	if !p.eat("$") {
		return nil, syntaxError()
	}

	var path selector

	for {
		var (
			next step
			err  error
		)

		switch rest := p.rest(); {
		case strings.HasPrefix(rest, "."):
			p.pos++
			next, err = p.field()
		case strings.HasPrefix(rest, "[") && len(path) > 0:
			next, err = p.index()
		case len(path) == 0:
			return nil, invalidTerm(p.text[p.pos-1 : min(p.pos+1, len(p.text))])
		default:
			return path, p.countWildcards(path)
		}

		if err != nil {
			return nil, err
		}

		path = append(path, next)
	}
}

// field parses what follows the "." of a selector.
func (p *jsonParser) field() (step, error) {
	start := p.pos

	switch rest := p.rest(); {
	case strings.HasPrefix(rest, anyChild):
		p.pos++

		return anyChild, nil
	case strings.HasPrefix(rest, "['"):
		name, _, found := strings.Cut(rest[2:], "']")
		if !found {
			return "", invalidTerm(rest)
		}

		p.pos += len(name) + len("['']")

		return step(name), nil
	}

	name := p.word(func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' })
	if name == "" {
		return "", invalidTerm(p.text[max(start-2, 0):min(start+2, len(p.text))])
	}

	return step(name), nil
}

// index parses the [0] or [*] of a selector.
func (p *jsonParser) index() (step, error) {
	inside, _, found := strings.Cut(p.rest()[1:], "]")
	if _, err := strconv.ParseUint(inside, 10, 31); !found || (inside != anyChild && err != nil) {
		return "", invalidTerm(p.rest()[:min(2, len(p.rest()))])
	}

	p.pos += len(inside) + len("[]")

	return step(inside), nil
}

func (p *jsonParser) countWildcards(path selector) error {
	found := 0

	for _, s := range path {
		if s == anyChild {
			found++
		}
	}

	if found > 1 {
		return &Error{Detail: "Your filter pattern has a JSON path selector that exceeds the maximum of 1 wildcard allowed per json selector."}
	}

	p.wildcards += found

	return nil
}

func (path selector) wildcard() bool {
	return slices.Contains(path, anyChild)
}

// values returns what the selector points at, and whether the event has the part
// of it that comes before a wildcard.
func (path selector) values(value any) ([]any, bool) {
	for i, s := range path {
		if s == anyChild {
			var values []any

			for _, child := range children(value) {
				found, _ := path[i+1:].values(child)
				values = append(values, found...)
			}

			return values, true
		}

		child, ok := s.of(value)
		if !ok {
			return nil, false
		}

		value = child
	}

	return []any{value}, true
}

// of returns the field or element of value that the step names.
func (s step) of(value any) (any, bool) {
	switch container := value.(type) {
	case map[string]any:
		child, ok := container[string(s)]

		return child, ok
	case []any:
		i, err := strconv.Atoi(string(s))
		if err != nil || i < 0 || i >= len(container) {
			return nil, false
		}

		return container[i], true
	default:
		return nil, false
	}
}

func children(value any) []any {
	switch container := value.(type) {
	case map[string]any:
		return slices.Collect(maps.Values(container))
	case []any:
		return container
	default:
		return nil
	}
}

// compare returns the condition that a value the selector points at passes c.
// Behind a wildcard, "!=" means that no value is equal, even when there is none.
func (path selector) compare(c comparison) condition {
	negated := c.operator == opNotEqual && path.wildcard()
	if negated {
		c.operator = opEqual
	}

	passes := func(value any) bool {
		s, ok := scalarOf(value)

		return ok && c.holds(s)
	}

	return func(event map[string]any) bool {
		values, found := path.values(event)

		return found && slices.ContainsFunc(values, passes) != negated
	}
}

// scalarOf returns a string or a number of a JSON log event. Other values do not
// compare with anything.
func scalarOf(value any) (scalar, bool) {
	switch v := value.(type) {
	case string:
		return scalar{text: v}, true
	case json.Number:
		number, _ := parseNumber(v.String(), false)

		return scalar{text: numberText(v.String(), number), isNumber: true, number: number}, true
	default:
		return scalar{}, false
	}
}

// numberText writes a number as AWS matches texts against it: an integer as it
// is, and any other as a decimal with a point.
func numberText(written string, number *big.Float) string {
	if number == nil || !strings.ContainsAny(written, ".eE") {
		return written
	}

	approximate, _ := number.Float64()

	text := strconv.FormatFloat(approximate, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}

	return text
}

// decodeObject returns the JSON object that a message is, or nil.
func decodeObject(message string) map[string]any {
	decoder := json.NewDecoder(strings.NewReader(message))
	decoder.UseNumber()

	var event map[string]any
	if err := decoder.Decode(&event); err != nil {
		return nil
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil
	}

	return event
}
