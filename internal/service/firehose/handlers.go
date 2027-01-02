package firehose

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	sdk "github.com/aws/aws-sdk-go-v2/service/firehose"
	"github.com/aws/aws-sdk-go-v2/service/firehose/types"

	"github.com/sivchari/kumo/internal/service"
)

// handlerFunc is a type alias for handler functions.
type handlerFunc func(http.ResponseWriter, *http.Request)

// getActionHandlers returns a map of action names to handler functions.
func (s *Service) getActionHandlers() map[string]handlerFunc {
	return map[string]handlerFunc{
		"CreateDeliveryStream":          s.CreateDeliveryStream,
		"DeleteDeliveryStream":          s.DeleteDeliveryStream,
		"DescribeDeliveryStream":        s.DescribeDeliveryStream,
		"ListDeliveryStreams":           s.ListDeliveryStreams,
		"PutRecord":                     s.PutRecord,
		"PutRecordBatch":                s.PutRecordBatch,
		"UpdateDestination":             s.UpdateDestination,
		"StartDeliveryStreamEncryption": s.StartDeliveryStreamEncryption,
		"StopDeliveryStreamEncryption":  s.StopDeliveryStreamEncryption,
		"ListTagsForDeliveryStream":     s.ListTagsForDeliveryStream,
		"TagDeliveryStream":             s.TagDeliveryStream,
		"UntagDeliveryStream":           s.UntagDeliveryStream,
	}
}

// DispatchAction dispatches the request to the appropriate handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "Firehose_20150804.")

	handlers := s.getActionHandlers()
	if handler, ok := handlers[action]; ok {
		handler(w, r)

		return
	}

	writeError(w, "InvalidAction", "The action "+action+" is not valid for this endpoint.", http.StatusBadRequest)
}

// invalidBody is the error for a body that is not the JSON of a request.
func invalidBody() *Error {
	return &Error{Code: errSerialization, Message: "Invalid request body"}
}

// required is the error for a member that a request leaves out.
func required(member string) *Error {
	return &Error{Code: errValidation, Message: member + " is required"}
}

// checkName checks the name of the delivery stream of a request.
func checkName(name string) error {
	const member = "DeliveryStreamName"

	if name == "" {
		return required(member)
	}

	return conform(name, reflect.TypeFor[string](), memberPath("", member), member)
}

// readRequest decodes a request into input, whose name of the delivery stream is
// name. It answers a request that it cannot accept and returns false.
func readRequest(w http.ResponseWriter, r *http.Request, input any, name *string) bool {
	err := error(invalidBody())
	if decodeErr := json.NewDecoder(r.Body).Decode(input); decodeErr == nil {
		err = checkName(*name)
	}

	if err != nil {
		handleError(w, err)

		return false
	}

	return true
}

// readMembers is readRequest for a request that carries settings, all of which
// must be members of shape, the type of the request in the AWS SDK.
func readMembers(w http.ResponseWriter, r *http.Request, shape reflect.Type, input any, name *string) (settings, bool) {
	members, err := decodeMembers(r, shape, input)
	if err == nil {
		err = checkName(*name)
	}

	if err != nil {
		handleError(w, err)

		return nil, false
	}

	return members, true
}

func decodeMembers(r *http.Request, shape reflect.Type, input any) (settings, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, invalidBody()
	}

	var members settings
	if err := json.Unmarshal(body, &members); err != nil || members == nil {
		return nil, invalidBody()
	}

	if err := conform(members, shape, "", ""); err != nil {
		return nil, err
	}

	if err := json.Unmarshal(body, input); err != nil {
		return nil, invalidBody()
	}

	return members, nil
}

// CreateDeliveryStream handles the CreateDeliveryStream API.
func (s *Service) CreateDeliveryStream(w http.ResponseWriter, r *http.Request) {
	var req CreateDeliveryStreamInput

	members, ok := readMembers(w, r, reflect.TypeFor[sdk.CreateDeliveryStreamInput](), &req, &req.DeliveryStreamName)
	if !ok {
		return
	}

	req.Members = members

	stream, err := s.storage.CreateDeliveryStream(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &CreateDeliveryStreamOutput{
		DeliveryStreamARN: stream.DeliveryStreamARN,
	})
}

// DeleteDeliveryStream handles the DeleteDeliveryStream API.
func (s *Service) DeleteDeliveryStream(w http.ResponseWriter, r *http.Request) {
	var req DeleteDeliveryStreamInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	if err := s.storage.DeleteDeliveryStream(r.Context(), req.DeliveryStreamName, req.AllowForceDelete); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteDeliveryStreamOutput{})
}

// DescribeDeliveryStream handles the DescribeDeliveryStream API.
func (s *Service) DescribeDeliveryStream(w http.ResponseWriter, r *http.Request) {
	var req DescribeDeliveryStreamInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	stream, err := s.storage.DescribeDeliveryStream(r.Context(), req.DeliveryStreamName, req.Limit, req.ExclusiveStartDestinationID)
	if err != nil {
		handleError(w, err)

		return
	}

	destinations := make([]settings, len(stream.Destinations))
	for i, destination := range stream.Destinations {
		destinations[i] = describeDestination(destination)
	}

	encryption := Encryption{Status: string(types.DeliveryStreamEncryptionStatusDisabled)}
	if stream.Encryption != nil {
		encryption = *stream.Encryption
	}

	writeResponse(w, &DescribeDeliveryStreamOutput{
		DeliveryStreamDescription: DeliveryStreamDescription{
			DeliveryStreamName:                    stream.DeliveryStreamName,
			DeliveryStreamARN:                     stream.DeliveryStreamARN,
			DeliveryStreamStatus:                  stream.DeliveryStreamStatus,
			DeliveryStreamType:                    string(stream.DeliveryStreamType),
			CreateTimestamp:                       epochSeconds(stream.CreateTimestamp),
			LastUpdateTimestamp:                   epochSeconds(stream.LastUpdateTimestamp),
			VersionID:                             stream.VersionID,
			Destinations:                          destinations,
			Source:                                stream.Source,
			DeliveryStreamEncryptionConfiguration: encryption,
		},
	})
}

// maxListDeliveryStreams is the largest Limit ListDeliveryStreams accepts.
const maxListDeliveryStreams = 10000

// limitOf returns the Limit of a list request, or 0, which selects the default, when it is unset.
// It refuses a value outside 1..maxLimit.
func limitOf(limit *int32, maxLimit int32) (int32, error) {
	if limit == nil {
		return 0, nil
	}

	var bound string

	switch {
	case *limit < 1:
		bound = "greater than or equal to 1"
	case *limit > maxLimit:
		bound = "less than or equal to " + strconv.Itoa(int(maxLimit))
	default:
		return *limit, nil
	}

	return 0, constraintError(*limit, "limit", "Member must have value "+bound)
}

// ListDeliveryStreams handles the ListDeliveryStreams API.
func (s *Service) ListDeliveryStreams(w http.ResponseWriter, r *http.Request) {
	var req ListDeliveryStreamsInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handleError(w, invalidBody())

		return
	}

	limit, err := limitOf(req.Limit, maxListDeliveryStreams)
	if err != nil {
		handleError(w, err)

		return
	}

	names, hasMore, err := s.storage.ListDeliveryStreams(r.Context(), req.DeliveryStreamType, req.ExclusiveStartDeliveryStreamName, limit)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ListDeliveryStreamsOutput{
		DeliveryStreamNames:    names,
		HasMoreDeliveryStreams: hasMore,
	})
}

// The limits of what can be put.
const (
	maxRecordBytes  = 1000 << 10
	maxBatchRecords = 500
	maxBatchBytes   = 4 << 20
)

// checkRecord checks the data of a record, which may be empty.
func checkRecord(record Record, path string) error {
	if record.Data == nil {
		return required("Record.Data")
	}

	if len(record.Data) > maxRecordBytes {
		return constraintError(nil, path+".data",
			"Member must have length less than or equal to "+strconv.Itoa(maxRecordBytes))
	}

	return nil
}

func checkBatch(records []Record) error {
	if len(records) == 0 {
		return required("Records")
	}

	if err := checkCount(len(records), maxBatchRecords, "records"); err != nil {
		return err
	}

	total := 0

	for i, record := range records {
		if err := checkRecord(record, fmt.Sprintf("records.%d.member", i+1)); err != nil {
			return err
		}

		total += len(record.Data)
	}

	if total > maxBatchBytes {
		return &Error{
			Code:    errInvalidArgument,
			Message: fmt.Sprintf("The records of a request can hold at most %d bytes", maxBatchBytes),
		}
	}

	return nil
}

// encrypted reports whether the records put to the stream are encrypted.
func (s *Service) encrypted(r *http.Request, name string) bool {
	stream, err := s.storage.DescribeDeliveryStream(r.Context(), name, 1, "")

	return err == nil && stream.Encryption != nil
}

// PutRecord handles the PutRecord API.
func (s *Service) PutRecord(w http.ResponseWriter, r *http.Request) {
	var req PutRecordInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	if err := checkRecord(req.Record, "record"); err != nil {
		handleError(w, err)

		return
	}

	recordID, err := s.storage.PutRecord(r.Context(), req.DeliveryStreamName, req.Record)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &PutRecordOutput{
		RecordID:  recordID,
		Encrypted: s.encrypted(r, req.DeliveryStreamName),
	})
}

// PutRecordBatch handles the PutRecordBatch API.
func (s *Service) PutRecordBatch(w http.ResponseWriter, r *http.Request) {
	var req PutRecordBatchInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	if err := checkBatch(req.Records); err != nil {
		handleError(w, err)

		return
	}

	responses, failedCount, err := s.storage.PutRecordBatch(r.Context(), req.DeliveryStreamName, req.Records)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &PutRecordBatchOutput{
		FailedPutCount:   failedCount,
		Encrypted:        s.encrypted(r, req.DeliveryStreamName),
		RequestResponses: responses,
	})
}

// UpdateDestination handles the UpdateDestination API.
func (s *Service) UpdateDestination(w http.ResponseWriter, r *http.Request) {
	var req UpdateDestinationInput

	members, ok := readMembers(w, r, reflect.TypeFor[sdk.UpdateDestinationInput](), &req, &req.DeliveryStreamName)
	if !ok {
		return
	}

	req.Members = members

	if req.CurrentDeliveryStreamVersionID == "" {
		handleError(w, required("CurrentDeliveryStreamVersionId"))

		return
	}

	if req.DestinationID == "" {
		handleError(w, required("DestinationId"))

		return
	}

	if err := s.storage.UpdateDestination(r.Context(), &req); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UpdateDestinationOutput{})
}

// StartDeliveryStreamEncryption handles the StartDeliveryStreamEncryption API.
func (s *Service) StartDeliveryStreamEncryption(w http.ResponseWriter, r *http.Request) {
	var req StartDeliveryStreamEncryptionInput

	shape := reflect.TypeFor[sdk.StartDeliveryStreamEncryptionInput]()
	if _, ok := readMembers(w, r, shape, &req, &req.DeliveryStreamName); !ok {
		return
	}

	if err := s.storage.StartDeliveryStreamEncryption(r.Context(), req.DeliveryStreamName, req.Encryption); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &EncryptionOutput{})
}

// StopDeliveryStreamEncryption handles the StopDeliveryStreamEncryption API.
func (s *Service) StopDeliveryStreamEncryption(w http.ResponseWriter, r *http.Request) {
	var req StopDeliveryStreamEncryptionInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	if err := s.storage.StopDeliveryStreamEncryption(r.Context(), req.DeliveryStreamName); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &EncryptionOutput{})
}

// ListTagsForDeliveryStream handles the ListTagsForDeliveryStream API.
func (s *Service) ListTagsForDeliveryStream(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForDeliveryStreamInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	limit, err := limitOf(req.Limit, maxTags)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, hasMore, err := s.storage.ListTagsForDeliveryStream(r.Context(), req.DeliveryStreamName, req.ExclusiveStartTagKey, limit)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ListTagsForDeliveryStreamOutput{
		Tags:        tags,
		HasMoreTags: hasMore,
	})
}

// checkTags checks the tags of a TagDeliveryStream request.
func checkTags(tags []Tag) error {
	if len(tags) == 0 {
		return required("Tags")
	}

	if err := checkCount(len(tags), maxTags, "tags"); err != nil {
		return err
	}

	text := reflect.TypeFor[string]()

	for i, tag := range tags {
		path := fmt.Sprintf("tags.%d.member", i+1)

		if err := conform(tag.Key, text, path+".key", "Key"); err != nil {
			return err
		}

		if err := conform(tag.Value, text, path+".value", "Value"); err != nil {
			return err
		}
	}

	return nil
}

// TagDeliveryStream handles the TagDeliveryStream API.
func (s *Service) TagDeliveryStream(w http.ResponseWriter, r *http.Request) {
	var req TagDeliveryStreamInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	if err := checkTags(req.Tags); err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.TagDeliveryStream(r.Context(), req.DeliveryStreamName, req.Tags); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &TagDeliveryStreamOutput{})
}

// UntagDeliveryStream handles the UntagDeliveryStream API.
func (s *Service) UntagDeliveryStream(w http.ResponseWriter, r *http.Request) {
	var req UntagDeliveryStreamInput
	if !readRequest(w, r, &req, &req.DeliveryStreamName) {
		return
	}

	if len(req.TagKeys) == 0 {
		handleError(w, required("TagKeys"))

		return
	}

	if err := checkCount(len(req.TagKeys), maxTags, "tagKeys"); err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.UntagDeliveryStream(r.Context(), req.DeliveryStreamName, req.TagKeys); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UntagDeliveryStreamOutput{})
}

// writeResponse writes a JSON response.
func writeResponse(w http.ResponseWriter, resp any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON11, resp)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)
}

// handleError handles service errors. Every documented error of the API has
// status 400.
func handleError(w http.ResponseWriter, err error) {
	var svcErr *Error
	if errors.As(err, &svcErr) {
		writeError(w, svcErr.Code, svcErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "InternalServiceError", err.Error(), http.StatusInternalServerError)
}
