package autoscaling

import "fmt"

// Error codes of the Auto Scaling API.
const (
	codeValidation                = "ValidationError"
	codeAlreadyExists             = "AlreadyExists"
	codeResourceInUse             = "ResourceInUse"
	codeScalingActivityInProgress = "ScalingActivityInProgress"
	codeLimitExceeded             = "LimitExceeded"
	codeInvalidNextToken          = "InvalidNextToken"
	codeInvalidAction             = "InvalidAction"
	codeInternal                  = "InternalFailure"
)

// Error is an Auto Scaling API error.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return fmt.Sprintf("autoscaling: %s: %s", e.Code, e.Message)
}

func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func validationError(format string, args ...any) *Error {
	return newError(codeValidation, format, args...)
}

func groupNotFound(name string) *Error {
	return validationError("AutoScalingGroup name not found - AutoScalingGroup: %s not found", name)
}

func invalidInstanceID(id string) *Error {
	return validationError("Invalid instance ID: %s", id)
}

func required(name string) *Error {
	return validationError("The request must contain the parameter %s", name)
}
