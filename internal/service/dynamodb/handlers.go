package dynamodb

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Default AWS service quotas for provisioned mode, reported by DescribeLimits.
// See https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/ServiceQuotas.html
const (
	defaultAccountMaxReadCapacityUnits  = 80000
	defaultAccountMaxWriteCapacityUnits = 80000
	defaultTableMaxReadCapacityUnits    = 40000
	defaultTableMaxWriteCapacityUnits   = 40000
)

// CreateTable handles the CreateTable action.
func (s *Service) CreateTable(w http.ResponseWriter, r *http.Request) {
	var req CreateTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if !requireDynamoDBField(w, len(req.KeySchema) == 0, "KeySchema is required") {
		return
	}

	table, err := s.storage.CreateTable(r.Context(), &req)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, CreateTableResponse{
		TableDescription: tableToDescription(table),
	})
}

// DeleteTable handles the DeleteTable action.
func (s *Service) DeleteTable(w http.ResponseWriter, r *http.Request) {
	var req DeleteTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	table, err := s.storage.DeleteTable(r.Context(), req.TableName)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, DeleteTableResponse{
		TableDescription: tableToDescription(table),
	})
}

// ListTables handles the ListTables action.
func (s *Service) ListTables(w http.ResponseWriter, r *http.Request) {
	var req ListTablesRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	names, lastEvaluated, err := s.storage.ListTables(r.Context(), req.ExclusiveStartTableName, req.Limit)
	if err != nil {
		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, ListTablesResponse{
		TableNames:             names,
		LastEvaluatedTableName: lastEvaluated,
	})
}

// DescribeTable handles the DescribeTable action.
func (s *Service) DescribeTable(w http.ResponseWriter, r *http.Request) {
	var req DescribeTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	table, err := s.storage.DescribeTable(r.Context(), req.TableName)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, DescribeTableResponse{
		Table: tableToDescription(table),
	})
}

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

	if !requireValidReturnValuesOnConditionCheckFailure(
		w, fieldReturnValuesOnConditionCheckFailure, req.ReturnValuesOnConditionCheckFailure) {
		return
	}

	returnOld := req.ReturnValues == ReturnValuesAllOld

	cond := newConditionInput(
		req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues,
		req.ReturnValuesOnConditionCheckFailure)

	oldItem, err := s.storage.PutItem(r.Context(), req.TableName, req.Item, returnOld, cond)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			if tErr.Code == ErrCodeConditionalCheckFailed && oldItem != nil {
				writeConditionalCheckFailedError(w, tErr.Message, oldItem)

				return
			}

			status := http.StatusBadRequest

			writeDynamoDBError(w, tErr.Code, tErr.Message, status)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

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

	proj, ok := parseProjectionOrWriteError(w, req.ProjectionExpression, req.ExpressionAttributeNames)
	if !ok {
		return
	}

	item, err := s.storage.GetItem(r.Context(), req.TableName, req.Key)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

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

	if !requireValidReturnValuesOnConditionCheckFailure(
		w, fieldReturnValuesOnConditionCheckFailure, req.ReturnValuesOnConditionCheckFailure) {
		return
	}

	returnOld := req.ReturnValues == ReturnValuesAllOld

	cond := newConditionInput(
		req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues,
		req.ReturnValuesOnConditionCheckFailure)

	oldItem, err := s.storage.DeleteItem(r.Context(), req.TableName, req.Key, returnOld, cond)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			if tErr.Code == ErrCodeConditionalCheckFailed && oldItem != nil {
				writeConditionalCheckFailedError(w, tErr.Message, oldItem)

				return
			}

			status := http.StatusBadRequest

			writeDynamoDBError(w, tErr.Code, tErr.Message, status)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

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

	if !requireValidReturnValuesOnConditionCheckFailure(
		w, fieldReturnValuesOnConditionCheckFailure, req.ReturnValuesOnConditionCheckFailure) {
		return
	}

	if req.UpdateExpression == "" && len(req.AttributeUpdates) > 0 {
		convertAttributeUpdates(&req)
	}

	cond := newConditionInput(
		req.ConditionExpression, req.ExpressionAttributeNames, req.ExpressionAttributeValues,
		req.ReturnValuesOnConditionCheckFailure)

	result, err := s.storage.UpdateItem(
		r.Context(),
		req.TableName,
		req.Key,
		req.UpdateExpression,
		req.ExpressionAttributeNames,
		req.ExpressionAttributeValues,
		req.ReturnValues,
		cond,
	)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			if tErr.Code == ErrCodeConditionalCheckFailed && result != nil {
				writeConditionalCheckFailedError(w, tErr.Message, result)

				return
			}

			status := http.StatusBadRequest

			writeDynamoDBError(w, tErr.Code, tErr.Message, status)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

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

	proj, ok := parseProjectionOrWriteError(w, req.ProjectionExpression, req.ExpressionAttributeNames)
	if !ok {
		return
	}

	applyLegacyKeyConditions(&req)

	scanForward := true
	if req.ScanIndexForward != nil {
		scanForward = *req.ScanIndexForward
	}

	items, lastKey, scannedCount, err := s.storage.Query(
		r.Context(),
		req.TableName,
		req.IndexName,
		req.KeyConditionExpression,
		req.FilterExpression,
		req.ExpressionAttributeNames,
		req.ExpressionAttributeValues,
		req.Limit,
		req.ExclusiveStartKey,
		scanForward,
	)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	items = proj.projectAll(items)

	writeJSONResponse(w, QueryResponse{
		Items:            items,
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

	proj, ok := parseProjectionOrWriteError(w, req.ProjectionExpression, req.ExpressionAttributeNames)
	if !ok {
		return
	}

	items, lastKey, scannedCount, err := s.storage.Scan(
		r.Context(),
		req.TableName,
		req.FilterExpression,
		req.ExpressionAttributeNames,
		req.ExpressionAttributeValues,
		req.Limit,
		req.ExclusiveStartKey,
		req.Segment,
		req.TotalSegments,
	)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	items = proj.projectAll(items)

	writeJSONResponse(w, ScanResponse{
		Items:            items,
		Count:            len(items),
		ScannedCount:     scannedCount,
		LastEvaluatedKey: lastKey,
	})
}

// tableToDescription converts a Table to TableDescription.
func tableToDescription(table *Table) TableDescription {
	tableID := table.TableID
	if tableID == "" {
		tableID = uuid.New().String()
	}

	desc := TableDescription{
		TableName:                 table.Name,
		TableStatus:               table.TableStatus,
		TableARN:                  table.TableARN,
		TableID:                   tableID,
		CreationDateTime:          float64(table.CreationDateTime.Unix()),
		KeySchema:                 table.KeySchema,
		AttributeDefinitions:      table.AttributeDefinitions,
		ItemCount:                 table.ItemCount,
		TableSizeBytes:            table.TableSizeBytes,
		DeletionProtectionEnabled: table.DeletionProtection,
		LatestStreamArn:           table.LatestStreamArn,
	}

	if table.StreamEnabled {
		desc.StreamSpecification = &StreamSpecification{
			StreamEnabled:  true,
			StreamViewType: table.StreamViewType,
		}
	}

	if table.ProvisionedThroughput != nil {
		desc.ProvisionedThroughput = &ProvisionedThroughputDescription{
			ReadCapacityUnits:  table.ProvisionedThroughput.ReadCapacityUnits,
			WriteCapacityUnits: table.ProvisionedThroughput.WriteCapacityUnits,
		}
	}

	if table.BillingMode != "" {
		desc.BillingModeSummary = &BillingModeSummary{
			BillingMode: table.BillingMode,
		}
	}

	if table.TableClass != "" {
		desc.TableClassSummary = &TableClassSummary{
			TableClass:         table.TableClass,
			LastUpdateDateTime: float64(table.TableClassUpdatedAt.Unix()),
		}
	}

	desc.WarmThroughput = warmThroughputDescription(table.WarmThroughput)

	desc.RestoreSummary = restoreSummary(table.Restore)

	for i := range table.GlobalSecondaryIndexes {
		desc.GlobalSecondaryIndexes = append(desc.GlobalSecondaryIndexes, gsiToDescription(table, &table.GlobalSecondaryIndexes[i]))
	}

	for i := range table.LocalSecondaryIndexes {
		desc.LocalSecondaryIndexes = append(desc.LocalSecondaryIndexes, lsiToDescription(table, &table.LocalSecondaryIndexes[i]))
	}

	return desc
}

// gsiToDescription converts a stored GSI to its API description form.
func gsiToDescription(table *Table, gsi *GlobalSecondaryIndex) GlobalSecondaryIndexDescription {
	desc := GlobalSecondaryIndexDescription{
		IndexName:      gsi.IndexName,
		KeySchema:      gsi.KeySchema,
		Projection:     gsi.Projection,
		IndexStatus:    statusActive,
		IndexArn:       fmt.Sprintf("%s/index/%s", table.TableARN, gsi.IndexName),
		ItemCount:      table.ItemCount,
		IndexSizeBytes: table.TableSizeBytes,
	}

	if gsi.ProvisionedThroughput != nil {
		desc.ProvisionedThroughput = &ProvisionedThroughputDescription{
			ReadCapacityUnits:  gsi.ProvisionedThroughput.ReadCapacityUnits,
			WriteCapacityUnits: gsi.ProvisionedThroughput.WriteCapacityUnits,
		}
	}

	desc.WarmThroughput = warmThroughputDescription(nil)

	return desc
}

// warmThroughputForCreate resolves the warm throughput stored for a new
// table, falling back to the AWS defaults for unset values.
func warmThroughputForCreate(req *WarmThroughput) *WarmThroughput {
	warm := &WarmThroughput{
		ReadUnitsPerSecond:  defaultWarmThroughputReadUnits,
		WriteUnitsPerSecond: defaultWarmThroughputWriteUnits,
	}

	if req != nil {
		if req.ReadUnitsPerSecond > 0 {
			warm.ReadUnitsPerSecond = req.ReadUnitsPerSecond
		}

		if req.WriteUnitsPerSecond > 0 {
			warm.WriteUnitsPerSecond = req.WriteUnitsPerSecond
		}
	}

	return warm
}

// warmThroughputDescription builds the always-present WarmThroughput block,
// using the AWS defaults when no value is stored (tables persisted before
// warm throughput support, and GSIs).
func warmThroughputDescription(warm *WarmThroughput) *WarmThroughputDescription {
	if warm == nil {
		warm = warmThroughputForCreate(nil)
	}

	return &WarmThroughputDescription{
		ReadUnitsPerSecond:  warm.ReadUnitsPerSecond,
		WriteUnitsPerSecond: warm.WriteUnitsPerSecond,
		Status:              statusActive,
	}
}

// lsiToDescription converts a stored LSI to its API description form.
func lsiToDescription(table *Table, lsi *LocalSecondaryIndex) LocalSecondaryIndexDescription {
	return LocalSecondaryIndexDescription{
		IndexName:      lsi.IndexName,
		KeySchema:      lsi.KeySchema,
		Projection:     lsi.Projection,
		IndexArn:       fmt.Sprintf("%s/index/%s", table.TableARN, lsi.IndexName),
		ItemCount:      table.ItemCount,
		IndexSizeBytes: table.TableSizeBytes,
	}
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON10, v)
}

// writeDynamoDBError writes a DynamoDB error response in JSON format.
func writeDynamoDBError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON10, code, message, status)
}

// fieldReturnValuesOnConditionCheckFailure is the parameter path DynamoDB
// names in validation messages for a single-item write.
const fieldReturnValuesOnConditionCheckFailure = "returnValuesOnConditionCheckFailure"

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

// parseProjectionOrWriteError parses a ProjectionExpression, writing the
// ValidationException and returning false when it is invalid.
func parseProjectionOrWriteError(w http.ResponseWriter, expression string, exprNames map[string]string) (projection, bool) {
	proj, err := parseProjectionExpression(expression, exprNames)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return projection{}, false
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return projection{}, false
	}

	return proj, true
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

// writeConditionalCheckFailedError writes a ConditionalCheckFailedException
// that carries the existing item, as DynamoDB does for a write that set
// ReturnValuesOnConditionCheckFailure to ALL_OLD.
func writeConditionalCheckFailedError(w http.ResponseWriter, message string, item Item) {
	w.Header().Set("Content-Type", service.ContentTypeAmzJSON10)
	w.Header().Set("X-Amzn-Requestid", uuid.New().String())
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(ConditionalCheckFailedResponse{
		Type:    ErrCodeConditionalCheckFailed,
		Message: message,
		Item:    item,
	})
}

// decodeDynamoDBRequest decodes the JSON request body into req, writing the
// standard DynamoDB decode-failure error and returning false on failure.
func decodeDynamoDBRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	// Kept for the checks that need the request as it was sent.
	var body bytes.Buffer

	r.Body = io.NopCloser(io.TeeReader(r.Body, &body))

	if err := service.ReadJSONRequest(r, req); err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return false
		}

		writeDynamoDBError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return false
	}

	if repeatsNumberInSet(body.Bytes()) {
		writeDynamoDBError(w, errCodeValidation, msgRepeatedNumber, http.StatusBadRequest)

		return false
	}

	return true
}

// requireDynamoDBField writes the standard DynamoDB ValidationException error
// and returns false if missing is true.
func requireDynamoDBField(w http.ResponseWriter, missing bool, message string) bool {
	if missing {
		writeDynamoDBError(w, errCodeValidation, message, http.StatusBadRequest)

		return false
	}

	return true
}

// UpdateTimeToLive handles the UpdateTimeToLive action.
func (s *Service) UpdateTimeToLive(w http.ResponseWriter, r *http.Request) {
	var req UpdateTimeToLiveRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if err := s.storage.UpdateTimeToLive(r.Context(), req.TableName, req.TimeToLiveSpecification.AttributeName, req.TimeToLiveSpecification.Enabled); err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, UpdateTimeToLiveResponse{
		TimeToLiveSpecification: req.TimeToLiveSpecification,
	})
}

// DescribeTimeToLive handles the DescribeTimeToLive action.
func (s *Service) DescribeTimeToLive(w http.ResponseWriter, r *http.Request) {
	var req DescribeTimeToLiveRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	attrName, enabled, err := s.storage.DescribeTimeToLive(r.Context(), req.TableName)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	status := "DISABLED"
	if enabled {
		status = "ENABLED"
	}

	writeJSONResponse(w, DescribeTimeToLiveResponse{
		TimeToLiveDescription: TimeToLiveDescription{
			AttributeName:    attrName,
			TimeToLiveStatus: status,
		},
	})
}

// DescribeLimits handles the DescribeLimits action.
func (s *Service) DescribeLimits(w http.ResponseWriter, _ *http.Request) {
	writeJSONResponse(w, DescribeLimitsResponse{
		AccountMaxReadCapacityUnits:  defaultAccountMaxReadCapacityUnits,
		AccountMaxWriteCapacityUnits: defaultAccountMaxWriteCapacityUnits,
		TableMaxReadCapacityUnits:    defaultTableMaxReadCapacityUnits,
		TableMaxWriteCapacityUnits:   defaultTableMaxWriteCapacityUnits,
	})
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

	reasons, err := s.storage.TransactWriteItems(r.Context(), req.TransactItems)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			if tErr.Code == errCodeTransactionCanceled && reasons != nil {
				w.Header().Set("Content-Type", "application/x-amz-json-1.0")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(TransactionCanceledResponse{
					Type:                errCodeTransactionCanceled,
					Message:             tErr.Message,
					CancellationReasons: reasons,
				})

				return
			}

			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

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
		if !ok {
			return
		}

		projections[i] = proj
	}

	items, err := s.storage.TransactGetItems(r.Context(), req.TransactItems)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	responses := make([]TransactGetItemResponse, len(items))

	for i, item := range items {
		responses[i] = TransactGetItemResponse{Item: projections[i].project(item)}
	}

	writeJSONResponse(w, TransactGetItemsResponse{Responses: responses})
}

// actionHandlers returns a map of action names to handler functions.
func (s *Service) actionHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"CreateTable":               s.CreateTable,
		"DeleteTable":               s.DeleteTable,
		"ListTables":                s.ListTables,
		"DescribeTable":             s.DescribeTable,
		"PutItem":                   s.PutItem,
		"GetItem":                   s.GetItem,
		"DeleteItem":                s.DeleteItem,
		"UpdateItem":                s.UpdateItem,
		"Query":                     s.Query,
		"Scan":                      s.Scan,
		"UpdateTimeToLive":          s.UpdateTimeToLive,
		"DescribeTimeToLive":        s.DescribeTimeToLive,
		"DescribeLimits":            s.DescribeLimits,
		"TransactWriteItems":        s.TransactWriteItems,
		"TransactGetItems":          s.TransactGetItems,
		"BatchWriteItem":            s.BatchWriteItem,
		"BatchGetItem":              s.BatchGetItem,
		"UpdateTable":               s.UpdateTable,
		"ListTagsOfResource":        s.ListTagsOfResource,
		"TagResource":               s.TagResource,
		"UntagResource":             s.UntagResource,
		"DescribeContinuousBackups": s.DescribeContinuousBackups,

		"CreateBackup":                    s.CreateBackup,
		"DeleteBackup":                    s.DeleteBackup,
		"DescribeBackup":                  s.DescribeBackup,
		"ListBackups":                     s.ListBackups,
		"RestoreTableFromBackup":          s.RestoreTableFromBackup,
		"DescribeEndpoints":               s.DescribeEndpoints,
		"DescribeTableReplicaAutoScaling": s.DescribeTableReplicaAutoScaling,

		"UpdateContinuousBackups":  s.UpdateContinuousBackups,
		"ExportTableToPointInTime": s.ExportTableToPointInTime,
		"DescribeExport":           s.DescribeExport,
		"ListExports":              s.ListExports,
		"ImportTable":              s.ImportTable,
		"DescribeImport":           s.DescribeImport,
		"ListImports":              s.ListImports,
	}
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
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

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
		proj, ok := parseProjectionOrWriteError(w, ka.ProjectionExpression, ka.ExpressionAttributeNames)
		if !ok {
			return
		}

		projections[tableName] = proj
	}

	responses, err := s.storage.BatchGetItem(r.Context(), req.RequestItems)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	for tableName, proj := range projections {
		if items, ok := responses[tableName]; ok {
			responses[tableName] = proj.projectAll(items)
		}
	}

	writeJSONResponse(w, BatchGetItemResponse{
		Responses:       responses,
		UnprocessedKeys: map[string]KeysAndAttributes{},
	})
}

// DispatchAction routes the request to the appropriate handler based on X-Amz-Target header.
// This method implements the JSONProtocolService interface.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "DynamoDB_20120810.")

	handler, ok := s.actionHandlers()[action]
	if !ok {
		writeDynamoDBError(w, "UnknownOperationException", "The action "+action+" is not valid", http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// convertAttributeUpdates converts legacy AttributeUpdates to UpdateExpression.
func convertAttributeUpdates(req *UpdateItemRequest) {
	if req.ExpressionAttributeNames == nil {
		req.ExpressionAttributeNames = make(map[string]string)
	}

	if req.ExpressionAttributeValues == nil {
		req.ExpressionAttributeValues = make(map[string]AttributeValue)
	}

	var setParts, removeParts, addParts []string

	for attr := range req.AttributeUpdates {
		update := req.AttributeUpdates[attr]
		nameKey := addPlaceholder(req.ExpressionAttributeNames, "#au", attr)

		switch strings.ToUpper(update.Action) {
		case "PUT", "":
			valueKey := addPlaceholder(req.ExpressionAttributeValues, ":au", update.Value)
			setParts = append(setParts, nameKey+" = "+valueKey)
		case updateActionDel:
			removeParts = append(removeParts, nameKey)
		case updateActionAdd:
			valueKey := addPlaceholder(req.ExpressionAttributeValues, ":au", update.Value)
			addParts = append(addParts, nameKey+" "+valueKey)
		}
	}

	var parts []string

	if len(setParts) > 0 {
		parts = append(parts, updateActionSet+" "+strings.Join(setParts, ", "))
	}

	if len(removeParts) > 0 {
		parts = append(parts, updateActionRem+" "+strings.Join(removeParts, ", "))
	}

	if len(addParts) > 0 {
		parts = append(parts, updateActionAdd+" "+strings.Join(addParts, ", "))
	}

	req.UpdateExpression = strings.Join(parts, " ")
}

// UpdateTable applies the requested changes (currently: TableClass) and
// returns the updated table description.
//
// terraform-provider-aws also calls UpdateTable during terraform destroy to
// remove GSIs before deleting the table; fields it doesn't recognize (e.g.
// GlobalSecondaryIndexUpdates) are accepted but not applied, matching the
// previous no-op behavior for that case.
func (s *Service) UpdateTable(w http.ResponseWriter, r *http.Request) {
	var req UpdateTableRequest
	if err := service.ReadJSONRequest(r, &req); err != nil || req.TableName == "" {
		writeDynamoDBError(w, errCodeValidation, "TableName is required", http.StatusBadRequest)

		return
	}

	table, err := s.storage.UpdateTable(r.Context(), &req)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, UpdateTableResponse{
		TableDescription: tableToDescription(table),
	})
}

// ListTagsOfResource returns the tags for a DynamoDB resource.
func (s *Service) ListTagsOfResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsOfResourceRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	tags, err := s.storage.ListTagsOfResource(r.Context(), req.ResourceArn)
	if err != nil {
		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, ListTagsOfResourceResponse{Tags: tags})
}

// TagResource adds tags to a DynamoDB resource.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if err := s.storage.TagResource(r.Context(), req.ResourceArn, req.Tags); err != nil {
		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// UntagResource removes tags from a DynamoDB resource.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if err := s.storage.UntagResource(r.Context(), req.ResourceArn, req.TagKeys); err != nil {
		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// DescribeContinuousBackups reports continuous backups as DISABLED for any
// existing table, returning TableNotFoundException for missing tables to
// match AWS semantics that terraform refresh paths depend on.
func (s *Service) DescribeContinuousBackups(w http.ResponseWriter, r *http.Request) {
	var req DescribeContinuousBackupsRequest
	if err := service.ReadJSONRequest(r, &req); err != nil || req.TableName == "" {
		writeDynamoDBError(w, errCodeValidation, "TableName is required", http.StatusBadRequest)

		return
	}

	desc, err := s.storage.DescribeContinuousBackups(r.Context(), req.TableName)
	if err != nil {
		var tErr *TableError
		if errors.As(err, &tErr) {
			writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

			return
		}

		writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, DescribeContinuousBackupsResponse{
		ContinuousBackupsDescription: *desc,
	})
}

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

	req.KeyConditionExpression = convertKeyConditionsToExpression(
		req.KeyConditions, req.ExpressionAttributeNames, req.ExpressionAttributeValues)
}

// comparisonOperatorFormats maps legacy ComparisonOperator values to
// format strings for KeyConditionExpression conversion.
var comparisonOperatorFormats = map[string]string{
	"EQ":          "%s = %s",
	"LE":          "%s <= %s",
	"LT":          "%s < %s",
	"GE":          "%s >= %s",
	"GT":          "%s > %s",
	"BEGINS_WITH": "begins_with(%s, %s)",
}

// convertKeyConditionsToExpression converts legacy KeyConditions (v1 API) to
// a KeyConditionExpression, adding its placeholders to names and values. An
// attribute name is never written into the expression, where a reserved word
// or a character such as "." would be read as syntax.
// Supported operators: EQ, LE, LT, GE, GT, BEGINS_WITH, BETWEEN.
func convertKeyConditionsToExpression(
	conditions map[string]KeyCondition, names map[string]string, values map[string]AttributeValue,
) string {
	var parts []string

	for attrName := range conditions {
		cond := conditions[attrName]

		if format, ok := comparisonOperatorFormats[cond.ComparisonOperator]; ok {
			if len(cond.AttributeValueList) < 1 {
				continue
			}

			parts = append(parts, fmt.Sprintf(format,
				addPlaceholder(names, "#kc", attrName),
				addPlaceholder(values, ":kcv", cond.AttributeValueList[0])))
		} else if cond.ComparisonOperator == "BETWEEN" && len(cond.AttributeValueList) >= 2 {
			parts = append(parts, fmt.Sprintf("%s BETWEEN %s AND %s",
				addPlaceholder(names, "#kc", attrName),
				addPlaceholder(values, ":kcv", cond.AttributeValueList[0]),
				addPlaceholder(values, ":kcv", cond.AttributeValueList[1])))
		}
	}

	return strings.Join(parts, " AND ")
}
