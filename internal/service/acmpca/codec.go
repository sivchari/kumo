package acmpca

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Wire constants of the two protocols AWS Private CA speaks: AWS JSON 1.1,
// which older SDKs use, and Smithy RPC v2 CBOR, which recent SDKs prefer.
const (
	contentTypeCBOR   = "application/cbor"
	smithyProtocolKey = "Smithy-Protocol"
	smithyProtocolV2  = "rpc-v2-cbor"
	requestIDHeader   = "X-Amzn-Requestid"
	errorTypeField    = "__type"
	errorMessageField = "message"
)

// wireProtocol identifies how a request is encoded.
type wireProtocol int

const (
	protocolJSON wireProtocol = iota
	protocolCBOR
)

// protocolOf reports the protocol r arrived over.
func protocolOf(r *http.Request) wireProtocol {
	if r.Header.Get(smithyProtocolKey) == smithyProtocolV2 || strings.HasPrefix(r.Header.Get("Content-Type"), contentTypeCBOR) {
		return protocolCBOR
	}

	return protocolJSON
}

// jsonDecMode decodes CBOR into untyped values with string-keyed maps so the
// result can be encoded as JSON.
var jsonDecMode = mustDecMode(&cbor.DecOptions{DefaultMapType: reflect.TypeOf(map[string]any{})})

// mustDecMode builds a decode mode from options that are valid by construction.
func mustDecMode(opts *cbor.DecOptions) cbor.DecMode {
	mode, err := opts.DecMode()
	if err != nil {
		panic(fmt.Errorf("acmpca: invalid CBOR decode options: %w", err))
	}

	return mode
}

// decodeRequest decodes the body of r into v.
//
// A JSON body is converted to CBOR and decoded by the CBOR library so that a
// single set of struct tags drives both protocols.
func decodeRequest(r *http.Request, protocol wireProtocol, v any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("failed to read request body: %w", err)
	}

	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}

	if protocol == protocolJSON {
		body, err = jsonToCBOR(body)
		if err != nil {
			return err
		}
	}

	if err := cbor.Unmarshal(body, v); err != nil {
		return fmt.Errorf("failed to decode request: %w", err)
	}

	return nil
}

// jsonToCBOR re-encodes a JSON document as CBOR.
func jsonToCBOR(data []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var tree any
	if err := dec.Decode(&tree); err != nil {
		return nil, fmt.Errorf("invalid JSON request: %w", err)
	}

	tree, err := numbersToNative(tree)
	if err != nil {
		return nil, err
	}

	out, err := cbor.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("failed to re-encode request: %w", err)
	}

	return out, nil
}

// numbersToNative replaces every json.Number in v with an int64 or float64.
func numbersToNative(v any) (any, error) {
	switch val := v.(type) {
	case json.Number:
		if i, err := val.Int64(); err == nil {
			return i, nil
		}

		f, err := val.Float64()
		if err != nil {
			return nil, fmt.Errorf("invalid number %q: %w", val.String(), err)
		}

		return f, nil
	case map[string]any:
		for k, item := range val {
			converted, err := numbersToNative(item)
			if err != nil {
				return nil, err
			}

			val[k] = converted
		}
	case []any:
		for i, item := range val {
			converted, err := numbersToNative(item)
			if err != nil {
				return nil, err
			}

			val[i] = converted
		}
	}

	return v, nil
}

// writeResponse writes v as the successful response of protocol.
func writeResponse(w http.ResponseWriter, protocol wireProtocol, v any) {
	body, err := encodeResponse(protocol, v)
	if err != nil {
		writeError(w, protocol, errInternalFailure, "failed to encode response", http.StatusInternalServerError)

		return
	}

	writeBody(w, protocol, http.StatusOK, body)
}

// encodeResponse encodes v for protocol.
func encodeResponse(protocol wireProtocol, v any) ([]byte, error) {
	encoded, err := cbor.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to encode response: %w", err)
	}

	if protocol == protocolCBOR {
		return encoded, nil
	}

	return cborToJSON(encoded)
}

// cborToJSON re-encodes a CBOR document as JSON, with timestamps as epoch
// seconds.
func cborToJSON(data []byte) ([]byte, error) {
	var tree any
	if err := jsonDecMode.Unmarshal(data, &tree); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	out, err := json.Marshal(timesToEpoch(tree))
	if err != nil {
		return nil, fmt.Errorf("failed to encode response: %w", err)
	}

	return out, nil
}

// timesToEpoch replaces every time.Time in v with epoch seconds.
func timesToEpoch(v any) any {
	switch val := v.(type) {
	case time.Time:
		return Timestamp(val).epochSeconds()
	case map[string]any:
		for k, item := range val {
			val[k] = timesToEpoch(item)
		}
	case []any:
		for i, item := range val {
			val[i] = timesToEpoch(item)
		}
	}

	return v
}

// writeBody writes an encoded response of protocol.
func writeBody(w http.ResponseWriter, protocol wireProtocol, status int, body []byte) {
	if protocol == protocolCBOR {
		w.Header().Set("Content-Type", contentTypeCBOR)
		w.Header().Set(smithyProtocolKey, smithyProtocolV2)
	} else {
		w.Header().Set("Content-Type", service.ContentTypeAmzJSON11)
	}

	w.Header().Set(requestIDHeader, uuid.New().String())
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// writeError writes an error response of protocol.
func writeError(w http.ResponseWriter, protocol wireProtocol, code, message string, status int) {
	if protocol == protocolJSON {
		service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)

		return
	}

	body, err := cbor.Marshal(map[string]string{errorTypeField: code, errorMessageField: message})
	if err != nil {
		body = nil
	}

	writeBody(w, protocol, status, body)
}

// writeStorageError writes err, which storage returned, as an error response.
func writeStorageError(w http.ResponseWriter, protocol wireProtocol, err error) {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		writeError(w, protocol, apiErr.Code, apiErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, protocol, errInternalFailure, "Internal server error", http.StatusInternalServerError)
}

// serve decodes the request of r into an I, runs op and writes its O.
func serve[I, O any](w http.ResponseWriter, r *http.Request, op func(context.Context, *I) (*O, error)) {
	protocol := protocolOf(r)

	var in I
	if err := decodeRequest(r, protocol, &in); err != nil {
		writeError(w, protocol, errSerialization, "Invalid request body", http.StatusBadRequest)

		return
	}

	out, err := op(r.Context(), &in)
	if err != nil {
		writeStorageError(w, protocol, err)

		return
	}

	writeResponse(w, protocol, out)
}
