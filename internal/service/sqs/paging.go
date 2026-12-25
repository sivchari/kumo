package sqs

import (
	"encoding/base64"
	"fmt"
	"path"
	"sort"
	"strings"
)

const (
	// maxListQueuesResults is the largest MaxResults of ListQueues, and the
	// number of queues returned when a request sets none.
	maxListQueuesResults = 1000

	// queueTokenPrefix tags the opaque ListQueues NextToken.
	queueTokenPrefix = "queues/1/"
)

// pageQueueURLs returns the page of urls, which must be in queue name order,
// that a ListQueues request selects, and the NextToken for the rest. Only a
// request that sets MaxResults is given a token.
//
// A token resumes after the queue name it holds, so deleting that queue between
// pages does not invalidate it.
func pageQueueURLs(urls []string, req *ListQueuesRequest) ([]string, string, *QueueError) {
	limit := maxListQueuesResults

	if req.MaxResults != nil {
		limit = *req.MaxResults
		if limit < 1 || limit > maxListQueuesResults {
			return nil, "", &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: fmt.Sprintf("Value %d for parameter MaxResults is invalid. Reason: must be between 1 and %d.", limit, maxListQueuesResults),
			}
		}
	}

	start := 0

	if req.NextToken != "" {
		after, ok := decodeQueueToken(req.NextToken)
		if !ok {
			return nil, "", &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: "Value for parameter NextToken is invalid.",
			}
		}

		start = sort.Search(len(urls), func(i int) bool { return path.Base(urls[i]) > after })
	}

	end := min(start+limit, len(urls))
	if req.MaxResults == nil || end == len(urls) {
		return urls[start:end], "", nil
	}

	return urls[start:end], base64.RawURLEncoding.EncodeToString([]byte(queueTokenPrefix + path.Base(urls[end-1]))), nil
}

// decodeQueueToken returns the queue name a NextToken resumes after.
func decodeQueueToken(token string) (string, bool) {
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", false
	}

	name, ok := strings.CutPrefix(string(decoded), queueTokenPrefix)

	return name, ok && name != ""
}
