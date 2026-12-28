package cloudwatchlogs

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"

	"github.com/sivchari/kumo/internal/service"
)

const encodingGzip = "gzip"

// readCompressibleRequest is service.ReadJSONRequest for a request whose body
// may be gzip-compressed, as the CloudWatch agent sends PutLogEvents.
func readCompressibleRequest(r *http.Request, v any) error {
	if r.Header.Get("Content-Encoding") == encodingGzip {
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			return fmt.Errorf("failed to read gzip body: %w", err)
		}

		r.Body = io.NopCloser(zr)
	}

	if err := service.ReadJSONRequest(r, v); err != nil {
		return fmt.Errorf("failed to read request: %w", err)
	}

	return nil
}
