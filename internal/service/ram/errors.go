package ram

import (
	"fmt"
	"net/http"
)

// Error codes of the AWS RAM API.
const (
	errIdempotentParameterMismatch = "IdempotentParameterMismatchException"
	errInvalidClientToken          = "InvalidClientTokenException"
	errInvalidNextToken            = "InvalidNextTokenException"
	errInvalidParameter            = "InvalidParameterException"
	errInvalidResourceType         = "InvalidResourceTypeException"
	errInvalidStateTransition      = "InvalidStateTransitionException"
	errMalformedArn                = "MalformedArnException"
	errOperationNotPermitted       = "OperationNotPermittedException"
	errResourceArnNotFound         = "ResourceArnNotFoundException"
	errTagLimitExceeded            = "TagLimitExceededException"
	errTagPolicyViolation          = "TagPolicyViolationException"
	errUnknownResource             = "UnknownResourceException"
)

// Error is an AWS RAM API error. Every one is a client error.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return "ram: " + e.Code + ": " + e.Message
}

// status returns the HTTP status of the error; RAM answers client errors with
// 400, including those about unknown resources.
func (e *Error) status() int {
	return http.StatusBadRequest
}

func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}
