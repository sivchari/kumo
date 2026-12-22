package acmpca

import "fmt"

// Exception names returned by the AWS Private CA API.
const (
	errCertificateMismatch  = "CertificateMismatchException"
	errInvalidArgs          = "InvalidArgsException"
	errInvalidArn           = "InvalidArnException"
	errInvalidNextToken     = "InvalidNextTokenException"
	errInvalidPolicy        = "InvalidPolicyException"
	errInvalidRequest       = "InvalidRequestException"
	errInvalidState         = "InvalidStateException"
	errInvalidTag           = "InvalidTagException"
	errLimitExceeded        = "LimitExceededException"
	errMalformedCertificate = "MalformedCertificateException"
	errMalformedCSR         = "MalformedCSRException"
	errPermissionExists     = "PermissionAlreadyExistsException"
	errRequestAlreadyDone   = "RequestAlreadyProcessedException"
	errRequestFailed        = "RequestFailedException"
	errResourceNotFound     = "ResourceNotFoundException"
	errTooManyTags          = "TooManyTagsException"

	// errSerialization and errUnknownOperation are the protocol-level errors
	// of a request that cannot be parsed and of an operation the service does
	// not implement.
	errSerialization    = "SerializationException"
	errUnknownOperation = "UnknownOperationException"
	errInternalFailure  = "InternalFailure"
)

// newError returns an AWS Private CA error with the given exception name.
func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// caNotFound is the error for an ARN that names no CA.
func caNotFound(arn string) *Error {
	return newError(errResourceNotFound, "Could not find certificate authority with ARN: %s", arn)
}
