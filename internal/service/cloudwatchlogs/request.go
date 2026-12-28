package cloudwatchlogs

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

const encodingGzip = "gzip"

// requestedLogGroup returns the name of the log group of a request, which gives
// it by name or by identifier but not both. An identifier is a name or an ARN.
func requestedLogGroup(name, identifier string) (string, error) {
	if (name == "") == (identifier == "") {
		return "", invalidParameter("You must include either logGroupName or logGroupIdentifier, but not both.")
	}

	if name != "" {
		return name, nil
	}

	return logGroupNameOf(identifier), nil
}

// logGroupNameOf returns the log group name of an identifier, with or without
// the trailing ":*" of an ARN.
func logGroupNameOf(identifier string) string {
	if !strings.HasPrefix(identifier, "arn:") {
		return identifier
	}

	_, name, found := strings.Cut(identifier, ":log-group:")
	if !found {
		return identifier
	}

	return strings.TrimSuffix(name, ":*")
}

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
