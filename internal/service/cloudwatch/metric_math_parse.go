package cloudwatch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxExpressionLength is the longest expression AWS accepts.
const maxExpressionLength = 2048

// expression is a node of a parsed metric math expression: a numberExpr,
// stringExpr, nameExpr, arrayExpr, binaryExpr or callExpr.
type expression any

type (
	numberExpr float64
	stringExpr string
	// nameExpr is a query Id, or a keyword argument such as REPEAT.
	nameExpr   string
	arrayExpr  []expression
	binaryExpr struct {
		op   string
		x, y expression
	}
	callExpr struct {
		function string
		args     []expression
	}
)

// precedence orders the infix operators, ^ aside.
var precedence = map[string]int{
	"OR": 1, "||": 1,
	"AND": 2, "&&": 2,
	"==": 3, "!=": 3, "<": 3, "<=": 3, ">": 3, ">=": 3,
	"+": 4, "-": 4,
	"*": 5, "/": 5,
}

type token struct {
	kind  rune // 'n' number, 's' string, 'i' identifier, 'o' operator
	value string
}

var (
	numberToken     = regexp.MustCompile(`^(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?`)
	identifierToken = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*`)
	stringToken     = regexp.MustCompile(`^("[^"]*"|'[^']*')`)
	operatorToken   = regexp.MustCompile(`^(==|!=|<=|>=|&&|\|\||[-+*/^<>()\[\],])`)
)

// scanToken returns the token that s begins with and its length in bytes.
func scanToken(s string) (token, int, error) {
	for _, kind := range []struct {
		kind    rune
		pattern *regexp.Regexp
	}{{'n', numberToken}, {'i', identifierToken}, {'s', stringToken}, {'o', operatorToken}} {
		match := kind.pattern.FindString(s)

		switch {
		case match == "":
			continue
		case kind.kind == 's':
			return token{kind.kind, match[1 : len(match)-1]}, len(match), nil
		default:
			return token{kind.kind, match}, len(match), nil
		}
	}

	first, _ := utf8.DecodeRuneInString(s)

	return token{}, 0, fmt.Errorf("unexpected character %q", first)
}

type parser struct {
	tokens []token
}

// parseExpression parses a metric math expression.
func parseExpression(s string) (expression, error) {
	if len(s) > maxExpressionLength {
		return nil, fmt.Errorf("an expression can have at most %d characters", maxExpressionLength)
	}

	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(s)), "SELECT ") {
		return nil, fmt.Errorf("a Metrics Insights query is not supported")
	}

	var p parser

	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		t, n, err := scanToken(s)
		if err != nil {
			return nil, err
		}

		p.tokens = append(p.tokens, t)
		s = s[n:]
	}

	e, err := p.infix(1)
	if err != nil {
		return nil, err
	}

	if len(p.tokens) > 0 {
		return nil, fmt.Errorf("unexpected %q", p.tokens[0].value)
	}

	return e, nil
}

// accept consumes the next token if it is the operator op.
func (p *parser) accept(op string) bool {
	if len(p.tokens) == 0 || p.tokens[0].kind != 'o' || p.tokens[0].value != op {
		return false
	}

	p.tokens = p.tokens[1:]

	return true
}

// infix parses operators of at least the given precedence.
func (p *parser) infix(minimum int) (expression, error) {
	x, err := p.prefix()
	if err != nil {
		return nil, err
	}

	for len(p.tokens) > 0 && p.tokens[0].kind != 's' {
		op := p.tokens[0].value
		if precedence[op] < minimum {
			break
		}

		p.tokens = p.tokens[1:]

		y, err := p.infix(precedence[op] + 1)
		if err != nil {
			return nil, err
		}

		x = binaryExpr{op: op, x: x, y: y}
	}

	return x, nil
}

// prefix parses negation, which binds less tightly than ^, and powers.
func (p *parser) prefix() (expression, error) {
	if p.accept("-") {
		x, err := p.prefix()
		if err != nil {
			return nil, err
		}

		return binaryExpr{op: "*", x: numberExpr(-1), y: x}, nil
	}

	x, err := p.primary()
	if err != nil || !p.accept("^") {
		return x, err
	}

	y, err := p.prefix()
	if err != nil {
		return nil, err
	}

	return binaryExpr{op: "^", x: x, y: y}, nil
}

func (p *parser) primary() (expression, error) {
	switch {
	case p.accept("("):
		x, err := p.infix(1)
		if err == nil && !p.accept(")") {
			err = fmt.Errorf("missing )")
		}

		return x, err
	case p.accept("["):
		items, err := p.list("]")

		return arrayExpr(items), err
	case len(p.tokens) == 0:
		return nil, fmt.Errorf("the expression ends too early")
	}

	t := p.tokens[0]
	p.tokens = p.tokens[1:]

	switch t.kind {
	case 'n':
		v, err := strconv.ParseFloat(t.value, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid number %q", t.value)
		}

		return numberExpr(v), nil
	case 's':
		return stringExpr(t.value), nil
	case 'i':
		if !p.accept("(") {
			return nameExpr(t.value), nil
		}

		args, err := p.list(")")

		return callExpr{function: t.value, args: args}, err
	default:
		return nil, fmt.Errorf("unexpected %q", t.value)
	}
}

// list parses comma-separated expressions up to and including the closing
// operator.
func (p *parser) list(closing string) ([]expression, error) {
	items := []expression{}
	if p.accept(closing) {
		return items, nil
	}

	for {
		item, err := p.infix(1)
		if err != nil {
			return nil, err
		}

		items = append(items, item)

		switch {
		case p.accept(closing):
			return items, nil
		case !p.accept(","):
			return nil, fmt.Errorf("missing %s", closing)
		}
	}
}
