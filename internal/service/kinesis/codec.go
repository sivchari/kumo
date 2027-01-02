package kinesis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/google/uuid"
)

const (
	contentTypeJSON = "application/x-amz-json-1.1"
	// contentTypeCBOR is what the AWS SDK for Java, and the Kinesis Client and
	// Producer Libraries built on it, send unless CBOR is switched off.
	contentTypeCBOR = "application/x-amz-cbor-1.1"

	// epochTimeTag marks a CBOR number as an epoch-based date and time.
	epochTimeTag = 1

	millisPerSecond = 1000
)

// cborEncoding writes empty lists and maps as such, as the JSON responses do.
var cborEncoding = newCBOREncoding()

func newCBOREncoding() cbor.EncMode {
	mode, err := cbor.EncOptions{NilContainers: cbor.NilContainerAsEmpty}.EncMode()
	if err != nil {
		panic(fmt.Sprintf("kinesis: invalid CBOR encoding options: %v", err))
	}

	return mode
}

// timestamp is a point in time in milliseconds since the Unix epoch. JSON
// carries it as seconds with a fraction, and CBOR as tag 1 around whole
// milliseconds, which is how the AWS SDKs read and write it there.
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

// MarshalCBOR implements cbor.Marshaler.
func (t timestamp) MarshalCBOR() ([]byte, error) {
	data, err := cbor.Marshal(cbor.Tag{Number: epochTimeTag, Content: int64(t)})
	if err != nil {
		return nil, fmt.Errorf("failed to encode timestamp: %w", err)
	}

	return data, nil
}

// UnmarshalCBOR implements cbor.Unmarshaler, taking the number with or without
// its tag.
func (t *timestamp) UnmarshalCBOR(data []byte) error {
	var tag cbor.RawTag
	if cbor.Unmarshal(data, &tag) == nil {
		data = tag.Content
	}

	var millis float64
	if err := cbor.Unmarshal(data, &millis); err != nil {
		return fmt.Errorf("invalid timestamp: %w", err)
	}

	*t = timestamp(math.Round(millis))

	return nil
}

// isCBOR reports whether the request is in CBOR, which its response then is
// too.
func isCBOR(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))

	return err == nil && mediaType == contentTypeCBOR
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

	unmarshal := json.Unmarshal
	if isCBOR(r) {
		unmarshal = cbor.Unmarshal
	}

	if err := unmarshal(body, v); err != nil {
		return fmt.Errorf("failed to decode request body: %w", err)
	}

	return nil
}

// serve decodes the request of an operation, runs it and writes its response or
// its error in the format of the request.
func serve[Req, Resp any](w http.ResponseWriter, r *http.Request, operation func(context.Context, *Req) (*Resp, error)) {
	var req Req
	if err := decodeRequest(r, &req); err != nil {
		writeError(w, r, errValidation, "Invalid request body", http.StatusBadRequest)

		return
	}

	resp, err := operation(r.Context(), &req)
	if err != nil {
		handleError(w, r, err)

		return
	}

	writeResponse(w, r, http.StatusOK, resp)
}

// writeResponse writes a response body in the format of the request.
func writeResponse(w http.ResponseWriter, r *http.Request, status int, body any) {
	contentType, marshal := contentTypeJSON, json.Marshal
	if isCBOR(r) {
		contentType, marshal = contentTypeCBOR, cborEncoding.Marshal
	}

	data, err := marshal(body)
	if err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Amzn-Requestid", uuid.New().String())
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, r *http.Request, code, message string, status int) {
	writeResponse(w, r, status, ErrorResponse{Type: code, Message: message})
}

// handleError writes the response for an error of an operation. Every error the
// caller caused is a 400, as on AWS.
func handleError(w http.ResponseWriter, r *http.Request, err error) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		writeError(w, r, svcErr.Code, svcErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, r, "InternalServiceError", err.Error(), http.StatusInternalServerError)
}
