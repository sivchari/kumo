package apigatewayv2

import (
	"encoding/json"
	"fmt"
	"io"
)

// patchedFields are the members a PATCH body names. It is nil for a request
// that was not read from a body, whose zero values change nothing.
type patchedFields map[string]bool

// decodePatch reads a PATCH body into req and returns the members it names. A
// member of null counts as left out.
func decodePatch(body io.Reader, req any) (patchedFields, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("apigatewayv2: read patch: %w", err)
	}

	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return nil, fmt.Errorf("apigatewayv2: decode patch: %w", err)
	}

	if err := json.Unmarshal(data, req); err != nil {
		return nil, fmt.Errorf("apigatewayv2: decode patch: %w", err)
	}

	fields := make(patchedFields, len(members))

	for name, value := range members {
		if string(value) != "null" {
			fields[name] = true
		}
	}

	return fields, nil
}

// merge sets *dst to v if the request changes the member called name.
func merge[T comparable](fields patchedFields, name string, dst *T, v T) {
	var zero T

	changes := fields[name]
	if fields == nil {
		changes = v != zero
	}

	if changes {
		*dst = v
	}
}
