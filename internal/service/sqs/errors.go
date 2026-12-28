package sqs

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/sivchari/kumo/internal/service"
)

// QueueError represents an SQS queue error.
type QueueError struct {
	// Code is the name of the error in the SQS model.
	Code    string
	Message string

	// EntryMessage, when set, replaces Message where the fault is reported as the
	// result of one entry of a batch.
	EntryMessage string
}

func (e *QueueError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Error codes of SQS.
const (
	errCodeInvalidParameterValue    = "InvalidParameterValue"
	errCodeInvalidAttributeValue    = "InvalidAttributeValue"
	errCodeMissingParameter         = "MissingParameter"
	errCodeQueueDoesNotExist        = "QueueDoesNotExist"
	errCodeQueueNameExists          = "QueueNameExists"
	errCodeReceiptHandleIsInvalid   = "ReceiptHandleIsInvalid"
	errCodeBatchEntryIDsNotDistinct = "BatchEntryIdsNotDistinct"
	errCodeBatchRequestTooLong      = "BatchRequestTooLong"
	errCodeEmptyBatchRequest        = "EmptyBatchRequest"
	errCodeTooManyEntriesInBatch    = "TooManyEntriesInBatchRequest"
	errCodeInvalidBatchEntryID      = "InvalidBatchEntryId"
	errCodeInvalidMessageContents   = "InvalidMessageContents"
	errCodeResourceNotFound         = "ResourceNotFoundException"
	errCodeInternalError            = "InternalError"
)

const messageInternalError = "Internal server error"

// The SQS model marks the service awsQueryCompatible: the body names the error
// as the model does, which SDKs match their typed errors on, and the header
// carries the code SQS answered with before it spoke JSON, which SDKs report as
// the error's code.
const (
	headerQueryError        = "x-amzn-query-error"
	queryErrorSenderFault   = ";Sender"
	errorShapeNamespace     = "com.amazonaws.sqs#"
	queryErrorCodeNamespace = "AWS.SimpleQueueService."
)

// queryErrorCodes holds the code SQS answered with before it spoke JSON, for the
// errors where it differs from the name in the model.
var queryErrorCodes = map[string]string{
	errCodeQueueDoesNotExist:        queryErrorCodeNamespace + "NonExistentQueue",
	errCodeQueueNameExists:          "QueueAlreadyExists",
	errCodeBatchEntryIDsNotDistinct: queryErrorCodeNamespace + errCodeBatchEntryIDsNotDistinct,
	errCodeBatchRequestTooLong:      queryErrorCodeNamespace + errCodeBatchRequestTooLong,
	errCodeEmptyBatchRequest:        queryErrorCodeNamespace + errCodeEmptyBatchRequest,
	errCodeTooManyEntriesInBatch:    queryErrorCodeNamespace + errCodeTooManyEntriesInBatch,
	errCodeInvalidBatchEntryID:      queryErrorCodeNamespace + errCodeInvalidBatchEntryID,
}

// Common errors.
var (
	ErrQueueDoesNotExist    = &QueueError{Code: errCodeQueueDoesNotExist, Message: "The specified queue does not exist"}
	ErrReceiptHandleInvalid = &QueueError{Code: errCodeReceiptHandleIsInvalid, Message: "The receipt handle is not valid"}
)

// writeSQSError writes an SQS error response in JSON format.
func writeSQSError(w http.ResponseWriter, code, message string, status int) {
	if queryCode, ok := queryErrorCodes[code]; ok {
		w.Header().Set(headerQueryError, queryCode+queryErrorSenderFault)

		code = errorShapeNamespace + code
	}

	service.WriteJSONError(w, service.ContentTypeAmzJSON10, code, message, status)
}

// writeStorageError answers for an error of the storage: a QueueError is the
// caller's fault, and anything else the server's.
func writeStorageError(w http.ResponseWriter, err error) {
	var qErr *QueueError
	if errors.As(err, &qErr) {
		writeSQSError(w, qErr.Code, qErr.Message, http.StatusBadRequest)

		return
	}

	writeSQSError(w, errCodeInternalError, messageInternalError, http.StatusInternalServerError)
}
