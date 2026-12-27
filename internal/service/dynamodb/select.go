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

// The projection types of an index that hold less or more than the rest.
const (
	projectionTypeAll      = "ALL"
	projectionTypeKeysOnly = "KEYS_ONLY"
)

// readSelection is what a Query or a Scan says about what it reads and returns.
type readSelection struct {
	selected   string
	index      string
	expression string
	attributes []string
	consistent bool
	// filtered lists the attributes the filter of a Query reads. A Scan leaves
	// it empty: its filter may name what the index does not hold.
	filtered []string
	// fetches is set by indexProjection when the read returns what the index
	// does not hold, which a local index takes from the table items.
	fetches bool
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
	}
}

// projectsAll reports whether an index with this projection holds every
// attribute.
func (p Projection) projectsAll() bool {
	return p.ProjectionType == "" || p.ProjectionType == projectionTypeAll
}

// indexEntries returns items as the index with the given name holds them, which
// is what the filter of a Scan sees unless the Scan fetches the table items. The
// elements of items are replaced, not changed.
func indexEntries(table *Table, name string, items []Item) []Item {
	indexes := secondaryIndexes(table)

	at := slices.IndexFunc(indexes, func(index secondaryIndex) bool { return index.name == name })
	if at < 0 || indexes[at].projection.projectsAll() {
		return items
	}

	held := indexes[at].heldAttributes(table.KeySchema)

	for i, item := range items {
		entry := make(Item, len(held))

		for _, attribute := range held {
			if value, ok := item[attribute]; ok {
				entry[attribute] = value
			}
		}

		items[i] = entry
	}

	return items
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
// refuses to, in the filter of a Query too, and refuses a consistent read.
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

	if index.projection.projectsAll() {
		return requested, nil
	}

	held := index.heldAttributes(table.KeySchema)
	if err := refuseUnheld(index, sel, requested, held); err != nil {
		return requested, err
	}

	sel.fetches = sel.selected == selectAllAttributes || len(requested.outside(held)) > 0

	if requested.active || sel.selected == selectAllAttributes {
		return requested, nil
	}

	return selectAttributes(projection{}, held), nil
}

// refuseUnheld refuses a read that asks index for what it cannot give. held
// lists the attributes it has.
func refuseUnheld(index *secondaryIndex, sel *readSelection, requested projection, held []string) error {
	refuse := func(format string, args ...any) error {
		return newValidationException(invalidParametersPrefix + fmt.Sprintf(format, args...))
	}
	unheld := slices.DeleteFunc(slices.Clone(sel.filtered), func(name string) bool { return slices.Contains(held, name) })
	missing := requested.outside(held)

	switch {
	case len(unheld) > 0 && (index.global || index.projection.ProjectionType == projectionTypeKeysOnly):
		return refuse("Secondary index %s does not project one or more filter attributes: [%s]",
			index.name, strings.Join(unheld, ", "))
	case !index.global:
		return nil
	case sel.selected == selectAllAttributes:
		return refuse("Select type %s is not supported for global secondary index %s because its projection type is not ALL",
			selectAllAttributes, index.name)
	case len(missing) > 0:
		return refuse("Global secondary index %s does not project [%s]", index.name, strings.Join(missing, ", "))
	default:
		return nil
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
