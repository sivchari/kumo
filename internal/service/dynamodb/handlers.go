package dynamodb

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON10, v)
}

// parseProjectionOrWriteError parses a ProjectionExpression, writing the
// ValidationException and returning false when it is invalid.
func parseProjectionOrWriteError(w http.ResponseWriter, expression string, exprNames map[string]string) (projection, bool) {
	proj, err := parseProjectionExpression(expression, exprNames)
	if err != nil {
		writeStorageError(w, err)

		return projection{}, false
	}

	return proj, true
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

	if holder, ok := req.(valueHolder); ok {
		if fault := holder.datatypeFault(); fault != "" {
			writeDynamoDBError(w, errCodeValidation, fault, http.StatusBadRequest)

			return false
		}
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
