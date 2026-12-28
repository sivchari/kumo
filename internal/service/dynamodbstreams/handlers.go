package dynamodbstreams

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Bounds of the request parameters.
const (
	maxPageLimit            = 100
	minSequenceNumberLength = 21
	maxSequenceNumberLength = 40
)

// DispatchAction routes the request to the appropriate handler based on X-Amz-Target header.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, s.TargetPrefix()+".")

	switch action {
	case "DescribeStream":
		s.DescribeStream(w, r)
	case "GetShardIterator":
		s.GetShardIterator(w, r)
	case "GetRecords":
		s.GetRecords(w, r)
	case "ListStreams":
		s.ListStreams(w, r)
	default:
		writeError(w, "UnknownOperationException", "The action "+action+" is not valid")
	}
}

// DescribeStream handles the DescribeStream action.
func (s *Service) DescribeStream(w http.ResponseWriter, r *http.Request) {
	var req DescribeStreamRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	if req.StreamArn == "" {
		writeError(w, codeValidation, "StreamArn is required")

		return
	}

	// A stream has one shard, so a limit in range changes nothing.
	if _, ok := pageLimit(w, req.Limit); !ok {
		return
	}

	desc, err := s.storage.DescribeStream(req.StreamArn, 0, req.ExclusiveStartShardID)
	if err != nil {
		writeFailure(w, err)

		return
	}

	writeResponse(w, DescribeStreamResponse{
		StreamDescription: *desc,
	})
}

// GetShardIterator handles the GetShardIterator action.
func (s *Service) GetShardIterator(w http.ResponseWriter, r *http.Request) {
	var req GetShardIteratorRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	if req.StreamArn == "" || req.ShardID == "" || req.ShardIteratorType == "" {
		writeError(w, codeValidation, "StreamArn, ShardId, and ShardIteratorType are required")

		return
	}

	iterator, err := s.shardIterator(&req)
	if err != nil {
		writeFailure(w, err)

		return
	}

	writeResponse(w, GetShardIteratorResponse{
		ShardIterator: iterator,
	})
}

// shardIterator asks the storage for the iterator of the request's type, after
// checking the member that type reads its position from.
func (s *Service) shardIterator(req *GetShardIteratorRequest) (string, error) {
	var (
		iterator string
		err      error
	)

	switch req.ShardIteratorType {
	case iteratorAtTimestamp:
		if req.Timestamp == nil {
			return "", invalid("Timestamp is required for " + iteratorAtTimestamp)
		}

		seconds, fraction := math.Modf(*req.Timestamp)
		instant := time.Unix(int64(seconds), int64(fraction*float64(time.Second)))
		iterator, err = s.storage.GetShardIteratorAtTimestamp(req.StreamArn, req.ShardID, instant)
	case iteratorAtSequenceNumber, iteratorAfterSequenceNumber:
		if !isSequenceNumber(req.SequenceNumber) {
			return "", invalid("A valid SequenceNumber is required for " + req.ShardIteratorType)
		}

		fallthrough
	default:
		iterator, err = s.storage.GetShardIterator(req.StreamArn, req.ShardID, req.ShardIteratorType, req.SequenceNumber)
	}

	if err != nil {
		return "", fmt.Errorf("get-shard-iterator failed: %w", err)
	}

	return iterator, nil
}

func isSequenceNumber(s string) bool {
	return len(s) >= minSequenceNumberLength && len(s) <= maxSequenceNumberLength &&
		strings.Trim(s, "0123456789") == ""
}

// GetRecords handles the GetRecords action.
func (s *Service) GetRecords(w http.ResponseWriter, r *http.Request) {
	var req GetRecordsRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	if req.ShardIterator == "" {
		writeError(w, codeValidation, "ShardIterator is required")

		return
	}

	limit, ok := recordLimit(w, req.Limit)
	if !ok {
		return
	}

	records, nextIterator, err := s.storage.GetRecords(req.ShardIterator, limit)
	if err != nil {
		writeFailure(w, err)

		return
	}

	writeResponse(w, GetRecordsResponse{
		Records:           records,
		NextShardIterator: nextIterator,
	})
}

// ListStreams handles the ListStreams action.
func (s *Service) ListStreams(w http.ResponseWriter, r *http.Request) {
	var req ListStreamsRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	limit, ok := pageLimit(w, req.Limit)
	if !ok {
		return
	}

	listed, lastEvaluated := s.storage.ListStreams(req.TableName, req.ExclusiveStartStreamArn, limit)

	// The last page leaves the member out: an empty one would read as a token.
	response := map[string]any{"Streams": listed}
	if lastEvaluated != "" {
		response["LastEvaluatedStreamArn"] = lastEvaluated
	}

	writeResponse(w, response)
}

func decodeRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		writeError(w, "SerializationException", "Failed to parse request body")

		return false
	}

	return true
}

// recordLimit returns the record count GetRecords was asked for, the largest one
// when none is, and refuses one out of range.
func recordLimit(w http.ResponseWriter, limit *int32) (int32, bool) {
	switch {
	case limit == nil:
		return defaultMaxRecords, true
	case *limit < 1:
		writeError(w, codeValidation,
			"1 validation error detected: Value at 'limit' failed to satisfy constraint: Member must have value greater than or equal to 1")

		return 0, false
	case *limit > defaultMaxRecords:
		writeError(w, codeLimitExceeded, fmt.Sprintf("Limit must not be greater than %d", defaultMaxRecords))

		return 0, false
	}

	return *limit, true
}

// pageLimit returns the page size asked for, the largest one when none is, and
// refuses one out of range.
func pageLimit(w http.ResponseWriter, limit *int32) (int, bool) {
	if limit == nil {
		return maxPageLimit, true
	}

	if *limit < 1 || *limit > maxPageLimit {
		writeError(w, codeValidation, "Limit must be between 1 and 100")

		return 0, false
	}

	return int(*limit), true
}

// writeResponse writes a JSON response.
func writeResponse(w http.ResponseWriter, resp any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.0")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

// writeFailure answers a failed request with its own error code.
func writeFailure(w http.ResponseWriter, err error) {
	var refusal *requestError
	if errors.As(err, &refusal) {
		writeError(w, refusal.code, refusal.message)

		return
	}

	writeError(w, "InternalServerError", "Internal server error")
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string) {
	status := http.StatusBadRequest
	if code == "InternalServerError" {
		status = http.StatusInternalServerError
	}

	w.Header().Set("Content-Type", "application/x-amz-json-1.0")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(&ErrorResponse{
		Type:    code,
		Message: message,
	})
}
