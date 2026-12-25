package kinesis

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	// maxRequestedPageSize is the largest Limit or MaxResults a request may name.
	maxRequestedPageSize = 10000

	// shardPageTokenLifetime is how long a ListShards NextToken can be used.
	shardPageTokenLifetime = 300 * time.Second
)

// shardPageToken is what a ListShards NextToken carries: the stream being
// listed, the shard the next page follows, and when the token was issued.
type shardPageToken struct {
	Stream string    `json:"stream"`
	After  string    `json:"after"`
	Issued time.Time `json:"issued"`
}

// requestedPageSize returns the page size a request names, or zero when it names
// none. member is the request member it came from.
func requestedPageSize(member string, value *int32) (int32, error) {
	if value == nil {
		return 0, nil
	}

	if *value < 1 || *value > maxRequestedPageSize {
		return 0, &ServiceError{
			Code:    errInvalidArgument,
			Message: fmt.Sprintf("%s must be between 1 and %d", member, maxRequestedPageSize),
		}
	}

	return *value, nil
}

func (t shardPageToken) encode() (string, error) {
	data, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("failed to encode next token: %w", err)
	}

	return base64.URLEncoding.EncodeToString(data), nil
}

// decodeShardPageToken reads a NextToken, rejecting one that was never issued
// or whose lifetime has passed.
func decodeShardPageToken(token string, now time.Time) (shardPageToken, error) {
	var decoded shardPageToken

	data, err := base64.URLEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(data, &decoded) != nil || decoded.Stream == "" {
		return shardPageToken{}, &ServiceError{Code: errInvalidArgument, Message: "Invalid NextToken"}
	}

	if now.Sub(decoded.Issued) > shardPageTokenLifetime {
		return shardPageToken{}, &ServiceError{Code: errExpiredNextToken, Message: "The NextToken has expired"}
	}

	return decoded, nil
}

// shardPosition returns where a ListShards request starts: the stream it lists
// and the shard ID its page follows. A NextToken names both, so a request that
// carries one must not name either itself.
func shardPosition(req *ListShardsRequest, now time.Time) (shardPageToken, error) {
	streamName := req.StreamName
	if streamName == "" && req.StreamARN != "" {
		streamName = req.StreamARN[strings.LastIndex(req.StreamARN, "/")+1:]
	}

	if req.NextToken == "" {
		return shardPageToken{Stream: streamName, After: req.ExclusiveStartShardID}, nil
	}

	if req.StreamName != "" || req.ExclusiveStartShardID != "" || req.StreamCreationTimestamp != 0 {
		return shardPageToken{}, &ServiceError{
			Code:    errInvalidArgument,
			Message: "NextToken cannot be used with StreamName, ExclusiveStartShardId or StreamCreationTimestamp",
		}
	}

	token, err := decodeShardPageToken(req.NextToken, now)
	if err != nil {
		return shardPageToken{}, err
	}

	if streamName != "" && streamName != token.Stream {
		return shardPageToken{}, &ServiceError{Code: errInvalidArgument, Message: "NextToken belongs to another stream"}
	}

	return token, nil
}
