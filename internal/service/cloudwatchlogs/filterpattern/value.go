package filterpattern

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	opEqual        = "="
	opNotEqual     = "!="
	opLess         = "<"
	opGreater      = ">"
	opLessEqual    = "<="
	opGreaterEqual = ">="
)

// regexSymbols are the characters beside ASCII letters and digits that AWS
// allows in a regular expression.
const regexSymbols = ":_#=@/;,-^$?[]{}|\\*+."

// numberPrecision keeps integers beyond the 53 bits of a double apart.
const numberPrecision = 200

var numberPattern = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)

// regexToken finds an escape, a character class or a repetition without a
// minimum, so that only the last is rewritten and not what looks like it inside
// the others.
var regexToken = regexp.MustCompile(`\\.|\[\^?\]?(?:\\.|\[:\^?[a-z]+:\]|[^\\\]])*\]|\{,\d+\}`)

// literal is the right side of a comparison.
type literal struct {
	text string
	// match is set for a regular expression and for a text with wildcards.
	match *regexp.Regexp
	// isNumber is set for an unquoted number; number is nil when it is too large
	// to compare.
	isNumber bool
	number   *big.Float
	quoted   bool
}

// scalar is what a comparison reads from a log event.
type scalar struct {
	text     string
	isNumber bool
	number   *big.Float
}

// comparison is an operator and what it compares with.
type comparison struct {
	operator string
	value    literal
}

// equal reports whether s is the literal, and whether the two can be compared at all.
func (c comparison) equal(s scalar) (equal, ok bool) {
	switch {
	case c.value.match != nil:
		return c.value.match.MatchString(s.text), true
	case c.value.isNumber && s.isNumber:
		if c.value.number == nil || s.number == nil {
			return false, false
		}

		return c.value.number.Cmp(s.number) == 0, true
	default:
		return c.value.text == s.text, true
	}
}

// holds reports whether the comparison is true of s.
func (c comparison) holds(s scalar) bool {
	if c.operator == opEqual || c.operator == opNotEqual {
		equal, ok := c.equal(s)

		return ok && equal == (c.operator == opEqual)
	}

	if c.value.number == nil || s.number == nil {
		return false
	}

	order := s.number.Cmp(c.value.number)

	switch c.operator {
	case opLess:
		return order < 0
	case opGreater:
		return order > 0
	case opLessEqual:
		return order <= 0
	default:
		return order >= 0
	}
}

// parseNumber reads text as a number. isNumber is false when it is none, and the
// value is nil when it is too large for a double. A number too small for one is
// zero in a log event, but a pattern keeps it apart from zero.
func parseNumber(text string, inPattern bool) (value *big.Float, isNumber bool) {
	if !numberPattern.MatchString(text) {
		return nil, false
	}

	approximate, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, true
	}

	if approximate != 0 {
		exact, _, err := big.ParseFloat(text, 10, numberPrecision, big.ToNearestEven)
		if err != nil {
			return nil, true
		}

		return exact, true
	}

	mantissa, _, _ := strings.Cut(strings.ToLower(text), "e")
	if inPattern && strings.ContainsAny(mantissa, "123456789") {
		return big.NewFloat(math.Copysign(math.SmallestNonzeroFloat64, approximate)), true
	}

	return new(big.Float), true
}

// compileRegex compiles the expression between two "%".
func compileRegex(expression string) (*regexp.Regexp, error) {
	if expression == "" {
		return nil, invalidTerm("%%")
	}

	for i, r := range expression {
		isAlphanumeric := r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r))
		if !isAlphanumeric && !strings.ContainsRune(regexSymbols, r) {
			return nil, invalidTerm("%" + expression[:i+utf8.RuneLen(r)])
		}
	}

	// Go reads {,n} as text, where AWS lets a repetition leave out its minimum.
	readable := regexToken.ReplaceAllStringFunc(expression, func(token string) string {
		if repetition, found := strings.CutPrefix(token, "{,"); found {
			return "{0," + repetition
		}

		return token
	})

	compiled, err := regexp.Compile(readable)
	if err != nil {
		return nil, &Error{Detail: "Failed to compile regular expression."}
	}

	return compiled, nil
}

// wildcard compiles a text in which "*" stands for any characters.
func wildcard(text string) *regexp.Regexp {
	return regexp.MustCompile("(?s)^" + strings.ReplaceAll(regexp.QuoteMeta(text), `\*`, ".*") + "$")
}

// scanner reads a filter pattern.
type scanner struct {
	text    string
	pos     int
	regexes int
}

func (s *scanner) rest() string {
	return s.text[s.pos:]
}

func (s *scanner) peek() rune {
	r, _ := utf8.DecodeRuneInString(s.rest())

	return r
}

func (s *scanner) skipSpace() {
	s.pos = len(s.text) - len(strings.TrimLeftFunc(s.rest(), unicode.IsSpace))
}

// done reports whether only space is left.
func (s *scanner) done() bool {
	s.skipSpace()

	return s.rest() == ""
}

// eat consumes token, after any space, if it is next.
func (s *scanner) eat(token string) bool {
	s.skipSpace()

	if !strings.HasPrefix(s.rest(), token) {
		return false
	}

	s.pos += len(token)

	return true
}

// word consumes the longest run of runes that keep accepts.
func (s *scanner) word(keep func(rune) bool) string {
	rest := s.rest()

	end := strings.IndexFunc(rest, func(r rune) bool { return !keep(r) })
	if end < 0 {
		end = len(rest)
	}

	s.pos += end

	return rest[:end]
}

// quoted consumes the string at the quote under the scanner, in which a
// backslash escapes a quote or a backslash.
func (s *scanner) quoted() (string, bool) {
	var value strings.Builder

	for i := s.pos + 1; i < len(s.text); i++ {
		switch c := s.text[i]; {
		case c == '"':
			s.pos = i + 1

			return value.String(), true
		case c == '\\' && i+1 < len(s.text) && (s.text[i+1] == '"' || s.text[i+1] == '\\'):
			i++
			value.WriteByte(s.text[i])
		default:
			value.WriteByte(c)
		}
	}

	return "", false
}

// operator consumes a comparison operator, or returns "" if none is next.
func (s *scanner) operator() string {
	for _, operator := range []string{opNotEqual, opLessEqual, opGreaterEqual, opEqual, opLess, opGreater} {
		if s.eat(operator) {
			if strings.HasPrefix(s.rest(), opEqual) {
				return ""
			}

			return operator
		}
	}

	return ""
}

// comparison consumes an operator and its value.
func (s *scanner) comparison() (comparison, error) {
	operator := s.operator()
	if operator == "" {
		return comparison{}, syntaxError()
	}

	s.skipSpace()
	start := s.pos

	value, err := s.literal()
	if err != nil {
		return comparison{}, err
	}

	// Only numbers have an order.
	if operator != opEqual && operator != opNotEqual && !value.isNumber {
		if value.quoted {
			return comparison{}, invalidTerm(s.text[start:s.pos])
		}

		return comparison{}, syntaxError()
	}

	return comparison{operator: operator, value: value}, nil
}

// literal consumes a quoted string, a regular expression or a bare word.
func (s *scanner) literal() (literal, error) {
	switch {
	case strings.HasPrefix(s.rest(), `"`):
		return s.quotedLiteral()
	case strings.HasPrefix(s.rest(), "%"):
		return s.regexLiteral()
	}

	word := s.word(isValueRune)

	if next := s.peek(); s.rest() != "" && !unicode.IsSpace(next) && !strings.ContainsRune(")&|,", next) {
		return literal{}, invalidTerm(string(next))
	}

	// "null" is not a value: AWS asks for IS NULL.
	if word == "" || word == "null" {
		return literal{}, syntaxError()
	}

	value := literal{text: word}
	value.number, value.isNumber = parseNumber(word, true)

	if strings.Contains(word, "*") {
		value.match = wildcard(word)
	}

	return value, nil
}

func (s *scanner) quotedLiteral() (literal, error) {
	start := s.pos

	text, ok := s.quoted()
	if !ok {
		return literal{}, invalidTerm(s.text[start:])
	}

	value := literal{text: text, quoted: true}
	if strings.Contains(text, "*") {
		value.match = wildcard(text)
	}

	return value, nil
}

func (s *scanner) regexLiteral() (literal, error) {
	end := strings.IndexByte(s.text[s.pos+1:], '%')
	if end < 0 {
		return literal{}, invalidTerm(s.rest())
	}

	expression, err := compileRegex(s.text[s.pos+1 : s.pos+1+end])
	if err != nil {
		return literal{}, err
	}

	s.pos += end + 2
	s.regexes++

	return literal{match: expression}, nil
}

// checkRegexes reports a pattern with more regular expressions than AWS takes.
func (s *scanner) checkRegexes() error {
	if s.regexes > maxRegexes {
		return &Error{Detail: "Your input has exceeded the maximum of 2 regular expressions per filter pattern."}
	}

	return nil
}

func isValueRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_.*-+", r)
}
