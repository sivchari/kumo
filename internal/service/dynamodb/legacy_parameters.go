package dynamodb

import (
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

// applyLegacyAttributeUpdates converts legacy AttributeUpdates to the update
// expression of req, refusing an entry whose action does not take its value.
func applyLegacyAttributeUpdates(req *UpdateItemRequest) error {
	if req.UpdateExpression != "" || len(req.AttributeUpdates) == 0 {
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
	case action == updateActionAdd && typ != "N" && !isSet(&update.Value):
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
			clauses[updateActionAdd] = append(clauses[updateActionAdd], nameKey+" "+withValue())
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

	if req.ExpressionAttributeNames == nil {
		req.ExpressionAttributeNames = make(map[string]string)
	}

	if req.ExpressionAttributeValues == nil {
		req.ExpressionAttributeValues = make(map[string]AttributeValue)
	}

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
