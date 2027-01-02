package filterpattern

import (
	"slices"
	"strings"
	"unicode"
)

// ellipsis stands for any number of fields in a space-delimited pattern.
const ellipsis = "..."

// field is one field of a space-delimited pattern. Its conditions hold when all
// of one of the alternatives do.
type field struct {
	name         string
	alternatives [][]comparison
}

func (f field) accepts(value string) bool {
	if len(f.alternatives) == 0 {
		return true
	}

	number, isNumber := parseNumber(value, false)
	s := scalar{text: value, isNumber: isNumber, number: number}

	return slices.ContainsFunc(f.alternatives, func(all []comparison) bool {
		return !slices.ContainsFunc(all, func(c comparison) bool { return !c.holds(s) })
	})
}

// fields is a space-delimited pattern: the fields before "..." and those after it.
type fields struct {
	before, after []field
	open          bool
}

// parseFields parses a pattern such as [ip, user, ..., status = 4*, bytes].
func parseFields(pattern string) (Matcher, error) {
	parsed, err := parseFieldList(pattern)
	if err != nil {
		return nil, err
	}

	return parsed.match, nil
}

func parseFieldList(pattern string) (*fields, error) {
	if !strings.HasPrefix(pattern, "[") || len(pattern) < 2 || !strings.HasSuffix(pattern, "]") {
		return nil, &Error{Detail: "If a filter pattern starts with '[' it must end with ']'"}
	}

	s := &scanner{text: pattern[1 : len(pattern)-1]}
	parsed := &fields{}
	names := map[string]bool{}

	for {
		if err := s.field(parsed, names); err != nil {
			return nil, err
		}

		if !s.eat(",") {
			break
		}
	}

	if !s.done() {
		return nil, syntaxError()
	}

	if err := s.checkRegexes(); err != nil {
		return nil, err
	}

	return parsed, nil
}

// field parses one field or "..." into parsed.
func (s *scanner) field(parsed *fields, names map[string]bool) error {
	if s.eat(ellipsis) {
		if parsed.open {
			return &Error{Detail: "Duplicate field '" + ellipsis + "'"}
		}

		parsed.open = true

		return nil
	}

	s.skipSpace()

	next := field{name: s.word(isNameRune)}
	if next.name != "" {
		if unicode.IsDigit(rune(next.name[0])) {
			return invalidTerm(next.name)
		}

		if names[next.name] {
			return &Error{Detail: "Duplicate field '" + next.name + "'"}
		}

		names[next.name] = true

		var err error
		if next.alternatives, err = s.alternatives(next.name); err != nil {
			return err
		}
	}

	if parsed.open {
		parsed.after = append(parsed.after, next)
	} else {
		parsed.before = append(parsed.before, next)
	}

	return nil
}

// alternatives parses the conditions after the name of a field, if it has any:
// comparisons joined by "&&", which binds more than "||".
func (s *scanner) alternatives(name string) ([][]comparison, error) {
	if s.done() || strings.HasPrefix(s.rest(), ",") {
		return nil, nil
	}

	alternatives := [][]comparison{nil}

	for {
		c, err := s.comparison()
		if err != nil {
			return nil, err
		}

		alternatives[len(alternatives)-1] = append(alternatives[len(alternatives)-1], c)

		switch {
		case s.eat("||"):
			alternatives = append(alternatives, nil)
		case !s.eat("&&"):
			return alternatives, nil
		}

		s.skipSpace()

		if other := s.word(isNameRune); other != name {
			return nil, &Error{Detail: "Multiple variables used in a single filter. Var1 : " + name + ", Var2 : " + other}
		}
	}
}

func isNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// logField is a field of a log event and where it starts in the message.
type logField struct {
	value string
	start int
}

// splitFields splits a message at spaces, keeping what stands between double
// quotes or brackets as one field.
func splitFields(message string) []logField {
	var split []logField

	for at := 0; ; {
		start := len(message) - len(strings.TrimLeftFunc(message[at:], unicode.IsSpace))
		if start == len(message) {
			return split
		}

		value, length := nextField(message[start:])
		split = append(split, logField{value: value, start: start})
		at = start + length
	}
}

// nextField returns the field at the start of text and how much of text it takes.
func nextField(text string) (string, int) {
	var closing byte

	switch text[0] {
	case '"':
		closing = '"'
	case '[':
		closing = ']'
	}

	// An opening that is never closed is an ordinary character.
	if closing != 0 {
		if end := strings.IndexByte(text[1:], closing); end >= 0 {
			return text[1 : end+1], end + 2
		}
	}

	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		end = len(text)
	}

	return text[:end], end
}

// match reports whether a message has the fields of the pattern. Without "...",
// the last field of the pattern takes all that is left of the message.
func (f *fields) match(message string) bool {
	split := splitFields(message)
	if len(split) < len(f.before)+len(f.after) {
		return false
	}

	for i, spec := range f.before {
		value := split[i].value
		if !f.open && i == len(f.before)-1 && len(split) > len(f.before) {
			value = message[split[i].start:]
		}

		if !spec.accepts(value) {
			return false
		}
	}

	tail := split[len(split)-len(f.after):]

	for i, spec := range f.after {
		if !spec.accepts(tail[i].value) {
			return false
		}
	}

	return true
}
