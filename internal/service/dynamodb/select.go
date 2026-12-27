package dynamodb

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// The values of the Select of a Query or a Scan.
const (
	selectAllAttributes = "ALL_ATTRIBUTES"
	selectAllProjected  = "ALL_PROJECTED_ATTRIBUTES"
	selectSpecific      = "SPECIFIC_ATTRIBUTES"
	selectCount         = "COUNT"
)

const projectionTypeAll = "ALL"

// readSelection is what a Query or a Scan says about what it reads and returns.
type readSelection struct {
	selected   string
	index      string
	expression string
	attributes []string
	consistent bool
	// filtered lists the attributes its filter reads.
	filtered []string
}

// querySelection returns the selection of req, whose legacy parameters have
// been converted.
func querySelection(req *QueryRequest) *readSelection {
	return &readSelection{
		selected: req.Select, index: req.IndexName, expression: req.ProjectionExpression,
		attributes: req.AttributesToGet, consistent: req.ConsistentRead,
		filtered: readAttributes(req.FilterExpression, req.ExpressionAttributeNames),
	}
}

// scanSelection is querySelection for a Scan.
func scanSelection(req *ScanRequest) *readSelection {
	return &readSelection{
		selected: req.Select, index: req.IndexName, expression: req.ProjectionExpression,
		attributes: req.AttributesToGet, consistent: req.ConsistentRead,
		filtered: readAttributes(req.FilterExpression, req.ExpressionAttributeNames),
	}
}

// refuseSelect refuses a Select that does not go with the other parameters of
// its request.
func refuseSelect(sel *readSelection) error {
	refuse := func(format string, args ...any) error {
		return newValidationException(validationErrorPrefix + fmt.Sprintf(format, args...))
	}
	// What the refusal of a list of attributes calls each Select.
	chosen := map[string]string{
		selectAllAttributes: selectAllAttributes,
		selectAllProjected:  selectAllProjected,
		selectCount:         "only the Count",
	}[sel.selected]

	switch {
	case sel.selected == "":
		return nil
	case sel.selected == selectSpecific:
		if sel.expression == "" && sel.attributes == nil {
			return refuse("Must specify the AttributesToGet or ProjectionExpression when choosing to get %s", selectSpecific)
		}
	case chosen == "":
		return refuse("Value '%s' at 'select' failed to satisfy constraint: Member must satisfy enum value set: [%s]",
			sel.selected, strings.Join([]string{selectSpecific, selectCount, selectAllAttributes, selectAllProjected}, ", "))
	case sel.expression != "":
		return refuse("Cannot specify the ProjectionExpression when choosing to get %s", chosen)
	case sel.attributes != nil:
		return refuse("Cannot specify the AttributesToGet when choosing to get %s", chosen)
	case sel.selected == selectAllProjected && sel.index == "":
		return refuse("%s can be used only when Querying using an IndexName", selectAllProjected)
	}

	return nil
}

// heldAttributes returns the attributes that index holds of the items of a
// table with the given keys.
func (index *secondaryIndex) heldAttributes(tableKeys []KeySchemaElement) []string {
	held := slices.Clone(index.projection.NonKeyAttributes)
	for _, key := range slices.Concat(tableKeys, index.keySchema) {
		held = append(held, key.AttributeName)
	}

	slices.Sort(held)

	return slices.Compact(held)
}

// outside returns the attributes that p keeps and held does not list.
func (p projection) outside(held []string) []string {
	var missing []string

	for _, path := range p.paths {
		if name := path[0].name; !slices.Contains(held, name) {
			missing = append(missing, name)
		}
	}

	slices.Sort(missing)

	return slices.Compact(missing)
}

// indexProjection returns what a read of the secondary index in sel keeps of
// each item: the requested attributes, or without a request those the index
// holds. A local index reads what it does not hold from the table; a global one
// refuses to, in a filter too, and refuses a consistent read.
func indexProjection(table *Table, sel *readSelection, requested projection) (projection, error) {
	indexes := secondaryIndexes(table)

	at := slices.IndexFunc(indexes, func(index secondaryIndex) bool { return index.name == sel.index })
	if at < 0 {
		return requested, newValidationException("The table does not have the specified index: " + sel.index)
	}

	index := &indexes[at]
	if index.global && sel.consistent {
		return requested, newValidationException("Consistent reads are not supported on global secondary indexes")
	}

	if kind := index.projection.ProjectionType; kind == "" || kind == projectionTypeAll {
		return requested, nil
	}

	held := index.heldAttributes(table.KeySchema)
	unheld := slices.DeleteFunc(slices.Clone(sel.filtered), func(name string) bool { return slices.Contains(held, name) })

	switch {
	case index.global && len(unheld) > 0:
		return requested, newValidationException(fmt.Sprintf(invalidParametersPrefix+
			"Secondary index %s does not project one or more filter attributes: [%s]",
			sel.index, strings.Join(unheld, ", ")))
	case index.global && sel.selected == selectAllAttributes:
		return requested, newValidationException(fmt.Sprintf(invalidParametersPrefix+
			"Select type %s is not supported for global secondary index %s because its projection type is not ALL",
			selectAllAttributes, sel.index))
	case index.global && len(requested.outside(held)) > 0:
		return requested, newValidationException(fmt.Sprintf(invalidParametersPrefix+
			"Global secondary index %s does not project [%s]", sel.index, strings.Join(requested.outside(held), ", ")))
	case requested.active || sel.selected == selectAllAttributes:
		return requested, nil
	default:
		return selectAttributes(projection{}, held), nil
	}
}

// readProjectionOrWriteError returns what a Query or a Scan keeps of the items
// it finds, writing the ValidationException and returning false when sel cannot
// be served.
func (s *Service) readProjectionOrWriteError(
	ctx context.Context, w http.ResponseWriter, tableName string, sel *readSelection, requested projection,
) (projection, bool) {
	proj := selectAttributes(requested, sel.attributes)
	err := refuseSelect(sel)

	if err == nil && sel.index != "" {
		// The read itself reports a table that cannot be found.
		if table, tableErr := s.storage.DescribeTable(ctx, tableName); tableErr == nil {
			proj, err = indexProjection(table, sel, proj)
		}
	}

	if err != nil {
		writeDynamoDBError(w, errCodeValidation, err.Error(), http.StatusBadRequest)

		return projection{}, false
	}

	return proj, true
}

// answeredItems returns the Items of the answer to a Query or a Scan that found
// items. It is nil, which the answer leaves out, only when selected is COUNT.
func answeredItems(selected string, proj projection, items []Item) []Item {
	if selected == selectCount {
		return nil
	}

	return append([]Item{}, proj.projectAll(items)...)
}
