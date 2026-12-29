package rdsapi

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// Dispatch runs the handler in handlers of the action r names, or writes the
// error for an action that has none.
func Dispatch(w http.ResponseWriter, r *http.Request, handlers map[string]http.HandlerFunc) {
	action := actionOf(r)

	handler, ok := handlers[action]
	if !ok {
		WriteError(w, codeInvalidParameterValue, fmt.Sprintf("The action '%s' is not valid", action), http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// actionOf returns the action the dispatcher names in the target of r, or else
// the one in its query string.
func actionOf(r *http.Request) string {
	if target := r.Header.Get("X-Amz-Target"); target != "" {
		if idx := strings.LastIndex(target, "."); idx >= 0 {
			return target[idx+1:]
		}
	}

	return r.URL.Query().Get("Action")
}

// WriteXML writes v as the XML response of a call that succeeded.
func WriteXML(w http.ResponseWriter, v any) {
	writeResponse(w, http.StatusOK, uuid.New().String(), v)
}

// WriteError writes the XML response of a call that failed with code.
func WriteError(w http.ResponseWriter, code, message string, status int) {
	requestID := uuid.New().String()

	writeResponse(w, status, requestID, errorResponse{Code: code, Message: message, RequestID: requestID})
}

// WriteMissingParameter writes the error of a call without the parameter name.
func WriteMissingParameter(w http.ResponseWriter, name string) {
	WriteError(w, codeMissingParameter, missingParameterMessage(name), http.StatusBadRequest)
}

func writeResponse(w http.ResponseWriter, status int, requestID string, v any) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(v)
}

type errorResponse struct {
	XMLName   xml.Name `xml:"ErrorResponse"`
	Code      string   `xml:"Error>Code"`
	Message   string   `xml:"Error>Message"`
	RequestID string   `xml:"RequestId"`
}
