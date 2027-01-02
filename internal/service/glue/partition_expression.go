package glue

import (
	"cmp"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// maxExpressionLength is the longest Expression of GetPartitions.
const maxExpressionLength = 2048

// hiveDefaultPartition is the value Hive writes a partition of a null under.
const hiveDefaultPartition = "__HIVE_DEFAULT_PARTITION__"

// truth is the result of a condition. SQL has a third one, for a comparison with
// what is no value of the type, which NOT leaves as it is.
type truth int8

const (
	isFalse truth = iota - 1
	isUnknown
	isTrue
)

// truthOf returns b as a truth.
func truthOf(b bool) truth {
	if b {
		return isTrue
	}

	return isFalse
}

// condition reports what a part of an expression says of a partition.
type condition func(values []string) truth

// partitionMatcher returns what reports whether a partition with those values of
// keys matches expression, or every partition when it is blank.
//
// The grammar is the part of SQL the API reference names: comparisons, IN,
// BETWEEN, LIKE and IS NULL of a partition key with literals, joined by AND, OR,
// NOT and parentheses. A literal is read as a value of the key's type. Anything
// else is refused, so that no expression selects by a rule it does not say.
func partitionMatcher(expression string, keys []Column) (func([]string) bool, error) {
	if utf8.RuneCountInString(expression) > maxExpressionLength {
		return nil, invalidInput("Expression is longer than %d characters", maxExpressionLength)
	}

	if strings.TrimSpace(expression) == "" {
		return func([]string) bool { return true }, nil
	}

	tokens, ok := tokenize(expression)
	if !ok {
		return nil, invalidInput("Cannot read Expression %q", expression)
	}

	p := &expressionParser{tokens: tokens, keys: keys}

	match, err := p.disjunction()
	if err != nil {
		return nil, err
	}

	if p.next < len(p.tokens) {
		return nil, invalidInput("Unexpected %q in Expression", p.tokens[p.next].text)
	}

	return func(values []string) bool { return match(values) == isTrue }, nil
}

// tokenKind says what a token is.
type tokenKind int

// The kinds are in the order of the groups of tokenPattern.
const (
	tokenWord   tokenKind = iota + 1 // a keyword or a column
	tokenQuoted                      // a column in backquotes or double quotes
	tokenString
	tokenNumber
	tokenSymbol
)

type token struct {
	kind tokenKind
	text string
}

// tokenPattern matches the next token of an expression.
var tokenPattern = regexp.MustCompile(`^\s*(?:` +
	`([\p{L}_][\p{L}\p{N}_]*)|` +
	"(`[^`]+`|\"[^\"]+\")|" +
	`('(?:[^']|'')*')|` +
	`([+-]?(?:\d+(?:\.\d*)?|\.\d+))|` +
	`(<>|!=|<=|>=|[=<>(),]))`)

// tokenize splits an expression, and reports false where it holds what is no
// token.
func tokenize(expression string) ([]token, bool) {
	var tokens []token

	for rest := strings.TrimRightFunc(expression, unicode.IsSpace); rest != ""; {
		match := tokenPattern.FindStringSubmatch(rest)
		if match == nil {
			return nil, false
		}

		rest = rest[len(match[0]):]
		kind := tokenKind(slices.IndexFunc(match[1:], func(group string) bool { return group != "" }) + 1)
		text := match[kind]

		switch kind {
		case tokenQuoted:
			text = text[1 : len(text)-1]
		case tokenString:
			text = strings.ReplaceAll(text[1:len(text)-1], "''", "'")
		case tokenWord, tokenNumber, tokenSymbol:
		}

		tokens = append(tokens, token{kind: kind, text: text})
	}

	return tokens, true
}

// expressionParser reads an expression by recursive descent. The length limit of
// an expression bounds the depth.
type expressionParser struct {
	tokens []token
	next   int
	keys   []Column
}

// take consumes the next token if it is that symbol or, in any case, that
// keyword.
func (p *expressionParser) take(word string) bool {
	if p.next < len(p.tokens) {
		t := p.tokens[p.next]
		if (t.kind == tokenWord || t.kind == tokenSymbol) && strings.EqualFold(t.text, word) {
			p.next++

			return true
		}
	}

	return false
}

// operand consumes the next token if it names a column or is a literal.
func (p *expressionParser) operand() (token, error) {
	if p.next >= len(p.tokens) {
		return token{}, invalidInput("Expression ends too early")
	}

	t := p.tokens[p.next]
	if t.kind == tokenSymbol {
		return token{}, invalidInput("Unexpected %q in Expression", t.text)
	}

	p.next++

	return t, nil
}

func (p *expressionParser) disjunction() (condition, error) {
	return p.joined("OR", p.conjunction, either)
}

func (p *expressionParser) conjunction() (condition, error) {
	return p.joined("AND", p.negation, both)
}

func either(a, b truth) truth { return max(a, b) }

func both(a, b truth) truth { return min(a, b) }

// joined reads conditions of part with word between them.
func (p *expressionParser) joined(word string, part func() (condition, error), combine func(a, b truth) truth) (condition, error) {
	first, err := part()
	if err != nil {
		return nil, err
	}

	parts := []condition{first}

	for p.take(word) {
		following, err := part()
		if err != nil {
			return nil, err
		}

		parts = append(parts, following)
	}

	return func(values []string) truth {
		result := parts[0](values)
		for _, following := range parts[1:] {
			result = combine(result, following(values))
		}

		return result
	}, nil
}

func (p *expressionParser) negation() (condition, error) {
	if p.take("NOT") {
		negated, err := p.negation()
		if err != nil {
			return nil, err
		}

		return negate(negated), nil
	}

	if !p.take("(") {
		return p.predicate()
	}

	inner, err := p.disjunction()
	if err != nil {
		return nil, err
	}

	if !p.take(")") {
		return nil, invalidInput("Expression lacks a closing parenthesis")
	}

	return inner, nil
}

func negate(c condition) condition {
	return func(values []string) truth { return -c(values) }
}

// comparisons are the operators that compare two values, by what they accept of
// the order of the two.
var comparisons = map[string]func(order int) bool{
	"=":  func(o int) bool { return o == 0 },
	"<>": func(o int) bool { return o != 0 },
	"!=": func(o int) bool { return o != 0 },
	"<":  func(o int) bool { return o < 0 },
	"<=": func(o int) bool { return o <= 0 },
	">":  func(o int) bool { return o > 0 },
	">=": func(o int) bool { return o >= 0 },
}

// mirrored are the operators that change when their operands change places.
var mirrored = map[string]string{"<": ">", "<=": ">=", ">": "<", ">=": "<="}

// comparisonOperator consumes the next token if it compares two values.
func (p *expressionParser) comparisonOperator() (string, bool) {
	if p.next < len(p.tokens) {
		if text := p.tokens[p.next].text; comparisons[text] != nil && p.take(text) {
			return text, true
		}
	}

	return "", false
}

// partitionColumn is a partition key that an expression names.
type partitionColumn struct {
	Column

	position int
}

// value returns the value a partition has of the key, and false when it has
// none, as after the keys of its table changed.
func (c partitionColumn) value(values []string) (string, bool) {
	if c.position >= len(values) {
		return "", false
	}

	return values[c.position], true
}

// column returns the partition key an operand names.
func (p *expressionParser) column(operand token) (partitionColumn, error) {
	if operand.kind != tokenWord && operand.kind != tokenQuoted {
		return partitionColumn{}, invalidInput("%q is not a column", operand.text)
	}

	position := slices.IndexFunc(p.keys, func(c Column) bool { return strings.EqualFold(c.Name, operand.text) })
	if position < 0 {
		return partitionColumn{}, invalidInput("%s is not a partition key of the table", operand.text)
	}

	return partitionColumn{Column: p.keys[position], position: position}, nil
}

func (p *expressionParser) predicate() (condition, error) {
	left, err := p.operand()
	if err != nil {
		return nil, err
	}

	if operator, ok := p.comparisonOperator(); ok {
		return p.comparison(left, operator)
	}

	column, err := p.column(left)
	if err != nil {
		return nil, err
	}

	if p.take("IS") {
		return p.isNull(column)
	}

	negated := p.take("NOT")

	match, err := p.setPredicate(column)
	if err != nil || !negated {
		return match, err
	}

	return negate(match), nil
}

// isNull reads what follows IS.
func (p *expressionParser) isNull(column partitionColumn) (condition, error) {
	negated := p.take("NOT")

	if !p.take("NULL") {
		return nil, invalidInput("IS takes NULL or NOT NULL")
	}

	null := func(values []string) truth {
		value, ok := column.value(values)

		return truthOf(!ok || value == hiveDefaultPartition)
	}

	if negated {
		return negate(null), nil
	}

	return null, nil
}

// comparison reads the right operand of a comparison. One side is a column and
// the other a literal.
func (p *expressionParser) comparison(left token, operator string) (condition, error) {
	right, err := p.operand()
	if err != nil {
		return nil, err
	}

	if left.kind == tokenString || left.kind == tokenNumber {
		left, right = right, left
		operator = cmp.Or(mirrored[operator], operator)
	}

	column, err := p.column(left)
	if err != nil {
		return nil, err
	}

	return compareWith(column, operator, right)
}

// compareWith returns the comparison of a column with a literal.
func compareWith(column partitionColumn, operator string, literal token) (condition, error) {
	if literal.kind != tokenString && literal.kind != tokenNumber {
		return nil, invalidInput("%q is not a value to compare %s with", literal.text, column.Name)
	}

	orderBy, err := valueOrder(column.Column)
	if err != nil {
		return nil, err
	}

	order, ok := orderBy(literal.text)
	if !ok {
		return nil, invalidInput("%q is no value of %s, whose type is %s", literal.text, column.Name, column.Type)
	}

	accepts := comparisons[operator]

	return func(values []string) truth {
		if value, ok := column.value(values); ok {
			if o, ok := order(value); ok {
				return truthOf(accepts(o))
			}
		}

		return isUnknown
	}, nil
}

// setPredicate reads IN, BETWEEN or LIKE of a column.
func (p *expressionParser) setPredicate(column partitionColumn) (condition, error) {
	switch {
	case p.take("IN"):
		return p.in(column)
	case p.take("BETWEEN"):
		return p.between(column)
	case p.take("LIKE"):
		return p.like(column)
	default:
		return nil, invalidInput("Expression lacks an operator after %s", column.Name)
	}
}

// bound reads a literal and returns the comparison of the column with it.
func (p *expressionParser) bound(column partitionColumn, operator string) (condition, error) {
	literal, err := p.operand()
	if err != nil {
		return nil, err
	}

	return compareWith(column, operator, literal)
}

func (p *expressionParser) in(column partitionColumn) (condition, error) {
	if !p.take("(") {
		return nil, invalidInput("IN takes a list in parentheses")
	}

	list, err := p.joined(",", func() (condition, error) { return p.bound(column, "=") }, either)
	if err != nil {
		return nil, err
	}

	if !p.take(")") {
		return nil, invalidInput("IN takes a list in parentheses")
	}

	return list, nil
}

func (p *expressionParser) between(column partitionColumn) (condition, error) {
	low, err := p.bound(column, ">=")
	if err != nil {
		return nil, err
	}

	if !p.take("AND") {
		return nil, invalidInput("BETWEEN takes two values joined by AND")
	}

	high, err := p.bound(column, "<=")
	if err != nil {
		return nil, err
	}

	return func(values []string) truth { return both(low(values), high(values)) }, nil
}

// like reads the pattern of a LIKE, which is matched against the text of a value
// whatever its type.
func (p *expressionParser) like(column partitionColumn) (condition, error) {
	literal, err := p.operand()
	if err != nil {
		return nil, err
	}

	if literal.kind != tokenString {
		return nil, invalidInput("LIKE takes a string")
	}

	// A key of a type that cannot be compared cannot be matched either.
	if _, err := valueOrder(column.Column); err != nil {
		return nil, err
	}

	matches, err := regexp.Compile(likePattern(literal.text))
	if err != nil {
		return nil, invalidInput("Invalid LIKE pattern %q", literal.text)
	}

	return func(values []string) truth {
		value, ok := column.value(values)
		if !ok {
			return isUnknown
		}

		return truthOf(matches.MatchString(value))
	}, nil
}

// likePattern returns the regular expression of a LIKE pattern: "%" stands for
// any characters, "_" for one, and a backslash takes the one after it as it is.
func likePattern(like string) string {
	var pattern strings.Builder

	escaped := false

	for _, r := range like {
		switch {
		case !escaped && r == '\\':
			escaped = true

			continue
		case !escaped && r == '%':
			pattern.WriteString(".*")
		case !escaped && r == '_':
			pattern.WriteString(".")
		default:
			pattern.WriteString(regexp.QuoteMeta(string(r)))
		}

		escaped = false
	}

	return `(?s)^` + pattern.String() + `$`
}

// orderFunc returns how values of a type order against a literal, and false when
// the literal is no value of the type. The function it returns reports false for
// such a value in turn.
type orderFunc func(literal string) (order func(value string) (int, bool), ok bool)

// orderedAs returns the orderFunc of a type that read reads and compare orders.
func orderedAs[T any](read func(string) (T, bool), compare func(a, b T) int) orderFunc {
	return func(literal string) (func(string) (int, bool), bool) {
		want, ok := read(literal)

		return func(value string) (int, bool) {
			got, ok := read(value)
			if !ok {
				return 0, false
			}

			return compare(got, want), true
		}, ok
	}
}

// valueOrder returns how values of the key's type order. The types are those the
// API reference lists for an Expression.
func valueOrder(key Column) (orderFunc, error) {
	kind, _, _ := strings.Cut(strings.ToLower(key.Type), "(")

	switch strings.TrimSpace(kind) {
	case hiveString:
		return orderedAs(func(s string) (string, bool) { return s, true }, strings.Compare), nil
	case hiveInt, "bigint", icebergLong, "tinyint", "smallint":
		return orderedAs(readInteger, cmp.Compare[int64]), nil
	case hiveDecimal:
		return orderedAs(readDecimal, (*big.Rat).Cmp), nil
	case hiveDate:
		return orderedAs(timeReader(time.DateOnly), time.Time.Compare), nil
	case hiveTimestamp:
		return orderedAs(timeReader(time.DateTime, "2006-01-02T15:04:05", time.DateOnly), time.Time.Compare), nil
	default:
		return nil, invalidInput("Partition key %s of type %s cannot be used in an Expression", key.Name, key.Type)
	}
}

func readInteger(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)

	return n, err == nil
}

// decimalPattern is a number without an exponent, which could stand for one too
// large to hold.
var decimalPattern = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)$`)

func readDecimal(s string) (*big.Rat, bool) {
	if !decimalPattern.MatchString(s) {
		return nil, false
	}

	return new(big.Rat).SetString(s)
}

// timeReader returns what reads a time written in one of the layouts. A fraction
// of a second is accepted after the seconds.
func timeReader(layouts ...string) func(string) (time.Time, bool) {
	return func(s string) (time.Time, bool) {
		for _, layout := range layouts {
			if t, err := time.Parse(layout, s); err == nil {
				return t, true
			}
		}

		return time.Time{}, false
	}
}
