package lambda

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/eventpattern"
)

// invocationRecordVersion is the version of what a destination is sent.
const invocationRecordVersion = "1.0"

// isoMillis is the format of the times in an invocation record.
const isoMillis = "2006-01-02T15:04:05.000Z"

// event returns the event that gives batch to the function.
func (r *shardReader) event(ctx context.Context, batch []StreamRecord) []byte {
	var region string
	if parsed, err := arn.Parse(r.stream.ARN); err == nil {
		region = parsed.Region
	}

	role := r.poller.functionRole(ctx, r.mapping.FunctionArn)
	event := kinesisEvent{Records: make([]kinesisEventRecord, len(batch))}

	for i := range batch {
		record := &batch[i]
		event.Records[i] = kinesisEventRecord{
			Kinesis:           eventData(record),
			EventSource:       "aws:kinesis",
			EventVersion:      "1.0",
			EventID:           r.shardID + ":" + record.SequenceNumber,
			EventName:         "aws:kinesis:record",
			InvokeIdentityArn: role,
			AWSRegion:         region,
			EventSourceARN:    r.mapping.EventSourceArn,
		}
	}

	// Strings, numbers and bytes always encode.
	body, _ := json.Marshal(event)

	return body
}

func eventData(record *StreamRecord) kinesisEventData {
	return kinesisEventData{
		KinesisSchemaVersion:        "1.0",
		PartitionKey:                record.PartitionKey,
		SequenceNumber:              record.SequenceNumber,
		Data:                        record.Data,
		ApproximateArrivalTimestamp: float64(record.ArrivedAt.UnixMilli()) / 1000,
	}
}

// matching returns the records that pass the filters of the mapping: all of
// them if it has none, else those that match one.
// https://docs.aws.amazon.com/lambda/latest/dg/with-kinesis-filtering.html
func (r *shardReader) matching(records []StreamRecord) []StreamRecord {
	if r.mapping.FilterCriteria == nil {
		return records
	}

	var patterns []eventpattern.Pattern

	for _, filter := range r.mapping.FilterCriteria.Filters {
		if pattern := eventpattern.Decode([]byte(filter.Pattern)); pattern != nil {
			patterns = append(patterns, eventpattern.Compile(pattern))
		}
	}

	var matched []StreamRecord

	for i := range records {
		document := filterDocument(&records[i])

		for _, pattern := range patterns {
			if pattern.Matches(document) {
				matched = append(matched, records[i])

				break
			}
		}
	}

	return matched
}

// filterDocument returns what a filter pattern is matched against: what an
// event says of a record, with its data decoded. Data that is not JSON matches
// no pattern that looks into it.
func filterDocument(record *StreamRecord) map[string]any {
	document := struct {
		kinesisEventData

		Data any `json:"data"`
	}{kinesisEventData: eventData(record), Data: string(record.Data)}

	if json.Valid(record.Data) {
		document.Data = json.RawMessage(record.Data)
	}

	// Strings, numbers and valid JSON always encode.
	body, _ := json.Marshal(document)

	return eventpattern.Decode(body)
}

// failedFrom returns the index in batch of the first record that is to be
// processed again after result, which is len(batch) if none is.
// https://docs.aws.amazon.com/lambda/latest/dg/services-kinesis-batchfailurereporting.html
func (r *shardReader) failedFrom(result *invocation, batch []StreamRecord) int {
	if result.functionError != "" {
		return 0
	}

	if len(r.mapping.FunctionResponseTypes) == 0 || strings.TrimSpace(string(result.response)) == "" {
		return len(batch)
	}

	var response struct {
		BatchItemFailures []struct {
			ItemIdentifier string `json:"itemIdentifier"`
		} `json:"batchItemFailures"`
	}

	// A response that cannot be read fails the whole batch.
	if err := json.Unmarshal(result.response, &response); err != nil {
		return 0
	}

	index := make(map[string]int, len(batch))
	for i, record := range batch {
		index[record.SequenceNumber] = i
	}

	first := len(batch)

	for _, failure := range response.BatchItemFailures {
		// So does one that names no record of the batch.
		i, ok := index[failure.ItemIdentifier]
		if !ok {
			return 0
		}

		first = min(first, i)
	}

	return first
}

// failureRecord returns what the destination is sent about records, and the key
// that an S3 destination stores it under.
func (r *shardReader) failureRecord(records []StreamRecord, condition string, last *invocation, invoked int, event []byte) ([]byte, string) {
	now := time.Now().UTC()
	first, final := records[0], records[len(records)-1]
	record := failureRecord{
		RequestContext: failureRequest{
			RequestID:   uuid.NewString(),
			FunctionArn: r.mapping.FunctionArn,
			Condition:   condition,
		},
		Version:   invocationRecordVersion,
		Timestamp: now.UTC().Format(isoMillis),
		BatchInfo: failureBatch{
			ShardID:                         r.shardID,
			StartSequenceNumber:             first.SequenceNumber,
			EndSequenceNumber:               final.SequenceNumber,
			ApproximateArrivalOfFirstRecord: first.ArrivedAt.UTC().Format(isoMillis),
			ApproximateArrivalOfLastRecord:  final.ArrivedAt.UTC().Format(isoMillis),
			BatchSize:                       len(records),
			StreamArn:                       r.stream.ARN,
		},
		Payload: string(event),
	}

	// Records that expired before they were given to the function have no
	// invocation to tell of.
	if last != nil {
		record.RequestContext.RequestID = last.requestID
		record.RequestContext.ApproximateInvokeCount = invoked
		record.ResponseContext = &failureResponse{
			StatusCode: 200, ExecutedVersion: last.executedVersion, FunctionError: last.functionError,
		}
	}

	body, err := json.Marshal(record)
	if err != nil {
		slog.Error("lambda: failed to encode an invocation record", "mapping", r.mapping.UUID, "error", err)
	}

	key := fmt.Sprintf("aws/lambda/%s/%s/%s/%s-%s", r.mapping.UUID, r.shardID,
		now.Format("2006/01/02"), now.Format("2006-01-02T15.04.05"), uuid.NewString())

	return body, key
}

// isS3ARN reports whether destination is an S3 bucket.
func isS3ARN(destination string) bool {
	parsed, err := arn.Parse(destination)

	return err == nil && parsed.Service == "s3"
}
