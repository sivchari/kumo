package dynamodb

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// projection is a parsed ProjectionExpression: the document paths to keep.
// The zero value keeps every attribute.
type projection struct {
	active bool
	paths  [][]pathSegment
}

// parseProjectionExpression parses and validates a ProjectionExpression,
// returning a ValidationException for an undefined expression attribute name
// or for document paths that overlap. An empty expression yields a projection
// that keeps every attribute.
func parseProjectionExpression(expression string, exprNames map[string]string) (projection, error) {
	if strings.TrimSpace(expression) == "" {
		return projection{}, nil
	}

	paths, err := parsePathList(expression, exprNames)
	if err != nil {
		return projection{}, err
	}

	for i, one := range paths {
		for _, two := range paths[i+1:] {
			if pathsOverlap(one, two) {
				return projection{}, newValidationException(fmt.Sprintf(
					projectionExpressionPrefix+"Two document paths overlap with each other; "+
						"must remove or rewrite one of these paths; path one: %s, path two: %s",
					formatDocumentPath(one), formatDocumentPath(two)))
			}
		}
	}

	return projection{active: true, paths: paths}, nil
}

// parsePathList parses the comma separated document paths of a projection. A
// syntax error is reported before an undefined expression attribute name.
func parsePathList(expression string, exprNames map[string]string) ([][]pathSegment, error) {
	var (
		paths     [][]pathSegment
		undefined error
	)

	tokens := lexExpression(expression)
	syntaxError := func(at int) error {
		return newValidationException(projectionExpressionPrefix + syntaxErrorMessage(expression, tokens, at))
	}

	for i := 0; ; i += 2 {
		if i >= len(tokens) || !tokens[i].word {
			return nil, syntaxError(i)
		}

		path, err := parseDocumentPath(tokens[i].text, exprNames, projectionExpressionPrefix)
		if errors.Is(err, errMalformedDocumentPath) {
			return nil, syntaxError(i)
		}

		if undefined == nil {
			undefined = err
		}

		paths = append(paths, path)

		switch {
		case i+1 == len(tokens):
			return paths, undefined
		case tokens[i+1].text != tokenComma:
			return nil, syntaxError(i + 1)
		}
	}
}

// projectAll applies the projection to every item.
func (p projection) projectAll(items []Item) []Item {
	if !p.active {
		return items
	}

	projected := make([]Item, len(items))
	for i, item := range items {
		projected[i] = p.project(item)
	}

	return projected
}

// project returns the parts of item selected by the projection. Paths that do
// not exist in the item are skipped, as DynamoDB does.
func (p projection) project(item Item) Item {
	if !p.active || item == nil {
		return item
	}

	root := &projectionNode{}

	for _, path := range p.paths {
		if path[0].index >= 0 {
			continue
		}

		value, ok := item[path[0].name]
		if !ok || !pathExists(&value, path[1:]) {
			continue
		}

		root.child(path[0]).add(&value, path[1:])
	}

	projected := make(Item, len(root.fields))
	for name, node := range root.fields {
		projected[name] = node.build()
	}

	return projected
}

// projectionNode collects the parts of one attribute selected by a
// projection, so that "m.a, m.b" and "l[0], l[2]" merge into one value.
type projectionNode struct {
	whole  *AttributeValue
	fields map[string]*projectionNode
	elems  map[int]*projectionNode
}

func (n *projectionNode) child(seg pathSegment) *projectionNode {
	if seg.index >= 0 {
		if n.elems == nil {
			n.elems = make(map[int]*projectionNode)
		}

		if n.elems[seg.index] == nil {
			n.elems[seg.index] = &projectionNode{}
		}

		return n.elems[seg.index]
	}

	if n.fields == nil {
		n.fields = make(map[string]*projectionNode)
	}

	if n.fields[seg.name] == nil {
		n.fields[seg.name] = &projectionNode{}
	}

	return n.fields[seg.name]
}

// add records the part of value that path selects; the caller checks the
// path exists.
func (n *projectionNode) add(value *AttributeValue, path []pathSegment) {
	for _, seg := range path {
		if seg.index >= 0 {
			value = value.L[seg.index]
		} else {
			value = value.M[seg.name]
		}

		n = n.child(seg)
	}

	n.whole = value
}

func pathExists(value *AttributeValue, path []pathSegment) bool {
	for _, seg := range path {
		switch {
		case seg.index >= 0 && seg.index < len(value.L):
			value = value.L[seg.index]
		case seg.index < 0 && value.M != nil:
			value = value.M[seg.name]
		default:
			return false
		}

		if value == nil {
			return false
		}
	}

	return true
}

func (n *projectionNode) build() AttributeValue {
	if n.whole != nil {
		return *n.whole
	}

	if n.elems != nil {
		list := make([]*AttributeValue, 0, len(n.elems))

		for _, i := range slices.Sorted(maps.Keys(n.elems)) {
			v := n.elems[i].build()
			list = append(list, &v)
		}

		return AttributeValue{L: list}
	}

	m := make(map[string]*AttributeValue, len(n.fields))

	for name, child := range n.fields {
		v := child.build()
		m[name] = &v
	}

	return AttributeValue{M: m}
}
