package dynamodb

import (
	"fmt"
	"net/http"
	"slices"
)

// requireValidReturnValues writes the validation error and returns false when
// ReturnValues is not a value that the operation takes.
func requireValidReturnValues(w http.ResponseWriter, value string, allowed ...string) bool {
	switch {
	case value == "" || value == ReturnValuesNone || slices.Contains(allowed, value):
		return true
	case value == ReturnValuesAllOld || value == ReturnValuesAllNew ||
		value == ReturnValuesUpdatedOld || value == ReturnValuesUpdatedNew:
		// UpdateItem takes every value of the enum, so this is PutItem or
		// DeleteItem.
		writeDynamoDBError(w, errCodeValidation, "ReturnValues can only be ALL_OLD or NONE", http.StatusBadRequest)
	default:
		writeDynamoDBError(w, errCodeValidation, fmt.Sprintf(
			"1 validation error detected: Value '%s' at 'returnValues' failed to satisfy constraint: "+
				"Member must satisfy enum value set: [ALL_NEW, UPDATED_OLD, ALL_OLD, NONE, UPDATED_NEW]", value),
			http.StatusBadRequest)
	}

	return false
}

// updateResult returns the Attributes of an UpdateItem per ReturnValues.
// oldItem is nil for an item that the update created, and updateExpr is one
// that was applied to it.
func (m *MemoryStorage) updateResult(returnValues string, oldItem, newItem Item, updateExpr string, exprNames map[string]string) Item {
	switch returnValues {
	case ReturnValuesAllOld:
		return oldItem
	case ReturnValuesAllNew:
		return m.copyItem(newItem)
	case ReturnValuesUpdatedOld:
		return projection{active: true, paths: updatedPaths(updateExpr, exprNames, nil, nil)}.project(oldItem)
	case ReturnValuesUpdatedNew:
		return projection{active: true, paths: updatedPaths(updateExpr, exprNames, oldItem, newItem)}.
			project(m.copyItem(newItem))
	default:
		return nil
	}
}

// updatedPaths returns the document paths that an applied update expression
// names. Given the item before and after, a list element that SET appended is
// named by the position it landed at rather than by the index past the end
// that the expression gave.
func updatedPaths(updateExpr string, exprNames map[string]string, before, after Item) [][]pathSegment {
	if updateExpr == "" {
		return nil
	}

	// The expression was applied, so it parses.
	clauses, _ := parseUpdateClauses(updateExpr)

	var paths [][]pathSegment

	appended := map[string]int{}

	for _, clause := range clauses {
		actions, _ := parseUpdateActions(clause, exprNames)

		for _, action := range actions {
			path := action.path
			if after != nil && clause.action == updateActionSet {
				path = appendedPath(path, before, after, appended)
			}

			paths = append(paths, path)
		}
	}

	return paths
}

// appendedPath returns path with a last index past the end of the list before
// the update replaced by the position of the element in the list after it.
// appended counts the elements already placed in each list.
func appendedPath(path []pathSegment, before, after Item, appended map[string]int) []pathSegment {
	last := len(path) - 1
	if path[last].index < 0 {
		return path
	}

	old, _ := getPath(before, path[:last])
	if path[last].index < len(old.L) {
		return path
	}

	list, _ := getPath(after, path[:last])
	name := formatDocumentPath(path[:last])
	appended[name]++

	placed := slices.Clone(path)
	placed[last].index = len(list.L) - appended[name]

	return placed
}
