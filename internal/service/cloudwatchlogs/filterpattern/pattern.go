// Package filterpattern matches log events against CloudWatch Logs filter
// patterns: terms, regular expressions, JSON patterns and space-delimited ones.
//
// Where the AWS documentation leaves a case open, the package follows what
// TestMetricFilter of AWS was measured to answer.
package filterpattern

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxRegexes is how many regular expressions a pattern can hold.
	maxRegexes = 2
	// everything is the pattern the documentation gives to match all events.
	everything = `" "`
)

// Matcher reports whether a log event message matches a filter pattern.
type Matcher func(message string) bool

// Error is a filter pattern that CloudWatch Logs refuses.
type Error struct {
	// Detail says what is wrong, and is empty where AWS does not say.
	Detail string
}

// Error returns the message with which FilterLogEvents refuses the pattern.
func (e *Error) Error() string {
	if e.Detail == "" {
		return "Invalid filter pattern"
	}

	return "Invalid filter pattern: " + e.Detail
}

func syntaxError() error {
	return &Error{}
}

func invalidTerm(term string) error {
	return &Error{Detail: "Invalid character(s) in term '" + term + "'"}
}

// Parse returns the matcher of a filter pattern, or an *Error. A blank pattern
// and " " match every message.
func Parse(pattern string) (Matcher, error) {
	// The regular expressions that the pattern turns into need valid UTF-8.
	if !utf8.ValidString(pattern) {
		return nil, syntaxError()
	}

	text := strings.TrimSpace(pattern)

	switch {
	case text == "" || text == everything:
		return func(string) bool { return true }, nil
	case text[0] == '{':
		return parseJSON(text)
	case text[0] == '[':
		return parseFields(text)
	case text[0] == '%':
		return parseRegex(text)
	default:
		return parseTerms(text)
	}
}

// parseRegex parses a pattern that is one regular expression.
func parseRegex(pattern string) (Matcher, error) {
	if len(pattern) < 2 || !strings.HasSuffix(pattern, "%") {
		return nil, &Error{Detail: "If a filter pattern starts with '%' it must end with '%'"}
	}

	expression, err := compileRegex(pattern[1 : len(pattern)-1])
	if err != nil {
		return nil, err
	}

	return expression.MatchString, nil
}

// terms are the terms of a pattern for unstructured log events.
type terms struct {
	required, excluded, optional []string
}

// match reports whether message has every required term and no excluded one.
// The optional terms count only where they stand alone, as AWS ignores them
// beside any other term.
func (t *terms) match(message string) bool {
	contains := func(term string) bool { return strings.Contains(message, term) }

	if len(t.required) == 0 && len(t.excluded) == 0 {
		return slices.ContainsFunc(t.optional, contains)
	}

	missing := func(term string) bool { return !contains(term) }

	return !slices.ContainsFunc(t.required, missing) && !slices.ContainsFunc(t.excluded, contains)
}

// parseTerms parses terms and quoted phrases, each of which "-" excludes and "?"
// makes optional.
func parseTerms(pattern string) (Matcher, error) {
	s := &scanner{text: pattern}
	parsed := &terms{}

	for !s.done() {
		list := &parsed.required

		switch {
		case s.eat("-"):
			list = &parsed.excluded
		case s.eat("?"):
			list = &parsed.optional
		}

		term, err := s.term()
		if err != nil {
			return nil, err
		}

		*list = append(*list, term)
	}

	return parsed.match, nil
}

// term reads a quoted phrase or a bare term.
func (s *scanner) term() (string, error) {
	start := s.pos

	if strings.HasPrefix(s.rest(), `"`) {
		phrase, ok := s.quoted()

		switch {
		case !ok:
			return "", invalidTerm(s.text[start:])
		case phrase == "":
			return "", invalidTerm(`""`)
		case s.rest() != "" && !unicode.IsSpace(s.peek()):
			return "", syntaxError()
		}

		return phrase, nil
	}

	word := s.word(isTermRune)
	next := s.rest()

	// "-" and "?" start the next term even without a space before them.
	switch {
	case next != "" && !unicode.IsSpace(s.peek()) && next[0] != '-' && next[0] != '?':
		return "", invalidTerm(string(s.peek()))
	case word == "":
		return "", invalidTerm(s.text[max(start-1, 0):start])
	}

	return word, nil
}

func isTermRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.'
}
