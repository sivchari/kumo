package ses

import (
	"encoding/xml"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/sesv2"
)

// errorCodes are the codes of SES v1 for what the shared store refuses about
// one kind of record.
type errorCodes struct {
	notFound, alreadyExists string
}

// writeResult answers action with result, a struct whose XMLName names the
// result element.
func writeResult(w http.ResponseWriter, action string, result any) {
	writeXMLResponse(w, xmlResponse{
		XMLName:          xml.Name{Local: action + "Response"},
		Xmlns:            sesXMLNS,
		Result:           result,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// writeEmptyResult answers an action whose result has no fields.
func writeEmptyResult(w http.ResponseWriter, action string) {
	writeResult(w, action, xmlEmptyResult{XMLName: xml.Name{Local: action + "Result"}})
}

// writeStorageError answers an error of the shared store with the codes of
// SES v1.
func writeStorageError(w http.ResponseWriter, err error, codes errorCodes) {
	var refused *Error
	if !errors.As(err, &refused) {
		writeError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)

		return
	}

	code := refused.Code

	switch refused.Code {
	case sesv2.CodeNotFound:
		code = codes.notFound
	case sesv2.CodeAlreadyExists:
		code = codes.alreadyExists
	case sesv2.CodeBadRequest:
		code = errInvalidParameter
	}

	writeError(w, code, refused.Message, http.StatusBadRequest)
}
