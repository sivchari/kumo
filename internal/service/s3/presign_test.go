package s3

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// TestValidatePresignedURL_Parameters covers the query parameters that S3
// refuses whatever the time is. Expiry itself is covered by the integration
// tests.
func TestValidatePresignedURL_Parameters(t *testing.T) {
	t.Parallel()

	const (
		date      = "X-Amz-Date"
		expires   = "X-Amz-Expires"
		validDate = "20000101T000000Z"
	)

	for message, query := range map[string]url.Values{
		"X-Amz-Date must be in the ISO8601 Long Format":  {expires: {"60"}},
		"X-Amz-Expires must be provided":                 {date: {validDate}},
		"X-Amz-Expires must be a number":                 {date: {validDate}, expires: {"soon"}},
		"X-Amz-Expires must be less than 604800 seconds": {date: {validDate}, expires: {"604801"}},
		"Invalid X-Amz-Date format":                      {date: {"2000-01-01T00:00:00Z"}, expires: {"60"}},
	} {
		query.Set("X-Amz-Signature", "deadbeef")
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bucket/key?"+query.Encode(), http.NoBody)

		err := validatePresignedURL(r)

		var refused *PresignedURLError
		if !errors.As(err, &refused) || refused.Code != errCodeAuthQueryParamsError || refused.Message != message {
			t.Errorf("validatePresignedURL(%v) = %v, want %q", query, err, message)
		}
	}
}
