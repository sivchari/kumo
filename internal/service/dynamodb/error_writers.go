package dynamodb

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// writeDynamoDBError writes a DynamoDB error response in JSON format.
func writeDynamoDBError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON10, code, message, status)
}

// writeStorageError writes a storage failure: a coded DynamoDB error as a 400
// and anything else as an internal server error.
func writeStorageError(w http.ResponseWriter, err error) {
	if tErr, ok := errors.AsType[*TableError](err); ok {
		writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

		return
	}

	writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)
}

// writeSingleWriteError writes the failure of a PutItem, UpdateItem or
// DeleteItem. item is the existing item that a failed condition reports, if the
// request asked for it.
func writeSingleWriteError(w http.ResponseWriter, err error, item Item) {
	tErr, ok := errors.AsType[*TableError](err)

	switch {
	case !ok:
		writeStorageError(w, err)
	case tErr.Code == ErrCodeConditionalCheckFailed && item != nil:
		writeConditionalCheckFailedError(w, tErr.Message, item)
	default:
		writeDynamoDBError(w, tErr.Code, singleWriteMessage(tErr.Message), http.StatusBadRequest)
	}
}

// writeConditionalCheckFailedError writes a ConditionalCheckFailedException
// that carries the existing item, as DynamoDB does for a write that set
// ReturnValuesOnConditionCheckFailure to ALL_OLD.
func writeConditionalCheckFailedError(w http.ResponseWriter, message string, item Item) {
	writeErrorDocument(w, ConditionalCheckFailedResponse{
		Type:    ErrCodeConditionalCheckFailed,
		Message: message,
		Item:    item,
	})
}

// writeTransactionCanceled answers a cancelled transaction, which carries the
// reason of each action beside the message.
func writeTransactionCanceled(w http.ResponseWriter, message string, reasons []CancellationReason) {
	writeErrorDocument(w, TransactionCanceledResponse{
		Type:                errCodeTransactionCanceled,
		Message:             message,
		CancellationReasons: reasons,
	})
}

// writeErrorDocument writes a refusal that has members beyond its code and
// message.
func writeErrorDocument(w http.ResponseWriter, document any) {
	w.Header().Set("Content-Type", service.ContentTypeAmzJSON10)
	w.Header().Set("X-Amzn-Requestid", uuid.New().String())
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(document)
}
