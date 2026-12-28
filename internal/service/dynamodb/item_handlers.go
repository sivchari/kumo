package dynamodb

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// PutItem handles the PutItem action.
func (s *Service) PutItem(w http.ResponseWriter, r *http.Request) {
	var req PutItemRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if !requireDynamoDBField(w, len(req.Item) == 0, "Item is required") {
		return
	}

	if !requireValidReturnValues(w, req.ReturnValues, ReturnValuesAllOld) ||
		!requireValidReturnValuesOnConditionCheckFailure(
			w, fieldReturnValuesOnConditionCheckFailure, req.ReturnValuesOnConditionCheckFailure) {
		return
	}

	// Read before the legacy parameters add their own placeholders.
	use := req.expressionUse()

	if !acceptLegacyParameters(w, applyLegacyPut(&req)) || !acceptPlaceholders(w, validationErrorPrefix, use) {
		return
	}

	returnOld := req.ReturnValues == ReturnValuesAllOld

	cond := newConditionInput(
		req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues,
		req.ReturnValuesOnConditionCheckFailure)

	oldItem, err := s.storage.PutItem(r.Context(), req.TableName, req.Item, returnOld, cond)
	if err != nil {
		writeSingleWriteError(w, err, oldItem)

		return
	}

	writeJSONResponse(w, PutItemResponse{
		Attributes: oldItem,
	})
}

// GetItem handles the GetItem action.
func (s *Service) GetItem(w http.ResponseWriter, r *http.Request) {
	var req GetItemRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if !requireDynamoDBField(w, len(req.Key) == 0, "Key is required") {
		return
	}

	if !acceptLegacyParameters(w, checkLegacyGet(
		req.AttributesToGet, req.ProjectionExpression, req.ExpressionAttributeNames)) {
		return
	}

	proj, ok := parseProjectionOrWriteError(w, req.ProjectionExpression, req.ExpressionAttributeNames)
	if !ok || !acceptPlaceholders(w, "", readUse(req.ProjectionExpression, req.ExpressionAttributeNames)) {
		return
	}

	proj = selectAttributes(proj, req.AttributesToGet)

	item, err := s.storage.GetItem(r.Context(), req.TableName, req.Key)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetItemResponse{
		Item: proj.project(item),
	})
}

// DeleteItem handles the DeleteItem action.
func (s *Service) DeleteItem(w http.ResponseWriter, r *http.Request) {
	var req DeleteItemRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if !requireDynamoDBField(w, len(req.Key) == 0, "Key is required") {
		return
	}

	if !requireValidReturnValues(w, req.ReturnValues, ReturnValuesAllOld) ||
		!requireValidReturnValuesOnConditionCheckFailure(
			w, fieldReturnValuesOnConditionCheckFailure, req.ReturnValuesOnConditionCheckFailure) {
		return
	}

	use := req.expressionUse()

	if !acceptLegacyParameters(w, applyLegacyDelete(&req)) || !acceptPlaceholders(w, validationErrorPrefix, use) {
		return
	}

	returnOld := req.ReturnValues == ReturnValuesAllOld

	cond := newConditionInput(
		req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues,
		req.ReturnValuesOnConditionCheckFailure)

	oldItem, err := s.storage.DeleteItem(r.Context(), req.TableName, req.Key, returnOld, cond)
	if err != nil {
		writeSingleWriteError(w, err, oldItem)

		return
	}

	writeJSONResponse(w, DeleteItemResponse{
		Attributes: oldItem,
	})
}

// UpdateItem handles the UpdateItem action.
func (s *Service) UpdateItem(w http.ResponseWriter, r *http.Request) {
	var req UpdateItemRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if !requireDynamoDBField(w, len(req.Key) == 0, "Key is required") {
		return
	}

	if !requireValidReturnValues(
		w, req.ReturnValues, ReturnValuesAllOld, ReturnValuesAllNew, ReturnValuesUpdatedOld, ReturnValuesUpdatedNew) ||
		!requireValidReturnValuesOnConditionCheckFailure(
			w, fieldReturnValuesOnConditionCheckFailure, req.ReturnValuesOnConditionCheckFailure) {
		return
	}

	use := req.expressionUse()

	if !acceptLegacyParameters(w, applyLegacyUpdate(&req)) || !acceptPlaceholders(w, validationErrorPrefix, use) {
		return
	}

	result, err := s.storage.UpdateItem(
		r.Context(),
		req.TableName,
		req.Key,
		req.UpdateExpression,
		req.ExpressionAttributeNames,
		req.ExpressionAttributeValues,
		req.ReturnValues,
		updateConditionInput(&req),
	)
	if err != nil {
		writeSingleWriteError(w, err, result)

		return
	}

	writeJSONResponse(w, UpdateItemResponse{
		Attributes: result,
	})
}

// Query handles the Query action.
func (s *Service) Query(w http.ResponseWriter, r *http.Request) {
	var req QueryRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	use := req.expressionUse()

	if !acceptLegacyParameters(w, s.applyLegacyQuery(r.Context(), &req)) {
		return
	}

	proj, ok := parseProjectionOrWriteError(w, req.ProjectionExpression, req.ExpressionAttributeNames)
	if !ok || !acceptPlaceholders(w, "", use) {
		return
	}

	proj, ok = s.readProjectionOrWriteError(r.Context(), w, req.TableName, querySelection(&req), proj)
	if !ok {
		return
	}

	limit, ok := requireValidLimit(w, req.Limit, 0)
	if !ok {
		return
	}

	scanForward := req.ScanIndexForward == nil || *req.ScanIndexForward

	items, lastKey, scannedCount, err := s.storage.Query(
		r.Context(),
		req.TableName,
		req.IndexName,
		req.KeyConditionExpression,
		req.FilterExpression,
		req.ExpressionAttributeNames,
		req.ExpressionAttributeValues,
		limit,
		req.ExclusiveStartKey,
		scanForward,
	)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, QueryResponse{
		Items:            answeredItems(req.Select, proj, items),
		Count:            len(items),
		ScannedCount:     scannedCount,
		LastEvaluatedKey: lastKey,
	})
}

// Scan handles the Scan action.
func (s *Service) Scan(w http.ResponseWriter, r *http.Request) {
	var req ScanRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	use := req.expressionUse()

	if !acceptLegacyParameters(w, applyLegacyScan(&req)) {
		return
	}

	proj, ok := parseProjectionOrWriteError(w, req.ProjectionExpression, req.ExpressionAttributeNames)
	if !ok || !acceptPlaceholders(w, "", use) {
		return
	}

	sel := scanSelection(&req)

	proj, ok = s.readProjectionOrWriteError(r.Context(), w, req.TableName, sel, proj)
	if !ok {
		return
	}

	limit, ok := requireValidLimit(w, req.Limit, 0)
	if !ok {
		return
	}

	items, lastKey, scannedCount, err := s.storage.ScanIndex(
		r.Context(),
		req.TableName,
		req.IndexName,
		sel.fetches,
		req.FilterExpression,
		req.ExpressionAttributeNames,
		req.ExpressionAttributeValues,
		limit,
		req.ExclusiveStartKey,
		req.Segment,
		req.TotalSegments,
	)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ScanResponse{
		Items:            answeredItems(req.Select, proj, items),
		Count:            len(items),
		ScannedCount:     scannedCount,
		LastEvaluatedKey: lastKey,
	})
}

// fieldReturnValuesOnConditionCheckFailure is the parameter path DynamoDB
// names in validation messages for a single-item write.
const fieldReturnValuesOnConditionCheckFailure = "returnValuesOnConditionCheckFailure"

// newConditionInput bundles a write request's condition parameters.
func newConditionInput(
	expression string, names map[string]string, values map[string]AttributeValue, returnValues string,
) ConditionInput {
	return ConditionInput{
		Expression:                          expression,
		ExprNames:                           names,
		ExprValues:                          values,
		ReturnValuesOnConditionCheckFailure: returnValues,
	}
}

// updateConditionInput returns the condition and write options of req.
func updateConditionInput(req *UpdateItemRequest) ConditionInput {
	cond := newConditionInput(
		req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues,
		req.ReturnValuesOnConditionCheckFailure)
	cond.KeepMissing = storesNothing(req.AttributeUpdates)

	return cond
}

// envelopedRefusals are the starts of the refusals of an expression that
// DynamoDB was measured to put inside its validation envelope on a write of one
// item.
var envelopedRefusals = []string{
	"Syntax error",
	"An expression attribute ",
	"Invalid function name",
	"The function is not allowed",
	"Incorrect number of operands",
	"Incorrect operand type",
	"The expression has redundant parentheses",
	"The expression can not be empty",
}

// singleWriteMessage returns message as PutItem, UpdateItem and DeleteItem
// answer it. A transaction has no envelope around these refusals.
func singleWriteMessage(message string) string {
	for _, expression := range []string{updateExpressionPrefix, conditionExpressionPrefix} {
		refusal, found := strings.CutPrefix(message, expression)
		if found && slices.ContainsFunc(envelopedRefusals, func(start string) bool {
			return strings.HasPrefix(refusal, start)
		}) {
			return validationErrorPrefix + message
		}
	}

	return message
}

// validateReturnValuesOnConditionCheckFailure reports a ValidationException
// when value is neither empty nor a ReturnValuesOnConditionCheckFailure enum
// member. field is the parameter path DynamoDB names in the message.
func validateReturnValuesOnConditionCheckFailure(field, value string) *TableError {
	switch value {
	case "", ReturnValuesOnConditionCheckFailureAllOld, ReturnValuesOnConditionCheckFailureNone:
		return nil
	}

	return newValidationException(fmt.Sprintf(
		"1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [%s, %s]",
		value, field, ReturnValuesOnConditionCheckFailureAllOld, ReturnValuesOnConditionCheckFailureNone))
}

// requireValidReturnValuesOnConditionCheckFailure writes the validation error
// and returns false when value is not a valid enum member.
func requireValidReturnValuesOnConditionCheckFailure(w http.ResponseWriter, field, value string) bool {
	tErr := validateReturnValuesOnConditionCheckFailure(field, value)
	if tErr == nil {
		return true
	}

	writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

	return false
}
