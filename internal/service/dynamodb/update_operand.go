package dynamodb

import (
	"errors"
	"fmt"
	"strings"
)

const funcIfNotExists = "if_not_exists"

// operandKind distinguishes the forms an update expression operand takes.
type operandKind int

const (
	operandPath  operandKind = iota // a document path such as "#m.a[0]"
	operandValue                    // an expression attribute value such as ":v"
	operandFunc                     // if_not_exists(...) or list_append(...)
)

// updateOperand is one operand of a SET value: a document path, an expression
// attribute value placeholder, or a function call over further operands.
type updateOperand struct {
	kind operandKind
	path []pathSegment // operandPath
	name string        // placeholder for operandValue, function name for operandFunc
	args []updateOperand
}

// setValue is the right-hand side of a SET action: one operand, or
// "left op right" where op is "+" or "-".
type setValue struct {
	left  updateOperand
	op    string
	right updateOperand
}

// updateAction is one comma-separated action of a clause. Expression attribute
// names are already resolved in its paths, per path segment.
type updateAction struct {
	path        []pathSegment
	set         setValue // SET
	placeholder string   // ADD and DELETE value placeholder
}

// parseUpdateActions parses the body of clause into its actions, resolving
// expression attribute names in every document path. The clause syntax has
// already been checked by parseUpdateClauses.
func parseUpdateActions(clause updateClause, exprNames map[string]string) ([]*updateAction, error) {
	p := &actionParser{
		expr:   clause.body,
		tokens: lexUpdateExpression(clause.body),
		names:  exprNames,
	}

	var actions []*updateAction

	for {
		action, err := p.parseAction(clause.action)
		if err != nil {
			return nil, err
		}

		actions = append(actions, action)

		if p.pos >= len(p.tokens) {
			return actions, nil
		}

		if p.tokens[p.pos].text != tokenComma {
			return nil, p.syntaxError(p.tokens[p.pos])
		}

		p.pos++
	}
}

// actionParser turns the tokens of one clause body into updateActions.
type actionParser struct {
	expr   string
	tokens []exprToken
	pos    int
	names  map[string]string
}

func (p *actionParser) syntaxError(t exprToken) error {
	return newValidationException(fmt.Sprintf("%sSyntax error; token: %q, near: %q", updateExpressionPrefix, t.text, p.expr))
}

// next consumes and returns the next token, or a syntax error at the end of
// the body.
func (p *actionParser) next() (exprToken, error) {
	if p.pos >= len(p.tokens) {
		return exprToken{}, newValidationException(fmt.Sprintf(
			"%sSyntax error; token: %q, near: %q", updateExpressionPrefix, tokenEOF, p.expr))
	}

	t := p.tokens[p.pos]
	p.pos++

	return t, nil
}

func (p *actionParser) peekIs(text string) bool {
	return p.pos < len(p.tokens) && p.tokens[p.pos].text == text
}

func (p *actionParser) parseAction(action string) (*updateAction, error) {
	path, err := p.parsePath()
	if err != nil {
		return nil, err
	}

	switch action {
	case updateActionSet:
		if _, err := p.next(); err != nil { // the "=" checked by parseUpdateClauses
			return nil, err
		}

		value, err := p.parseSetValue()
		if err != nil {
			return nil, err
		}

		return &updateAction{path: path, set: value}, nil
	case updateActionAdd, updateActionDel:
		t, err := p.next()
		if err != nil {
			return nil, err
		}

		return &updateAction{path: path, placeholder: t.text}, nil
	default:
		return &updateAction{path: path}, nil
	}
}

// parsePath consumes one document path.
func (p *actionParser) parsePath() ([]pathSegment, error) {
	t, err := p.next()
	if err != nil {
		return nil, err
	}

	return p.pathOf(t)
}

func (p *actionParser) pathOf(t exprToken) ([]pathSegment, error) {
	path, err := parseDocumentPath(t.text, p.names, updateExpressionPrefix)
	if errors.Is(err, errMalformedDocumentPath) {
		return nil, p.syntaxError(t)
	}

	return path, err
}

func (p *actionParser) parseSetValue() (setValue, error) {
	left, err := p.parseOperand()
	if err != nil {
		return setValue{}, err
	}

	if !p.peekIs(tokenPlus) && !p.peekIs(tokenMinus) {
		return setValue{left: left}, nil
	}

	op := p.tokens[p.pos].text
	p.pos++

	right, err := p.parseOperand()
	if err != nil {
		return setValue{}, err
	}

	return setValue{left: left, op: op, right: right}, nil
}

// parseOperand consumes a path, a value placeholder or a function call.
func (p *actionParser) parseOperand() (updateOperand, error) {
	t, err := p.next()
	if err != nil {
		return updateOperand{}, err
	}

	if p.peekIs(tokenOpenParen) {
		p.pos++

		return p.parseFunction(t)
	}

	if strings.HasPrefix(t.text, ":") {
		return updateOperand{kind: operandValue, name: t.text}, nil
	}

	path, err := p.pathOf(t)
	if err != nil {
		return updateOperand{}, err
	}

	return updateOperand{kind: operandPath, path: path}, nil
}

// parseFunction consumes the arguments of function name, after its "(".
func (p *actionParser) parseFunction(name exprToken) (updateOperand, error) {
	fn := updateOperand{kind: operandFunc, name: name.text}

	for {
		arg, err := p.parseOperand()
		if err != nil {
			return updateOperand{}, err
		}

		fn.args = append(fn.args, arg)

		if p.peekIs(tokenComma) {
			p.pos++

			continue
		}

		break
	}

	if !p.peekIs(tokenCloseP) {
		if p.pos >= len(p.tokens) {
			_, err := p.next()

			return updateOperand{}, err
		}

		return updateOperand{}, p.syntaxError(p.tokens[p.pos])
	}

	p.pos++

	return fn, validateFunction(fn)
}

// validateFunction checks the name and the operands of a function call.
func validateFunction(fn updateOperand) error {
	switch fn.name {
	case funcIfNotExists, funcListAppend:
	default:
		return newValidationException(fmt.Sprintf("%sInvalid function name; function: %s", updateExpressionPrefix, fn.name))
	}

	if len(fn.args) != 2 {
		return newValidationException(fmt.Sprintf(
			"%sIncorrect number of operands for operator or function; operator or function: %s, number of operands: %d",
			updateExpressionPrefix, fn.name, len(fn.args)))
	}

	if fn.name == funcIfNotExists && fn.args[0].kind != operandPath {
		return newValidationException(fmt.Sprintf(
			"%sOperator or function requires a document path; operator or function: %s", updateExpressionPrefix, fn.name))
	}

	return nil
}
