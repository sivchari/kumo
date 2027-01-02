package kinesis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

const (
	contentTypeJSON = "application/x-amz-json-1.1"

	millisPerSecond = 1000
)

// timestamp is a point in time in milliseconds since the Unix epoch, which JSON
// carries as seconds with a fraction.
type timestamp int64

func newTimestamp(t time.Time) timestamp {
	return timestamp(t.UnixMilli())
}

// seconds returns the timestamp in seconds since the Unix epoch.
func (t timestamp) seconds() float64 {
	return float64(t) / millisPerSecond
}

// MarshalJSON implements json.Marshaler.
func (t timestamp) MarshalJSON() ([]byte, error) {
	return strconv.AppendFloat(nil, t.seconds(), 'f', 3, 64), nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (t *timestamp) UnmarshalJSON(data []byte) error {
	seconds, err := strconv.ParseFloat(string(data), 64)
	if err != nil {
		return fmt.Errorf("invalid timestamp: %w", err)
	}

	*t = timestamp(math.Round(seconds * millisPerSecond))

	return nil
}

// decodeRequest reads the request body into v. An empty body leaves v as it is.
func decodeRequest(r *http.Request, v any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("failed to read request body: %w", err)
	}

	if len(body) == 0 {
		return nil
	}

	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("failed to decode request body: %w", err)
	}

	return nil
}

// serve decodes the request of an operation, runs it and writes its response or
// its error.
func serve[Req, Resp any](w http.ResponseWriter, r *http.Request, operation func(context.Context, *Req) (*Resp, error)) {
	var req Req
	if err := decodeRequest(r, &req); err != nil {
		writeError(w, errValidation, "Invalid request body", http.StatusBadRequest)

		return
	}

	resp, err := operation(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, http.StatusOK, resp)
}

// writeResponse writes a response body.
func writeResponse(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", contentTypeJSON)
	w.Header().Set("X-Amzn-Requestid", uuid.New().String())
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	writeResponse(w, status, ErrorResponse{Type: code, Message: message})
}

// handleError writes the response for an error of an operation. Every error the
// caller caused is a 400, as on AWS.
func handleError(w http.ResponseWriter, err error) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		writeError(w, svcErr.Code, svcErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "InternalServiceError", err.Error(), http.StatusInternalServerError)
}
