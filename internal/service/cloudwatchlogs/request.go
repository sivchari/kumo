package cloudwatchlogs

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

const (
	encodingGzip = "gzip"
	// maxDecompressedBytes bounds what a compressed body can hold. A batch at
	// the PutLogEvents limits is smaller even with every byte escaped.
	maxDecompressedBytes = 10 << 20
)

// maxGroupFilterLength bounds logGroupNamePrefix and logGroupNamePattern.
const maxGroupFilterLength = 512

// groupNamePattern is what logGroupNamePattern can hold. The prefix is not held
// to it, as CreateLogGroup is not either.
var groupNamePattern = regexp.MustCompile(`^[.\-_/#A-Za-z0-9]*$`)

// validateGroupNameFilter reports the name filters of a DescribeLogGroups
// request that AWS refuses.
func validateGroupNameFilter(prefix, pattern string) error {
	if prefix != "" && pattern != "" {
		return invalidParameter("LogGroup name prefix and LogGroup name pattern are mutually exclusive parameters.")
	}

	if len(prefix) > maxGroupFilterLength {
		return invalidParameter("1 validation error detected: Value at 'logGroupNamePrefix' failed to satisfy constraint: Member must have length less than or equal to %d", maxGroupFilterLength)
	}

	if len(pattern) > maxGroupFilterLength || !groupNamePattern.MatchString(pattern) {
		return invalidParameter("1 validation error detected: Value at 'logGroupNamePattern' failed to satisfy constraint: Member must have length less than or equal to %d and satisfy regular expression pattern: [\\.\\-_/#A-Za-z0-9]*", maxGroupFilterLength)
	}

	return nil
}

// maxGroupIdentifiers is how many log groups DescribeLogGroups can be asked for.
const maxGroupIdentifiers = 50

// validateGroupIdentifiers reports a logGroupIdentifiers list that AWS refuses:
// one of a length out of range, or beside another filter. A nil list is an
// absent one.
func validateGroupIdentifiers(req *DescribeLogGroupsRequest) error {
	if req.LogGroupIdentifiers == nil {
		return nil
	}

	if req.LogGroupNamePrefix != "" || req.LogGroupNamePattern != "" || req.LogGroupClass != "" {
		return invalidParameter("logGroupIdentifiers cannot be specified with another filter than includeLinkedAccounts.")
	}

	if len(req.LogGroupIdentifiers) == 0 || len(req.LogGroupIdentifiers) > maxGroupIdentifiers {
		return invalidParameter("1 validation error detected: Value at 'logGroupIdentifiers' failed to satisfy constraint: Member must have length between 1 and %d", maxGroupIdentifiers)
	}

	return nil
}

// orderByLogStreamName is the default orderBy of DescribeLogStreams.
const orderByLogStreamName = "LogStreamName"

// validateStreamOrder reports an orderBy of DescribeLogStreams that AWS refuses.
func validateStreamOrder(orderBy, prefix string) error {
	switch orderBy {
	case "", orderByLogStreamName:
		return nil
	case orderByLastEventTime:
		if prefix != "" {
			return invalidParameter("Cannot order by LastEventTime with a logStreamNamePrefix.")
		}

		return nil
	default:
		return invalidParameter("1 validation error detected: Value at 'orderBy' failed to satisfy constraint: Member must satisfy enum value set: [%s, %s]", orderByLogStreamName, orderByLastEventTime)
	}
}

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

		r.Body = http.MaxBytesReader(nil, io.NopCloser(zr), maxDecompressedBytes)
	}

	if err := service.ReadJSONRequest(r, v); err != nil {
		return fmt.Errorf("failed to read request: %w", err)
	}

	return nil
}
