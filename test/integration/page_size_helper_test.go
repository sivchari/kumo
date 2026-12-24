//go:build integration

package integration

import (
	"errors"
	"testing"

	"github.com/aws/smithy-go"
)

// pageSizeRefusal is the code and message of a refused page size, recorded in goldens.
type pageSizeRefusal struct {
	Code    string
	Message string
}

// pageSizeRefusalOf returns the refusal err carries, which must be an API error.
func pageSizeRefusalOf(t *testing.T, err error) pageSizeRefusal {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return pageSizeRefusal{Code: apiErr.ErrorCode(), Message: apiErr.ErrorMessage()}
}
