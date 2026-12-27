package dynamodb

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const (
	// invalidParametersPrefix starts DynamoDB's refusal of a legacy parameter.
	invalidParametersPrefix = "One or more parameter values were invalid: "
	// validationErrorPrefix precedes it on PutItem, UpdateItem and DeleteItem.
	validationErrorPrefix = "1 validation error detected: "

	actionPut = "PUT"

	paramAttributesToGet      = "AttributesToGet"
	paramConditionalOperator  = "ConditionalOperator"
	paramConditionExpression  = "ConditionExpression"
	paramProjectionExpression = "ProjectionExpression"
)

// addPlaceholder stores value under the first of prefix0, prefix1, ... that
// placeholders does not hold, and returns that placeholder.
func addPlaceholder[V any](placeholders map[string]V, prefix string, value V) string {
	for i := 0; ; i++ {
		name := prefix + strconv.Itoa(i)
		if _, used := placeholders[name]; !used {
			placeholders[name] = value

			return name
		}
	}
}

// acceptLegacyParameters writes the refusal of a request's legacy parameters,
// reporting whether there was none.
func acceptLegacyParameters(w http.ResponseWriter, err error) bool {
	if err == nil {
		return true
	}

	writeDynamoDBError(w, errCodeValidation, err.Error(), http.StatusBadRequest)

	return false
}

// parameter is a request parameter and whether the request has it.
type parameter struct {
	name  string
	given bool
}

func givenNames(parameters []parameter) string {
	var names []string

	for _, p := range parameters {
		if p.given {
			names = append(names, p.name)
		}
	}

	return strings.Join(names, ", ")
}

// refuseMixedParameters refuses a request that has legacy parameters together
// with expression parameters, or with placeholders that only an expression can
// use. prefix starts the message.
func refuseMixedParameters(
	prefix string, legacy, expressions []parameter, names map[string]string, values map[string]AttributeValue,
) error {
	old := givenNames(legacy)
	if old == "" {
		return nil
	}

	var fault string

	switch current := givenNames(expressions); {
	case current != "":
		fault = "Can not use both expression and non-expression parameters in the same request: " +
			"Non-expression parameters: {" + old + "} Expression parameters: {" + current + "}"
	case names != nil:
		fault = "ExpressionAttributeNames can only be specified when using expressions"
	case values != nil:
		fault = "ExpressionAttributeValues can only be specified when using expressions"
	default:
		return nil
	}

	return newValidationException(prefix + fault)
}

// expectedParameters lists the legacy parameters of a write's condition.
//
// An empty Expected or AttributeUpdates counts as not given, as DynamoDB's
// answer to one beside an expression is not known. It does count an empty
// QueryFilter, ScanFilter or KeyConditions as given.
func expectedParameters(expected map[string]ExpectedAttributeValue, operator string) []parameter {
	return []parameter{{"Expected", len(expected) > 0}, {paramConditionalOperator, operator != ""}}
}

// applyExpected converts Expected to the condition expression of a write,
// adding its placeholders to names and values, which must not be nil.
func applyExpected(
	expected map[string]ExpectedAttributeValue, operator string,
	expression *string, names map[string]string, values map[string]AttributeValue,
) error {
	joiner, err := legacyJoiner(operator, len(expected))
	if err != nil {
		return newValidationException(validationErrorPrefix + err.Error())
	}

	conditions, err := expectedConditions(expected)
	if err != nil {
		return newValidationException(validationErrorPrefix + err.Error())
	}

	if len(conditions) > 0 {
		*expression = legacyExpression(conditions, joiner, "ex", names, values)
	}

	return nil
}

// applyFilter converts QueryFilter or ScanFilter, named member, to the filter
// expression of a read, adding its placeholders to names and values, which must
// not be nil.
func applyFilter(
	member string, filter map[string]KeyCondition, operator string,
	expression *string, names map[string]string, values map[string]AttributeValue,
) error {
	joiner, err := legacyJoiner(operator, len(filter))
	if err != nil {
		return newValidationException(err.Error())
	}

	for _, name := range slices.Sorted(maps.Keys(filter)) {
		condition := filter[name]

		err := validateLegacyCondition(member+"."+name, condition.ComparisonOperator, condition.AttributeValueList)
		if err != nil {
			return newValidationException(err.Error())
		}
	}

	if len(filter) > 0 {
		*expression = legacyExpression(filter, joiner, "qf", names, values)
	}

	return nil
}

// placeholderMaps returns names and values, made if the request has none.
func placeholderMaps(
	names map[string]string, values map[string]AttributeValue,
) (map[string]string, map[string]AttributeValue) {
	if names == nil {
		names = make(map[string]string)
	}

	if values == nil {
		values = make(map[string]AttributeValue)
	}

	return names, values
}

func applyLegacyPut(req *PutItemRequest) error {
	err := refuseMixedParameters(validationErrorPrefix,
		expectedParameters(req.Expected, req.ConditionalOperator),
		[]parameter{{paramConditionExpression, req.ConditionExpression != ""}},
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)
	if err != nil {
		return err
	}

	req.ExpressionAttributeNames, req.ExpressionAttributeValues = placeholderMaps(
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)

	return applyExpected(req.Expected, req.ConditionalOperator,
		&req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues)
}

func applyLegacyDelete(req *DeleteItemRequest) error {
	err := refuseMixedParameters(validationErrorPrefix,
		expectedParameters(req.Expected, req.ConditionalOperator),
		[]parameter{{paramConditionExpression, req.ConditionExpression != ""}},
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)
	if err != nil {
		return err
	}

	req.ExpressionAttributeNames, req.ExpressionAttributeValues = placeholderMaps(
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)

	return applyExpected(req.Expected, req.ConditionalOperator,
		&req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues)
}

func applyLegacyUpdate(req *UpdateItemRequest) error {
	err := refuseMixedParameters(validationErrorPrefix,
		append(expectedParameters(req.Expected, req.ConditionalOperator),
			parameter{"AttributeUpdates", len(req.AttributeUpdates) > 0}),
		[]parameter{
			{paramConditionExpression, req.ConditionExpression != ""},
			{"UpdateExpression", req.UpdateExpression != ""},
		},
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)
	if err != nil {
		return err
	}

	if err := applyLegacyAttributeUpdates(req); err != nil {
		return err
	}

	req.ExpressionAttributeNames, req.ExpressionAttributeValues = placeholderMaps(
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)

	return applyExpected(req.Expected, req.ConditionalOperator,
		&req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues)
}

// applyLegacyQueryParameters converts KeyConditions and QueryFilter to the
// expressions of req.
func applyLegacyQueryParameters(req *QueryRequest) error {
	err := refuseMixedParameters("",
		[]parameter{
			{paramAttributesToGet, req.AttributesToGet != nil},
			{"QueryFilter", req.QueryFilter != nil},
			{paramConditionalOperator, req.ConditionalOperator != ""},
			{"KeyConditions", req.KeyConditions != nil},
		},
		[]parameter{
			{paramProjectionExpression, req.ProjectionExpression != ""},
			{"FilterExpression", req.FilterExpression != ""},
			{"KeyConditionExpression", req.KeyConditionExpression != ""},
		},
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)
	if err != nil {
		return err
	}

	if err := validateKeyConditions(req.KeyConditions); err != nil {
		return err
	}

	req.ExpressionAttributeNames, req.ExpressionAttributeValues = placeholderMaps(
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)

	err = applyFilter("queryFilter", req.QueryFilter, req.ConditionalOperator,
		&req.FilterExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues)
	if err != nil {
		return err
	}

	applyLegacyKeyConditions(req)

	return nil
}

// applyLegacyScan converts ScanFilter to the filter expression of req.
func applyLegacyScan(req *ScanRequest) error {
	err := refuseMixedParameters("",
		[]parameter{
			{paramAttributesToGet, req.AttributesToGet != nil},
			{"ScanFilter", req.ScanFilter != nil},
			{paramConditionalOperator, req.ConditionalOperator != ""},
		},
		[]parameter{
			{paramProjectionExpression, req.ProjectionExpression != ""},
			{"FilterExpression", req.FilterExpression != ""},
		},
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)
	if err != nil {
		return err
	}

	req.ExpressionAttributeNames, req.ExpressionAttributeValues = placeholderMaps(
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)

	return applyFilter("scanFilter", req.ScanFilter, req.ConditionalOperator,
		&req.FilterExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues)
}

// checkLegacyGet refuses AttributesToGet together with expression parameters.
func checkLegacyGet(attributes []string, projectionExpression string, names map[string]string) error {
	return refuseMixedParameters("",
		[]parameter{{paramAttributesToGet, attributes != nil}},
		[]parameter{{paramProjectionExpression, projectionExpression != ""}},
		names, nil)
}

// selectAttributes returns the projection of AttributesToGet if the request has
// it, and proj, that of ProjectionExpression, otherwise. An attribute name is
// taken whole, not as a document path.
func selectAttributes(proj projection, attributes []string) projection {
	if len(attributes) == 0 {
		return proj
	}

	paths := make([][]pathSegment, 0, len(attributes))
	for _, name := range attributes {
		paths = append(paths, []pathSegment{{name: name, index: -1}})
	}

	return projection{active: true, paths: paths}
}

// applyLegacyQuery converts the legacy parameters of a Query. It refuses a
// QueryFilter on a key attribute of the table or index queried.
func (s *Service) applyLegacyQuery(ctx context.Context, req *QueryRequest) error {
	if err := applyLegacyQueryParameters(req); err != nil {
		return err
	}

	// Query reports a table or an index that cannot be found.
	table, err := s.storage.DescribeTable(ctx, req.TableName)
	if err == nil {
		keys, keyErr := resolveKeySchema(table, req.IndexName)
		for i := 0; keyErr == nil && i < len(keys); i++ {
			if _, filtered := req.QueryFilter[keys[i].AttributeName]; filtered {
				return newValidationException(
					"QueryFilter can only contain non-primary key attributes: Primary key attribute: " +
						keys[i].AttributeName)
			}
		}
	}

	return nil
}

// applyLegacyAttributeUpdates converts legacy AttributeUpdates to the update
// expression of req, refusing an entry whose action does not take its value.
func applyLegacyAttributeUpdates(req *UpdateItemRequest) error {
	if len(req.AttributeUpdates) == 0 {
		return nil
	}

	for _, name := range slices.Sorted(maps.Keys(req.AttributeUpdates)) {
		update := req.AttributeUpdates[name]
		if err := validateAttributeUpdate(name, &update); err != nil {
			return err
		}
	}

	convertAttributeUpdates(req)

	return nil
}

func validateAttributeUpdate(name string, update *AttributeValueUpdate) error {
	action := strings.ToUpper(update.Action)
	typ := attributeTypeDescriptor(&update.Value)
	refuse := func(format string, args ...any) error {
		return newValidationException(validationErrorPrefix + invalidParametersPrefix + fmt.Sprintf(format, args...))
	}

	switch {
	case !slices.Contains([]string{"", actionPut, updateActionDel, updateActionAdd}, action):
		return newValidationException(fmt.Sprintf(validationErrorPrefix+
			"Value '%s' at 'attributeUpdates.%s.member.action' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [ADD, PUT, DELETE]", update.Action, name))
	case typ == "" && action != updateActionDel:
		return refuse("Only DELETE action is allowed when no attribute value is specified")
	case action == updateActionAdd && typ != "N" && !isSet(&update.Value) && !isEmptyList(&update.Value):
		return refuse("ADD action is not supported for the type %s", typ)
	case action == updateActionDel && typ != "" && !isSet(&update.Value):
		return refuse("DELETE action with value is not supported for the type %s", typ)
	case isSet(&update.Value) && len(update.Value.SS)+len(update.Value.NS)+len(update.Value.BS) == 0:
		kind := map[string]string{"SS": "string", "NS": "number", "BS": "binary"}[typ]

		return refuse("An %s set  may not be empty", kind)
	default:
		return nil
	}
}

// isSet reports whether av is a string, number or binary set.
func isSet(av *AttributeValue) bool {
	return av.SS != nil || av.NS != nil || av.BS != nil
}

// isEmptyList reports whether av is a list without elements, which DynamoDB
// accepts as the value of ADD and which adds nothing.
func isEmptyList(av *AttributeValue) bool {
	return av.L != nil && len(av.L) == 0
}

// storesNothing reports whether updates are given and none of them can store an
// attribute: each is a DELETE, or an ADD of an empty list.
func storesNothing(updates map[string]AttributeValueUpdate) bool {
	for name := range updates {
		update := updates[name]
		action := strings.ToUpper(update.Action)

		if action != updateActionDel && (action != updateActionAdd || !isEmptyList(&update.Value)) {
			return false
		}
	}

	return len(updates) > 0
}

// convertAttributeUpdates converts legacy AttributeUpdates to UpdateExpression.
// DELETE with a value takes its elements out of a set; without one it removes
// the attribute.
func convertAttributeUpdates(req *UpdateItemRequest) {
	if req.ExpressionAttributeNames == nil {
		req.ExpressionAttributeNames = make(map[string]string)
	}

	if req.ExpressionAttributeValues == nil {
		req.ExpressionAttributeValues = make(map[string]AttributeValue)
	}

	clauses := map[string][]string{}

	for _, attr := range slices.Sorted(maps.Keys(req.AttributeUpdates)) {
		update := req.AttributeUpdates[attr]
		nameKey := addPlaceholder(req.ExpressionAttributeNames, "#au", attr)
		withValue := func() string {
			return addPlaceholder(req.ExpressionAttributeValues, ":au", update.Value)
		}

		switch strings.ToUpper(update.Action) {
		case actionPut, "":
			clauses[updateActionSet] = append(clauses[updateActionSet], nameKey+" = "+withValue())
		case updateActionDel:
			if isSet(&update.Value) {
				clauses[updateActionDel] = append(clauses[updateActionDel], nameKey+" "+withValue())
			} else {
				clauses[updateActionRem] = append(clauses[updateActionRem], nameKey)
			}
		case updateActionAdd:
			if !isEmptyList(&update.Value) {
				clauses[updateActionAdd] = append(clauses[updateActionAdd], nameKey+" "+withValue())
			}
		}
	}

	parts := make([]string, 0, len(clauses))
	for _, action := range slices.Sorted(maps.Keys(clauses)) {
		parts = append(parts, action+" "+strings.Join(clauses[action], ", "))
	}

	req.UpdateExpression = strings.Join(parts, " ")
}

// applyLegacyKeyConditions converts legacy KeyConditions to
// KeyConditionExpression and its placeholders when needed.
func applyLegacyKeyConditions(req *QueryRequest) {
	if req.KeyConditionExpression != "" || len(req.KeyConditions) == 0 {
		return
	}

	req.ExpressionAttributeNames, req.ExpressionAttributeValues = placeholderMaps(
		req.ExpressionAttributeNames, req.ExpressionAttributeValues)

	req.KeyConditionExpression = legacyExpression(
		req.KeyConditions, keywordAnd, "kc", req.ExpressionAttributeNames, req.ExpressionAttributeValues)
}

// validateKeyConditions refuses a KeyConditions entry whose values do not fit
// its operator, or whose operator a key cannot be queried with.
func validateKeyConditions(conditions map[string]KeyCondition) error {
	names := slices.Sorted(maps.Keys(conditions))

	for _, name := range names {
		condition := conditions[name]

		err := validateLegacyCondition("keyConditions."+name, condition.ComparisonOperator, condition.AttributeValueList)
		if err != nil {
			return newValidationException(err.Error())
		}
	}

	indexable := []string{"EQ", "LE", "LT", "GE", "GT", "BEGINS_WITH", keywordBetween}

	for _, name := range names {
		if !slices.Contains(indexable, conditions[name].ComparisonOperator) {
			return newValidationException(
				invalidParametersPrefix + "Attempted conditional constraint is not an indexable operation")
		}
	}

	return nil
}
