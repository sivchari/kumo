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

// validateTimeRange reports a startTime or endTime before the epoch.
func validateTimeRange(startTime, endTime *int64) error {
	if startTime != nil && *startTime < 0 {
		return invalidParameter("1 validation error detected: Value at 'startTime' failed to satisfy constraint: Member must have value greater than or equal to 0")
	}

	if endTime != nil && *endTime < 0 {
		return invalidParameter("1 validation error detected: Value at 'endTime' failed to satisfy constraint: Member must have value greater than or equal to 0")
	}

	return nil
}

// maxFilterStreams is how many streams FilterLogEvents can be given by name.
const maxFilterStreams = 100

// validateStreamSelection reports a FilterLogEvents request that names streams
// both ways, or by a list of a length AWS refuses. A nil list is an absent one.
func validateStreamSelection(names []string, prefix string) error {
	if names == nil {
		return nil
	}

	if prefix != "" {
		return invalidParameter("You cannot specify both logStreamNames and logStreamNamePrefix.")
	}

	if len(names) == 0 || len(names) > maxFilterStreams {
		return invalidParameter("1 validation error detected: Value at 'logStreamNames' failed to satisfy constraint: Member must have length between 1 and %d", maxFilterStreams)
	}

	return nil
}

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
