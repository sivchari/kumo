package dynamodb

import (
	"errors"
	"fmt"
	"net/http"
)

// requireValidTransactReturnValues validates ReturnValuesOnConditionCheckFailure
// on every action of a TransactWriteItems request, writing the validation
// error and returning false on the first invalid value.
func requireValidTransactReturnValues(w http.ResponseWriter, items []TransactWriteItem) bool {
	for i, twi := range items {
		var action, value string

		switch {
		case twi.ConditionCheck != nil:
			action, value = "conditionCheck", twi.ConditionCheck.ReturnValuesOnConditionCheckFailure
		case twi.Put != nil:
			action, value = "put", twi.Put.ReturnValuesOnConditionCheckFailure
		case twi.Update != nil:
			action, value = "update", twi.Update.ReturnValuesOnConditionCheckFailure
		case twi.Delete != nil:
			action, value = "delete", twi.Delete.ReturnValuesOnConditionCheckFailure
		default:
			continue
		}

		field := fmt.Sprintf("transactItems.%d.member.%s.%s", i+1, action, fieldReturnValuesOnConditionCheckFailure)
		if !requireValidReturnValuesOnConditionCheckFailure(w, field, value) {
			return false
		}
	}

	return true
}

// TransactWriteItems handles the TransactWriteItems action.
func (s *Service) TransactWriteItems(w http.ResponseWriter, r *http.Request) {
	var req TransactWriteItemsRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, len(req.TransactItems) == 0, "TransactItems is required") {
		return
	}

	if len(req.TransactItems) > 100 {
		writeDynamoDBError(w, errCodeValidation, "Member must have length less than or equal to 100", http.StatusBadRequest)

		return
	}

	if !requireValidTransactReturnValues(w, req.TransactItems) {
		return
	}

	reasons, err := s.transactWrite(r.Context(), &req)
	if err != nil {
		if tErr, ok := errors.AsType[*TableError](err); ok && tErr.Code == errCodeTransactionCanceled && reasons != nil {
			writeTransactionCanceled(w, tErr.Message, reasons)

			return
		}

		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, TransactWriteItemsResponse{})
}

// TransactGetItems handles the TransactGetItems action.
func (s *Service) TransactGetItems(w http.ResponseWriter, r *http.Request) {
	var req TransactGetItemsRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, len(req.TransactItems) == 0, "TransactItems is required") {
		return
	}

	if len(req.TransactItems) > 100 {
		writeDynamoDBError(w, errCodeValidation, "Member must have length less than or equal to 100", http.StatusBadRequest)

		return
	}

	projections := make([]projection, len(req.TransactItems))

	for i, ti := range req.TransactItems {
		if ti.Get == nil {
			continue
		}

		proj, ok := parseProjectionOrWriteError(w, ti.Get.ProjectionExpression, ti.Get.ExpressionAttributeNames)
		if !ok || !acceptPlaceholders(w, "", readUse(ti.Get.ProjectionExpression, ti.Get.ExpressionAttributeNames)) {
			return
		}

		projections[i] = proj
	}

	items, err := s.storage.TransactGetItems(r.Context(), req.TransactItems)
	if err != nil {
		var cancelled *cancelledReadError
		if errors.As(err, &cancelled) {
			writeTransactionCanceled(w, cancelled.refusal.Message, cancelled.reasons)

			return
		}

		writeStorageError(w, err)

		return
	}

	responses := make([]TransactGetItemResponse, len(items))

	for i, item := range items {
		responses[i] = TransactGetItemResponse{Item: projections[i].project(item)}
	}

	writeJSONResponse(w, TransactGetItemsResponse{Responses: responses})
}

// BatchWriteItem handles the BatchWriteItem action.
func (s *Service) BatchWriteItem(w http.ResponseWriter, r *http.Request) {
	var req BatchWriteItemRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, len(req.RequestItems) == 0, "RequestItems is required") {
		return
	}

	totalItems := 0
	for _, reqs := range req.RequestItems {
		totalItems += len(reqs)
	}

	if totalItems > 25 {
		writeDynamoDBError(w, errCodeValidation, "Too many items requested for the BatchWriteItem call", http.StatusBadRequest)

		return
	}

	unprocessed, err := s.storage.BatchWriteItem(r.Context(), req.RequestItems)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	// DynamoDB always returns UnprocessedItems, as {} when everything was written.
	if unprocessed == nil {
		unprocessed = map[string][]WriteRequest{}
	}

	writeJSONResponse(w, BatchWriteItemResponse{UnprocessedItems: unprocessed})
}

// BatchGetItem handles the BatchGetItem action.
func (s *Service) BatchGetItem(w http.ResponseWriter, r *http.Request) {
	var req BatchGetItemRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, len(req.RequestItems) == 0, "RequestItems is required") {
		return
	}

	totalKeys := 0
	for _, ka := range req.RequestItems {
		totalKeys += len(ka.Keys)
	}

	if totalKeys > 100 {
		writeDynamoDBError(w, errCodeValidation, "Too many items requested for the BatchGetItem call", http.StatusBadRequest)

		return
	}

	projections := make(map[string]projection, len(req.RequestItems))

	for tableName, ka := range req.RequestItems {
		if !acceptLegacyParameters(w, checkLegacyGet(
			ka.AttributesToGet, ka.ProjectionExpression, ka.ExpressionAttributeNames)) {
			return
		}

		proj, ok := parseProjectionOrWriteError(w, ka.ProjectionExpression, ka.ExpressionAttributeNames)
		if !ok || !acceptPlaceholders(w, "", readUse(ka.ProjectionExpression, ka.ExpressionAttributeNames)) {
			return
		}

		projections[tableName] = selectAttributes(proj, ka.AttributesToGet)
	}

	responses, unprocessed, err := s.batchGet(r.Context(), req.RequestItems)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	for tableName, proj := range projections {
		if items, ok := responses[tableName]; ok {
			responses[tableName] = proj.projectAll(items)
		}
	}

	writeJSONResponse(w, BatchGetItemResponse{
		Responses:       responses,
		UnprocessedKeys: unprocessed,
	})
}
