package dynamodb

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
)

const (
	keywordAnd     = "AND"
	keywordOr      = "OR"
	keywordNot     = "NOT"
	keywordBetween = "BETWEEN"
	keywordIn      = "IN"

	funcAttributeExists    = "attribute_exists"
	funcAttributeNotExists = "attribute_not_exists"
	funcAttributeType      = "attribute_type"
	funcBeginsWith         = "begins_with"
	funcContains           = "contains"
	funcSize               = "size"

	// maxInOperands is DynamoDB's limit on the number of operands in an IN list.
	maxInOperands = 100
)

// expressionError is the fault of an expression, without the name of the
// request parameter that holds it.
type expressionError string

func (e expressionError) Error() string { return string(e) }

// conditionClause is a parsed condition.
type conditionClause struct {
	matches func(item Item) bool
	// equals holds, by name, the value a top-level attribute must have for
	// matches to be true: the "=" comparisons that are not under OR or NOT.
	equals map[string]*AttributeValue
}

// equality returns the attribute that "a = b" fixes to a value, if any.
func equality(a, b conditionOperand) map[string]*AttributeValue {
	if a.value != nil {
		a, b = b, a
	}

	if !a.isPath() || len(a.path) != 1 || b.value == nil {
		return nil
	}

	return map[string]*AttributeValue{a.path[0].name: b.value}
}

// conditionOperand is an operand of a condition: a value placeholder, a
// document path, or the size of one.
type conditionOperand struct {
	value *AttributeValue
	path  []pathSegment
	size  bool
}

// resolve returns the operand's value for item. It reports false for the size
// of an attribute the item does not have, which no comparison matches.
func (o conditionOperand) resolve(item Item) (AttributeValue, bool) {
	if o.value != nil {
		return *o.value, true
	}

	av, found := getPath(item, o.path)
	if !o.size {
		return av, true
	}

	if !found {
		return AttributeValue{}, false
	}

	n := strconv.Itoa(attributeSize(av))

	return AttributeValue{N: &n}, true
}

func (o conditionOperand) isPath() bool {
	return o.value == nil && !o.size
}

// compareOperands reports whether the two operands of item satisfy op.
func compareOperands(item Item, a, b conditionOperand, op string) bool {
	x, okA := a.resolve(item)
	y, okB := b.resolve(item)

	return okA && okB && compareAttributeValues(x, y, op)
}

// conditionParser is a recursive-descent parser of condition, filter and key
// condition expressions.
type conditionParser struct {
	expr   string
	tokens []exprToken
	pos    int
	names  map[string]string
	values map[string]AttributeValue
	// refused is the first fault of an expression whose syntax is valid.
	// DynamoDB reports a syntax error before it, so parsing continues.
	refused error
}

// parseCondition parses the whole of cond.Expression.
func parseCondition(cond ConditionInput) (conditionClause, error) {
	p := &conditionParser{
		expr: cond.Expression, tokens: lexExpression(cond.Expression),
		names: cond.ExprNames, values: cond.ExprValues,
	}

	clause, err := p.parseOr()
	if err != nil {
		return conditionClause{}, err
	}

	if p.pos < len(p.tokens) {
		return conditionClause{}, p.syntaxError()
	}

	return clause, p.refused
}

func (p *conditionParser) syntaxError() error {
	return expressionError(syntaxErrorMessage(p.expr, p.tokens, p.pos))
}

// refusef records a fault of an expression that parses; the first one wins.
func (p *conditionParser) refusef(format string, args ...any) {
	if p.refused == nil {
		p.refused = expressionError(fmt.Sprintf(format, args...))
	}
}

// accept consumes the next token if it is the delimiter text.
func (p *conditionParser) accept(text string) bool {
	if p.pos >= len(p.tokens) || p.tokens[p.pos].text != text {
		return false
	}

	p.pos++

	return true
}

// acceptKeyword consumes the next token if it spells keyword in any case.
func (p *conditionParser) acceptKeyword(keyword string) bool {
	if p.pos >= len(p.tokens) || asciiUpper(p.tokens[p.pos].text) != keyword {
		return false
	}

	p.pos++

	return true
}

func (p *conditionParser) expect(text string) error {
	if !p.accept(text) {
		return p.syntaxError()
	}

	return nil
}

func (p *conditionParser) parseOr() (conditionClause, error) {
	clause, err := p.parseAnd()

	for err == nil && p.acceptKeyword(keywordOr) {
		var right conditionClause

		right, err = p.parseAnd()
		a, b := clause.matches, right.matches
		clause = conditionClause{matches: func(item Item) bool { return a(item) || b(item) }}
	}

	return clause, err
}

func (p *conditionParser) parseAnd() (conditionClause, error) {
	clause, err := p.parseNot()

	for err == nil && p.acceptKeyword(keywordAnd) {
		var right conditionClause

		right, err = p.parseNot()
		a, b := clause.matches, right.matches
		equals := map[string]*AttributeValue{}
		maps.Copy(equals, clause.equals)
		maps.Copy(equals, right.equals)
		clause = conditionClause{matches: func(item Item) bool { return a(item) && b(item) }, equals: equals}
	}

	return clause, err
}

func (p *conditionParser) parseNot() (conditionClause, error) {
	if !p.acceptKeyword(keywordNot) {
		return p.parsePrimary()
	}

	inner, err := p.parseNot()
	matches := inner.matches

	return conditionClause{matches: func(item Item) bool { return !matches(item) }}, err
}

// parsePrimary parses a parenthesized condition, a function that is a
// condition of its own, or a comparison.
func (p *conditionParser) parsePrimary() (conditionClause, error) {
	if p.accept(tokenOpenParen) {
		inner, err := p.parseOr()
		if err != nil {
			return conditionClause{}, err
		}

		return inner, p.expect(tokenCloseP)
	}

	if p.pos+1 < len(p.tokens) && p.tokens[p.pos].word && p.tokens[p.pos+1].text == tokenOpenParen &&
		p.tokens[p.pos].text != funcSize {
		name := p.tokens[p.pos].text
		p.pos += 2

		return p.parseFunction(name)
	}

	return p.parseComparison()
}

// parseFunction parses the operands of the function name, after its "(".
func (p *conditionParser) parseFunction(name string) (conditionClause, error) {
	never := conditionClause{matches: func(Item) bool { return false }}

	args, err := p.parseOperandList()
	if err != nil {
		return never, err
	}

	arity := 2

	switch name {
	case funcAttributeExists, funcAttributeNotExists:
		arity = 1
	case funcAttributeType, funcBeginsWith, funcContains:
	default:
		p.refusef("Invalid function name; function: %s", name)

		return never, nil
	}

	if !p.checkOperands(name, args, arity) {
		return never, nil
	}

	p.checkOperandType(name, args)

	return conditionClause{matches: functionMatcher(name, args)}, nil
}

// checkOperandType refuses a second operand whose type is known from the
// request and is not one the function takes.
func (p *conditionParser) checkOperandType(name string, args []conditionOperand) {
	var accepted func(AttributeValue) bool

	switch name {
	case funcAttributeType:
		accepted = func(av AttributeValue) bool { return av.S != nil }
	case funcBeginsWith:
		accepted = func(av AttributeValue) bool { return av.S != nil || av.B != nil }
	default:
		return
	}

	// The type of an attribute is known only for an item; a size is a number.
	var value AttributeValue

	switch operand := args[1]; {
	case operand.size:
		value = AttributeValue{N: new("0")}
	case operand.value != nil:
		value = *operand.value
	default:
		return
	}

	if !accepted(value) {
		p.refusef("Incorrect operand type for operator or function; operator or function: %s, operand type: %s",
			name, attributeTypeDescriptor(&value))
	}
}

// checkOperands refuses a function call that does not have arity operands, the
// first of them a document path.
func (p *conditionParser) checkOperands(name string, args []conditionOperand, arity int) bool {
	if len(args) != arity {
		p.refusef("Incorrect number of operands for operator or function; operator or function: %s, number of operands: %d",
			name, len(args))

		return false
	}

	if !args[0].isPath() {
		p.refusef("Operator or function requires a document path; operator or function: %s", name)

		return false
	}

	return true
}

// functionMatcher returns the condition of a checked function call.
func functionMatcher(name string, args []conditionOperand) func(Item) bool {
	switch name {
	case funcAttributeExists:
		return func(item Item) bool {
			_, found := getPath(item, args[0].path)

			return found
		}
	case funcAttributeNotExists:
		return func(item Item) bool {
			_, found := getPath(item, args[0].path)

			return !found
		}
	}

	return func(item Item) bool {
		av, found := getPath(item, args[0].path)
		operand, ok := args[1].resolve(item)

		if !found || !ok {
			return false
		}

		switch name {
		case funcAttributeType:
			return operand.S != nil && matchesAttributeType(av, *operand.S)
		case funcBeginsWith:
			return beginsWith(&av, &operand)
		default:
			return evalContains(av, operand)
		}
	}
}

// beginsWith reports whether the string or binary av starts with prefix, which
// must be of the same type.
func beginsWith(av, prefix *AttributeValue) bool {
	if av.B != nil && prefix.B != nil {
		return bytes.HasPrefix(av.B, prefix.B)
	}

	return av.S != nil && prefix.S != nil && strings.HasPrefix(*av.S, *prefix.S)
}

// parseComparison parses "operand op operand", "operand BETWEEN low AND high"
// or "operand IN (operand, ...)".
func (p *conditionParser) parseComparison() (conditionClause, error) {
	left, err := p.parseOperand()
	if err != nil {
		return conditionClause{}, err
	}

	switch {
	case p.acceptKeyword(keywordBetween):
		return p.parseBetween(left)
	case p.acceptKeyword(keywordIn):
		return p.parseIn(left)
	}

	if p.pos >= len(p.tokens) || !isComparator(p.tokens[p.pos].text) {
		return conditionClause{}, p.syntaxError()
	}

	op := p.tokens[p.pos].text
	p.pos++

	right, err := p.parseOperand()
	if err != nil {
		return conditionClause{}, err
	}

	p.checkSizeOperand(left, right)
	p.checkSizeOperand(right, left)

	clause := conditionClause{matches: func(item Item) bool { return compareOperands(item, left, right, op) }}
	if op == "=" {
		clause.equals = equality(left, right)
	}

	return clause, nil
}

// checkSizeOperand refuses a size compared with a value that is not a number.
func (p *conditionParser) checkSizeOperand(size, other conditionOperand) {
	if size.size && other.value != nil && other.value.N == nil {
		p.refusef("size() comparison requires numeric operand")
	}
}

func (p *conditionParser) parseBetween(operand conditionOperand) (conditionClause, error) {
	low, err := p.parseOperand()
	if err != nil {
		return conditionClause{}, err
	}

	if !p.acceptKeyword(keywordAnd) {
		return conditionClause{}, p.syntaxError()
	}

	high, err := p.parseOperand()
	if err != nil {
		return conditionClause{}, err
	}

	return conditionClause{matches: func(item Item) bool {
		return compareOperands(item, operand, low, ">=") && compareOperands(item, operand, high, "<=")
	}}, nil
}

func (p *conditionParser) parseIn(operand conditionOperand) (conditionClause, error) {
	if err := p.expect(tokenOpenParen); err != nil {
		return conditionClause{}, err
	}

	list, err := p.parseOperandList()
	if err != nil {
		return conditionClause{}, err
	}

	if len(list) > maxInOperands {
		p.refusef("IN accepts at most %d operands, got %d", maxInOperands, len(list))
	}

	return conditionClause{matches: func(item Item) bool {
		for _, one := range list {
			if compareOperands(item, operand, one, "=") {
				return true
			}
		}

		return false
	}}, nil
}

// parseOperandList parses the operands of a list, after its "(".
func (p *conditionParser) parseOperandList() ([]conditionOperand, error) {
	var operands []conditionOperand

	for {
		operand, err := p.parseOperand()
		if err != nil {
			return nil, err
		}

		operands = append(operands, operand)

		if !p.accept(tokenComma) {
			return operands, p.expect(tokenCloseP)
		}
	}
}

// parseOperand parses a value placeholder, a document path or size(path).
func (p *conditionParser) parseOperand() (conditionOperand, error) {
	if p.pos >= len(p.tokens) || !p.tokens[p.pos].word || isOperatorKeyword(p.tokens[p.pos].text) {
		return conditionOperand{}, p.syntaxError()
	}

	text := p.tokens[p.pos].text
	p.pos++

	if p.accept(tokenOpenParen) {
		return p.parseOperandCall(text)
	}

	if strings.HasPrefix(text, ":") {
		value, defined := p.values[text]
		if !defined {
			p.refusef("An expression attribute value used in expression is not defined; attribute value: %s", text)
		}

		return conditionOperand{value: &value}, nil
	}

	path, err := parseDocumentPath(text, p.names, "")
	if errors.Is(err, errMalformedDocumentPath) {
		p.pos--

		return conditionOperand{}, p.syntaxError()
	}

	if err != nil {
		p.refusef("%s", err)
	}

	return conditionOperand{path: path}, nil
}

// parseOperandCall parses a function used as an operand, after its "(". Only
// size is one.
func (p *conditionParser) parseOperandCall(name string) (conditionOperand, error) {
	args, err := p.parseOperandList()
	if err != nil {
		return conditionOperand{}, err
	}

	switch name {
	case funcSize:
		if p.checkOperands(name, args, 1) {
			return conditionOperand{path: args[0].path, size: true}, nil
		}
	case funcAttributeExists, funcAttributeNotExists, funcAttributeType, funcBeginsWith, funcContains:
		p.refusef("The function is not allowed to be used this way in an expression; function: %s", name)
	default:
		p.refusef("Invalid function name; function: %s", name)
	}

	return conditionOperand{}, nil
}

func isOperatorKeyword(word string) bool {
	switch asciiUpper(word) {
	case keywordAnd, keywordOr, keywordNot, keywordBetween, keywordIn:
		return true
	default:
		return false
	}
}

func isComparator(text string) bool {
	switch text {
	case "=", "<>", "<", "<=", ">", ">=":
		return true
	default:
		return false
	}
}

// lexExpression splits a condition or projection expression into words and the
// delimiters "(", ")", ",", "=", "<", ">", "<=", ">=" and "<>".
func lexExpression(expr string) []exprToken {
	var tokens []exprToken

	for i := 0; i < len(expr); {
		start := i

		switch {
		case isExpressionSpace(expr[i]):
			i++

			continue
		case isConditionDelimiter(expr[i]):
			i += delimiterLength(expr[i:])
			tokens = append(tokens, exprToken{text: expr[start:i], start: start, end: i})
		default:
			i = pathWordEnd(expr, i)
			tokens = append(tokens, exprToken{text: expr[start:i], start: start, end: i, word: true})
		}
	}

	return tokens
}

func isConditionDelimiter(b byte) bool {
	switch b {
	case '(', ')', ',', '=', '<', '>':
		return true
	default:
		return false
	}
}

func delimiterLength(s string) int {
	if strings.HasPrefix(s, "<=") || strings.HasPrefix(s, ">=") || strings.HasPrefix(s, "<>") {
		return 2
	}

	return 1
}

// pathWordEnd returns the end of the word that starts at i. Spaces next to "."
// or a list index belong to the document path they are in.
func pathWordEnd(expr string, i int) int {
	for i < len(expr) && !isConditionDelimiter(expr[i]) {
		if !isExpressionSpace(expr[i]) {
			i++

			continue
		}

		next := i
		for next < len(expr) && isExpressionSpace(expr[next]) {
			next++
		}

		joined := strings.IndexByte(".[", expr[i-1]) >= 0 ||
			(next < len(expr) && strings.IndexByte(".[]", expr[next]) >= 0)
		if !joined {
			break
		}

		i = next
	}

	return i
}

// syntaxErrorMessage describes the syntax error at tokens[i], quoting the text
// from the token before it to the token after it. i == len(tokens) is the end
// of the expression.
func syntaxErrorMessage(expr string, tokens []exprToken, i int) string {
	token, near := tokenEOF, ""

	switch {
	case i < len(tokens):
		from, to := max(i-1, 0), min(i+1, len(tokens)-1)
		token, near = tokens[i].text, expr[tokens[from].start:tokens[to].end]
	case len(tokens) > 0:
		near = tokens[len(tokens)-1].text
	}

	return fmt.Sprintf("Syntax error; token: %q, near: %q", token, near)
}
