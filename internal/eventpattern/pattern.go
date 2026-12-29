// Package eventpattern matches JSON documents against the patterns that
// EventBridge rules and SNS filter policies are written in.
//
// A pattern has the structure of the documents it matches, with an array of
// acceptable values at each leaf. An element of such an array is a literal
// (string, number, true, false, null) or one of these filters:
//
//	{"prefix": "x"}, {"suffix": {"equals-ignore-case": "y"}},
//	{"equals-ignore-case": "abc"}, {"wildcard": "a*c"}, {"cidr": "10.0.0.0/24"},
//	{"anything-but": ["x", "y"]}, {"anything-but": {"prefix": "x"}},
//	{"numeric": [">", 0, "<", 10]}, {"exists": true}.
//
// The limits on a pattern and the wording of a refusal differ between the two
// services, so each checks the structure of its own patterns.
package eventpattern

import (
	"reflect"
	"slices"
)

// OrOperator is the pattern key whose value lists alternative sets of fields.
const OrOperator = "$or"

// Pattern is a pattern prepared for matching.
type Pattern struct {
	root map[string]any
}

// Compile prepares a decoded pattern for matching. It changes pattern, which
// must not be used afterwards.
func Compile(pattern map[string]any) Pattern {
	compilePattern(pattern)

	return Pattern{root: pattern}
}

// Matches reports whether a decoded document satisfies every key of the
// pattern.
func (p Pattern) Matches(document map[string]any) bool {
	return matchObject([]map[string]any{p.root}, document)
}

// disjunction is a compiled $or.
type disjunction struct {
	branches []map[string]any
	// decides reports that a branch has a nested pattern, so that the branch
	// taken changes which array element can match.
	decides bool
	// probe reports that no branch has an $or under a nested pattern, so that a
	// branch can be tried alone without expanding anything.
	probe bool
}

// compilePattern prepares a pattern for matching in place: it parses wildcards
// and replaces each $or with its disjunction. It reports whether the pattern has
// a nested pattern, and whether one of those holds an $or.
func compilePattern(pattern map[string]any) (nested, nestedOr bool) {
	for name, condition := range pattern {
		if name == OrOperator {
			if branches, ok := OrAlternatives(condition); ok {
				or := compileDisjunction(branches)
				pattern[name] = or
				nested = nested || or.decides
				nestedOr = nestedOr || !or.probe

				continue
			}
		}

		switch condition := condition.(type) {
		case map[string]any:
			_, deeper := compilePattern(condition)
			_, or := condition[OrOperator].(*disjunction)
			nested = true
			nestedOr = nestedOr || or || deeper
		case []any:
			for _, element := range condition {
				if filter, ok := element.(map[string]any); ok {
					compileFilter(filter)
				}
			}
		}
	}

	return nested, nestedOr
}

// compileDisjunction compiles the branches of an $or.
func compileDisjunction(branches []map[string]any) *disjunction {
	or := &disjunction{branches: branches, probe: true}

	for _, branch := range branches {
		nested, nestedOr := compilePattern(branch)
		or.decides = or.decides || nested
		or.probe = or.probe && !nestedOr
	}

	return or
}

// matchObject checks if one object satisfies all the patterns at once.
//
// The fields an $or branch names have to be found in the same array element as
// the fields beside the $or, so an $or is expanded into its branches, much as
// aws/event-ruler compiles one rule for each combination. They differ on a field
// that a branch and a sibling both name: both conditions have to hold here,
// while event-ruler lets one replace the other. Only a nested pattern chooses an
// element, so an $or without one is tested where it stands.
func matchObject(patterns []map[string]any, value any) bool {
	return matchBranches(patterns, 0, value)
}

// matchBranches takes a branch of every $or in patterns[next:] that has nested
// patterns, and matches the fields of the patterns that result.
func matchBranches(patterns []map[string]any, next int, value any) bool {
	for i := next; i < len(patterns); i++ {
		or, ok := patterns[i][OrOperator].(*disjunction)
		if !ok || !or.decides {
			continue
		}

		return slices.ContainsFunc(or.branches, func(branch map[string]any) bool {
			// A branch that cannot match alone cannot match beside others.
			if or.probe && !matchFields([]map[string]any{branch}, value) {
				return false
			}

			return matchBranches(append(patterns, branch), i+1, value)
		})
	}

	return matchFields(patterns, value)
}

// matchFields checks the fields of the patterns, leaving out each $or that has
// nested patterns. A value that is not an object has no fields. The nested
// patterns of a field are matched together, so that one array element has to
// satisfy all of them.
func matchFields(patterns []map[string]any, value any) bool {
	fields, _ := value.(map[string]any)

	var nested map[string][]map[string]any

	for _, pattern := range patterns {
		for name, condition := range pattern {
			switch condition := condition.(type) {
			case *disjunction:
				if !condition.decides && !matchAnyBranch(condition.branches, value) {
					return false
				}
			case map[string]any:
				if nested == nil {
					nested = map[string][]map[string]any{}
				}

				nested[name] = append(nested[name], condition)
			default:
				field, exists := fields[name]
				if !matchLeaf(condition, field, exists) {
					return false
				}
			}
		}
	}

	for name, objects := range nested {
		if !matchNested(objects, fields[name]) {
			return false
		}
	}

	return true
}

// matchAnyBranch checks if the object matches one of the branches of an $or.
func matchAnyBranch(branches []map[string]any, value any) bool {
	return slices.ContainsFunc(branches, func(branch map[string]any) bool {
		return matchFields([]map[string]any{branch}, value)
	})
}

// OrAlternatives returns the patterns an $or lists. It reports false when the
// value is not two or more non-empty objects without a reserved field name, in
// which case $or is an ordinary field name.
func OrAlternatives(condition any) ([]map[string]any, bool) {
	list, ok := condition.([]any)
	if !ok || len(list) < 2 {
		return nil, false
	}

	alternatives := make([]map[string]any, len(list))

	for i, element := range list {
		alternative, ok := element.(map[string]any)
		if !ok || len(alternative) == 0 || hasReservedName(alternative) {
			return nil, false
		}

		alternatives[i] = alternative
	}

	return alternatives, true
}

// isReservedName reports whether a field inside $or cannot be named name,
// because it is an operator or kept for a future one. The list is the one of
// aws/event-ruler.
func isReservedName(name string) bool {
	switch name {
	case "exact", opEqualsIgnoreCase, opPrefix, opSuffix, opAnythingBut, opExists,
		opWildcard, opNumeric, opCIDR, "=", "<", "<=", ">", ">=",
		"regex", "not-wildcard", "not-equals-ignore-case", "date-after",
		"date-on-or-after", "date-before", "date-on-or-before", "in-date-range",
		"ip-address-in-range", "ip-address-not-in-range":
		return true
	}

	return false
}

// hasReservedName reports whether a field of the pattern, at any depth, has a
// reserved name.
func hasReservedName(pattern map[string]any) bool {
	for name, condition := range pattern {
		if isReservedName(name) {
			return true
		}

		if nested, ok := condition.(map[string]any); ok && hasReservedName(nested) {
			return true
		}
	}

	return false
}

// matchLeaf checks if a field value (or its absence) matches a condition that
// is not a nested pattern, an array of pattern elements.
func matchLeaf(condition, value any, exists bool) bool {
	elements, ok := condition.([]any)
	if !ok {
		return false
	}

	leaves := leafValues(value, exists)

	return slices.ContainsFunc(elements, func(element any) bool {
		return matchPatternElement(element, leaves)
	})
}

// matchNested checks if any object that a field holds matches the nested
// patterns. A field without one, such as a missing field or an empty array,
// still satisfies the conditions on the absence of its members.
func matchNested(patterns []map[string]any, value any) bool {
	if elements, ok := value.([]any); ok && len(elements) > 0 {
		return slices.ContainsFunc(elements, func(element any) bool {
			return matchNested(patterns, element)
		})
	}

	return matchObject(patterns, value)
}

// leafValues returns the values that the field of a leaf condition holds: the
// elements of an array, or the value itself. An object is not a leaf.
func leafValues(value any, exists bool) []any {
	if !exists {
		return nil
	}

	switch value := value.(type) {
	case map[string]any:
		return nil
	case []any:
		var leaves []any
		for _, element := range value {
			leaves = append(leaves, leafValues(element, true)...)
		}

		return leaves
	}

	return []any{value}
}

// matchPatternElement matches a single pattern element, a literal value or a
// content filter object, against the values of a field. The field exists when
// it has any.
func matchPatternElement(element any, leaves []any) bool {
	filter, ok := element.(map[string]any)
	if !ok {
		return slices.ContainsFunc(leaves, func(leaf any) bool { return reflect.DeepEqual(element, leaf) })
	}

	if arg, ok := filter[opExists]; ok {
		want, isBool := arg.(bool)

		return isBool && want == (len(leaves) > 0)
	}

	return slices.ContainsFunc(leaves, func(leaf any) bool { return matchContentFilter(filter, leaf) })
}
