package sesv2

import (
	"fmt"
	"strings"
)

// This file reads the Handlebars syntax of SES templates into a tree.

const (
	placeholderOpen  = "{{"
	placeholderClose = "}}"
	rawOpen          = "{{{"
	rawClose         = "}}}"
)

type nodeKind int

const (
	nodeText nodeKind = iota
	nodeValue
	nodeIf
	nodeEach
	nodeInline
	nodePartial
	nodeElse
	nodeEnd
)

// blockNames are the names that close the block of each kind that has one.
var blockNames = map[nodeKind]string{nodeIf: "if", nodeEach: "each", nodeInline: "inline"}

// templateNode is one piece of a template.
type templateNode struct {
	kind nodeKind
	// text is the literal text, the path of a value, condition or list, the
	// name of a partial, or the name of the block that an end closes.
	text string
	// body and inverse are what a block holds before and after its else.
	body, inverse []templateNode
}

// templatePart is a parsed subject, text or HTML body. Its inline partials are
// its own.
type templatePart struct {
	nodes    []templateNode
	partials map[string][]templateNode
}

// parseTemplate reads one part of a template.
func parseTemplate(source string) (*templatePart, error) {
	tokens, err := scanTemplate(source)
	if err != nil {
		return nil, err
	}

	trimStandalone(tokens)

	p := &templateParser{tokens: tokens, partials: map[string][]templateNode{}}

	nodes, _, err := p.block("")
	if err != nil {
		return nil, err
	}

	return &templatePart{nodes: nodes, partials: p.partials}, nil
}

// scanTemplate splits source into literal text and tags, in order.
func scanTemplate(source string) ([]templateNode, error) {
	var (
		tokens []templateNode
		text   strings.Builder
	)

	flush := func() {
		if text.Len() > 0 {
			tokens = append(tokens, templateNode{kind: nodeText, text: text.String()})
			text.Reset()
		}
	}

	for {
		start := strings.Index(source, placeholderOpen)
		if start < 0 {
			text.WriteString(source)
			flush()

			return tokens, nil
		}

		prefix, escaped := unescapePrefix(source[:start])
		text.WriteString(prefix)

		source = source[start:]

		if escaped {
			text.WriteString(placeholderOpen)

			source = source[len(placeholderOpen):]

			continue
		}

		tag, rest, err := scanTag(source)
		if err != nil {
			return nil, err
		}

		flush()

		tokens, source = append(tokens, tag), rest
	}
}

// unescapePrefix applies the Handlebars escape to the text before a "{{": \{{
// is a literal "{{", and \\{{ a single backslash before a tag.
func unescapePrefix(prefix string) (string, bool) {
	switch {
	case strings.HasSuffix(prefix, `\\`):
		return prefix[:len(prefix)-1], false
	case strings.HasSuffix(prefix, `\`):
		return prefix[:len(prefix)-1], true
	}

	return prefix, false
}

// scanTag reads the tag that source starts with and returns what follows it.
func scanTag(source string) (templateNode, string, error) {
	opening, closing := placeholderOpen, placeholderClose
	if strings.HasPrefix(source, rawOpen) {
		opening, closing = rawOpen, rawClose
	}

	expression, rest, found := strings.Cut(source[len(opening):], closing)
	if !found {
		return templateNode{}, "", fmt.Errorf("unclosed template placeholder")
	}

	expression = strings.TrimSpace(expression)

	// Nothing is escaped, so "{{{name}}}" is the same value as "{{name}}".
	if opening == rawOpen {
		return templateNode{kind: nodeValue, text: expression}, rest, nil
	}

	tag, err := classifyTag(expression)

	return tag, rest, err
}

// classifyTag returns what the expression between "{{" and "}}" stands for. An
// expression of no known form is a value, whose path is then checked.
func classifyTag(expression string) (templateNode, error) {
	if expression == "else" {
		return templateNode{kind: nodeElse}, nil
	}

	if name, ok := strings.CutPrefix(expression, "/"); ok {
		return templateNode{kind: nodeEnd, text: strings.TrimSpace(name)}, nil
	}

	if name, ok := strings.CutPrefix(expression, ">"); ok {
		return templateNode{kind: nodePartial, text: strings.TrimSpace(name)}, nil
	}

	if definition, ok := strings.CutPrefix(expression, "#*"); ok {
		return inlineTag(definition)
	}

	keyword, path, _ := strings.Cut(expression, " ")

	switch keyword {
	case "#if":
		return templateNode{kind: nodeIf, text: strings.TrimSpace(path)}, nil
	case "#each":
		return templateNode{kind: nodeEach, text: strings.TrimSpace(path)}, nil
	}

	return templateNode{kind: nodeValue, text: expression}, nil
}

// inlineTag reads the definition of an inline partial, as in inline "name".
func inlineTag(definition string) (templateNode, error) {
	name, ok := strings.CutPrefix(strings.TrimSpace(definition), "inline ")
	name = strings.TrimSpace(name)

	if !ok || len(name) < 2 || !strings.ContainsRune(`"'`, rune(name[0])) || name[len(name)-1] != name[0] {
		return templateNode{}, fmt.Errorf("unsupported template expression %q", "#*"+definition)
	}

	return templateNode{kind: nodeInline, text: name[1 : len(name)-1]}, nil
}

// trimStandalone removes the lines that hold nothing but a block tag, as
// Handlebars does.
func trimStandalone(tokens []templateNode) {
	alone := make([]bool, len(tokens))

	for i := range tokens {
		isBlockTag := tokens[i].kind != nodeText && tokens[i].kind != nodeValue && tokens[i].kind != nodePartial
		alone[i] = isBlockTag && blankBefore(tokens, i) && blankAfter(tokens, i)
	}

	for i := range tokens {
		if tokens[i].kind != nodeText {
			continue
		}

		text := tokens[i].text
		start, end := 0, len(text)

		if i > 0 && alone[i-1] {
			_, after, _ := strings.Cut(text, "\n")
			start = len(text) - len(after)
		}

		if i+1 < len(tokens) && alone[i+1] {
			end = strings.LastIndex(text, "\n") + 1
		}

		tokens[i].text = text[start:max(start, end)]
	}
}

// blankBefore reports whether only spaces are before tokens[i] on its line.
func blankBefore(tokens []templateNode, i int) bool {
	if i == 0 {
		return true
	}

	previous := tokens[i-1]
	newline := strings.LastIndex(previous.text, "\n")

	return previous.kind == nodeText && strings.TrimLeft(previous.text[newline+1:], " \t") == "" && (newline >= 0 || i == 1)
}

// blankAfter reports whether only spaces are after tokens[i] on its line.
func blankAfter(tokens []templateNode, i int) bool {
	if i == len(tokens)-1 {
		return true
	}

	next := tokens[i+1]
	line, _, found := strings.Cut(next.text, "\n")

	return next.kind == nodeText && strings.TrimLeft(line, " \t\r") == "" && (found || i+1 == len(tokens)-1)
}

// templateParser builds the tree of the tokens of one part.
type templateParser struct {
	tokens   []templateNode
	partials map[string][]templateNode
}

// block returns the nodes up to the end of the block name, or of the source if
// name is empty, split at its else.
func (p *templateParser) block(name string) (body, inverse []templateNode, err error) {
	target := &body

	for len(p.tokens) > 0 {
		node := p.tokens[0]
		p.tokens = p.tokens[1:]

		switch {
		case node.kind == nodeEnd && node.text == name:
			return body, inverse, nil
		case node.kind == nodeEnd:
			return nil, nil, fmt.Errorf("unexpected {{/%s}} in the template", node.text)
		case node.kind == nodeElse && (name == "if" || name == "each") && target == &body:
			target = &inverse
		case node.kind == nodeElse:
			return nil, nil, fmt.Errorf("unexpected {{else}} in the template")
		default:
			if err := p.add(target, node); err != nil {
				return nil, nil, err
			}
		}
	}

	if name != "" {
		return nil, nil, fmt.Errorf("{{#%s}} is not closed in the template", name)
	}

	return body, inverse, nil
}

// add appends node to target, reading the rest of the block that it opens.
func (p *templateParser) add(target *[]templateNode, node templateNode) error {
	if node.kind == nodeValue || node.kind == nodeIf || node.kind == nodeEach {
		if _, err := splitTemplatePath(node.text); err != nil {
			return err
		}
	}

	if name, opens := blockNames[node.kind]; opens {
		body, inverse, err := p.block(name)
		if err != nil {
			return err
		}

		node.body, node.inverse = body, inverse
	}

	if node.kind == nodeInline {
		p.partials[node.text] = node.body

		return nil
	}

	*target = append(*target, node)

	return nil
}
