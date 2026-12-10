package dynamodb

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

const (
	projectionExpressionPrefix = "Invalid ProjectionExpression: "

	msgInvalidDocumentPath = "The document path provided in the update expression is invalid for update"
)

// errMalformedDocumentPath marks a document path that cannot be parsed.
var errMalformedDocumentPath = errors.New("dynamodb: malformed document path")

// pathSegment is one step of a document path: a map key, or a list index when
// index >= 0.
type pathSegment struct {
	name  string
	index int
}

// parseDocumentPath splits a document path such as "#m.a[1].b" into segments,
// resolving expression attribute names per segment so that a name containing a
// dot stays a single segment. It returns errMalformedDocumentPath for an
// unparseable path and a ValidationException, prefixed with errPrefix, for a
// "#name" placeholder missing from exprNames.
func parseDocumentPath(token string, exprNames map[string]string, errPrefix string) ([]pathSegment, error) {
	if token == "" {
		return nil, errMalformedDocumentPath
	}

	var path []pathSegment

	for _, part := range strings.Split(token, ".") {
		name, rest, bracket := strings.Cut(part, "[")
		name = strings.TrimSpace(name)

		if bracket && rest == "" {
			return nil, errMalformedDocumentPath
		}

		if strings.HasPrefix(name, "#") {
			resolved, ok := exprNames[name]
			if !ok {
				return nil, newValidationException(
					errPrefix + "An expression attribute name used in the document path is not defined; attribute name: " + name)
			}

			name = resolved
		}

		if name == "" {
			return nil, errMalformedDocumentPath
		}

		path = append(path, pathSegment{name: name, index: -1})

		for rest != "" {
			idx, after, ok := strings.Cut(rest, "]")
			if !ok {
				return nil, errMalformedDocumentPath
			}

			n, err := strconv.Atoi(strings.TrimSpace(idx))
			if err != nil || n < 0 {
				return nil, errMalformedDocumentPath
			}

			path = append(path, pathSegment{index: n})
			rest = strings.TrimPrefix(strings.TrimSpace(after), "[")
		}
	}

	return path, nil
}

// pathsOverlap reports whether one path is equal to, or a prefix of, the other.
func pathsOverlap(a, b []pathSegment) bool {
	n := min(len(a), len(b))

	return slices.Equal(a[:n], b[:n])
}

// formatDocumentPath renders a path as DynamoDB reports it in validation
// messages, e.g. "[a, [0], b]".
func formatDocumentPath(path []pathSegment) string {
	parts := make([]string, len(path))

	for i, seg := range path {
		if seg.index >= 0 {
			parts[i] = "[" + strconv.Itoa(seg.index) + "]"
		} else {
			parts[i] = seg.name
		}
	}

	return "[" + strings.Join(parts, ", ") + "]"
}

// getPath returns the value at path, and whether it exists.
func getPath(item Item, path []pathSegment) (AttributeValue, bool) {
	if len(path) == 0 || path[0].index >= 0 {
		return AttributeValue{}, false
	}

	val, ok := item[path[0].name]
	if !ok {
		return AttributeValue{}, false
	}

	return getIn(&val, path[1:])
}

func getIn(root *AttributeValue, path []pathSegment) (AttributeValue, bool) {
	val := *root

	for _, seg := range path {
		var next *AttributeValue

		if seg.index >= 0 {
			if seg.index < len(val.L) {
				next = val.L[seg.index]
			}
		} else {
			next = val.M[seg.name]
		}

		if next == nil {
			return AttributeValue{}, false
		}

		val = *next
	}

	return val, true
}

// setPath stores val at path. The top-level attribute is written in place on
// item, while the nested maps and lists along the path are copied, so
// containers shared with other values are never modified.
//
// It returns a ValidationException when a parent along the path is missing or
// is not a map (for a name segment) or a list (for an index segment). An index
// at or past the end of a list appends to the list.
func setPath(item Item, path []pathSegment, val *AttributeValue) error {
	if len(path) == 0 || path[0].index >= 0 {
		return newValidationException(msgInvalidDocumentPath)
	}

	if len(path) == 1 {
		item[path[0].name] = *val

		return nil
	}

	parent, ok := item[path[0].name]
	if !ok {
		return newValidationException(msgInvalidDocumentPath)
	}

	updated, err := setIn(&parent, path[1:], val)
	if err != nil {
		return err
	}

	item[path[0].name] = updated

	return nil
}

func setIn(parent *AttributeValue, path []pathSegment, val *AttributeValue) (AttributeValue, error) {
	cur := *parent
	seg, rest := path[0], path[1:]

	if seg.index >= 0 {
		if cur.L == nil {
			return AttributeValue{}, newValidationException(msgInvalidDocumentPath)
		}

		list := make([]*AttributeValue, len(cur.L), len(cur.L)+1)
		copy(list, cur.L)

		switch {
		case len(rest) == 0 && seg.index >= len(list):
			list = append(list, val)
		case len(rest) == 0:
			list[seg.index] = val
		case seg.index >= len(list) || list[seg.index] == nil:
			return AttributeValue{}, newValidationException(msgInvalidDocumentPath)
		default:
			child, err := setIn(list[seg.index], rest, val)
			if err != nil {
				return AttributeValue{}, err
			}

			list[seg.index] = &child
		}

		cur.L = list

		return cur, nil
	}

	if cur.M == nil {
		return AttributeValue{}, newValidationException(msgInvalidDocumentPath)
	}

	fields := make(map[string]*AttributeValue, len(cur.M)+1)
	for k, v := range cur.M {
		fields[k] = v
	}

	if len(rest) == 0 {
		fields[seg.name] = val
	} else {
		existing := fields[seg.name]
		if existing == nil {
			return AttributeValue{}, newValidationException(msgInvalidDocumentPath)
		}

		child, err := setIn(existing, rest, val)
		if err != nil {
			return AttributeValue{}, err
		}

		fields[seg.name] = &child
	}

	cur.M = fields

	return cur, nil
}

// removePath deletes the value at path. A path that does not exist is a no-op,
// and removing a list element shifts the later elements down. Nested
// containers along the path are copied, as in setPath.
func removePath(item Item, path []pathSegment) {
	if len(path) == 0 || path[0].index >= 0 {
		return
	}

	if len(path) == 1 {
		delete(item, path[0].name)

		return
	}

	parent, ok := item[path[0].name]
	if !ok {
		return
	}

	if updated, changed := removeIn(&parent, path[1:]); changed {
		item[path[0].name] = updated
	}
}

func removeIn(parent *AttributeValue, path []pathSegment) (AttributeValue, bool) {
	cur := *parent
	seg, rest := path[0], path[1:]

	if seg.index >= 0 {
		if seg.index >= len(cur.L) || cur.L[seg.index] == nil {
			return cur, false
		}

		list := make([]*AttributeValue, 0, len(cur.L))
		list = append(list, cur.L...)

		if len(rest) == 0 {
			cur.L = slices.Delete(list, seg.index, seg.index+1)

			return cur, true
		}

		child, changed := removeIn(list[seg.index], rest)
		if !changed {
			return cur, false
		}

		list[seg.index] = &child
		cur.L = list

		return cur, true
	}

	existing := cur.M[seg.name]
	if existing == nil {
		return cur, false
	}

	fields := make(map[string]*AttributeValue, len(cur.M))
	for k, v := range cur.M {
		fields[k] = v
	}

	if len(rest) == 0 {
		delete(fields, seg.name)
	} else {
		child, changed := removeIn(existing, rest)
		if !changed {
			return cur, false
		}

		fields[seg.name] = &child
	}

	cur.M = fields

	return cur, true
}
