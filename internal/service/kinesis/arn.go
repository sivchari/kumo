package kinesis

import (
	"regexp"

	"github.com/sivchari/kumo/internal/service"
)

// streamARNPattern is the form of a stream ARN, capturing the account and the
// stream name.
var streamARNPattern = regexp.MustCompile(`^arn:aws[a-z-]*:kinesis:[a-z0-9-]+:([0-9]{12}):stream/([a-zA-Z0-9_.-]{1,128})$`)

// resolveStreamName returns the stream that a request names by its name, its
// ARN or both. The region of the ARN is not compared: kumo holds the streams of
// all regions together.
func resolveStreamName(name, arn string) (string, error) {
	if arn == "" {
		if name == "" {
			return "", &ServiceError{Code: errInvalidArgument, Message: "Either StreamName or StreamARN is required"}
		}

		return name, nil
	}

	match := streamARNPattern.FindStringSubmatch(arn)
	if match == nil {
		return "", &ServiceError{Code: errInvalidArgument, Message: "Invalid ARN: " + arn}
	}

	if match[1] != service.AccountID() {
		return "", &ServiceError{Code: errResourceNotFound, Message: msgStreamNotFound}
	}

	if name != "" && name != match[2] {
		return "", &ServiceError{Code: errInvalidArgument, Message: "StreamName and StreamARN name different streams"}
	}

	return match[2], nil
}
