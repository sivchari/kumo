package cloudwatch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/server"
	"github.com/sivchari/kumo/internal/service"
)

// Error codes for CloudWatch.
const (
	errInvalidParameter     = "InvalidParameterValue"
	errMissingParameter     = "MissingParameter"
	errInternalServiceError = "InternalServiceError"
	errInvalidAction        = "InvalidAction"
	errResourceNotFound     = "ResourceNotFound"
	errInvalidNextToken     = "InvalidNextToken"
	errInvalidCombination   = "InvalidParameterCombination"
	errValidation           = "ValidationError"
	errInvalidFormat        = "InvalidFormat"

	// errTaggedResourceNotFound is what the tagging operations answer, unlike
	// the alarm operations.
	errTaggedResourceNotFound = "ResourceNotFoundException"
)

// errUnusableNextToken answers a NextToken that no page of the operation held.
var errUnusableNextToken = &Error{Code: errInvalidNextToken, Message: "The service couldn't process the NextToken"}

// Action names, shared with service.go's action registration and the CBOR
// dispatcher's switch.
const (
	actionPutMetricData        = "PutMetricData"
	actionGetMetricData        = "GetMetricData"
	actionGetMetricStatistics  = "GetMetricStatistics"
	actionListMetrics          = "ListMetrics"
	actionPutMetricAlarm       = "PutMetricAlarm"
	actionDeleteAlarms         = "DeleteAlarms"
	actionDescribeAlarms       = "DescribeAlarms"
	actionDescribeAlarmHistory = "DescribeAlarmHistory"
	actionSetAlarmState        = "SetAlarmState"
	actionListTagsForResource  = "ListTagsForResource"
	actionTagResource          = "TagResource"
	actionUntagResource        = "UntagResource"
)

// PutMetricData handles the PutMetricData action.
func (s *Service) PutMetricData(w http.ResponseWriter, r *http.Request) {
	var req PutMetricDataRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, req.Namespace != "", "Namespace") {
		return
	}

	if !requireCloudWatchParameter(w, r, len(req.MetricData) != 0, "MetricData") {
		return
	}

	if err := s.storage.PutMetricData(r.Context(), req.Namespace, req.MetricData); err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, struct{}{})

		return
	}

	writeCloudWatchXML(w, xmlPutMetricDataResponse{
		Xmlns:            cloudWatchXMLNS,
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetMetricData handles the GetMetricData action.
func (s *Service) GetMetricData(w http.ResponseWriter, r *http.Request) {
	var req GetMetricDataRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, len(req.MetricDataQueries) != 0, "MetricDataQueries") {
		return
	}

	result, err := s.storage.GetMetricData(r.Context(), &req)
	if err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, GetMetricDataResponse{
			MetricDataResults: result.MetricDataResults,
			NextToken:         result.NextToken,
		})

		return
	}

	writeCloudWatchXML(w, xmlGetMetricDataResponse{
		Xmlns: cloudWatchXMLNS,
		GetMetricDataResult: xmlGetMetricDataResult{
			MetricDataResults: xmlMetricDataResultList{Members: metricDataResultsToXML(result.MetricDataResults)},
			NextToken:         result.NextToken,
		},
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetMetricStatistics handles the GetMetricStatistics action.
func (s *Service) GetMetricStatistics(w http.ResponseWriter, r *http.Request) {
	var req GetMetricStatisticsRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, req.Namespace != "", "Namespace") {
		return
	}

	if !requireCloudWatchParameter(w, r, req.MetricName != "", "MetricName") {
		return
	}

	result, err := s.storage.GetMetricStatistics(r.Context(), &req)
	if err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, GetMetricStatisticsResponse{
			Label:      result.Label,
			Datapoints: result.Datapoints,
		})

		return
	}

	writeCloudWatchXML(w, xmlGetMetricStatisticsResponse{
		Xmlns: cloudWatchXMLNS,
		GetMetricStatisticsResult: xmlGetMetricStatisticsResult{
			Label:      result.Label,
			Datapoints: xmlDatapointList{Members: datapointsToXML(result.Datapoints)},
		},
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListMetrics handles the ListMetrics action.
func (s *Service) ListMetrics(w http.ResponseWriter, r *http.Request) {
	var req ListMetricsRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	result, err := s.storage.ListMetrics(r.Context(), &req)
	if err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, ListMetricsResponse{
			Metrics:        result.Metrics,
			NextToken:      result.NextToken,
			OwningAccounts: result.OwningAccounts,
		})

		return
	}

	writeCloudWatchXML(w, xmlListMetricsResponse{
		Xmlns: cloudWatchXMLNS,
		ListMetricsResult: xmlListMetricsResult{
			Metrics:        xmlMetricList{Members: metricsToXML(result.Metrics)},
			NextToken:      result.NextToken,
			OwningAccounts: xmlStringList{Members: result.OwningAccounts},
		},
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// PutMetricAlarm handles the PutMetricAlarm action.
func (s *Service) PutMetricAlarm(w http.ResponseWriter, r *http.Request) {
	var req PutMetricAlarmRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, req.AlarmName != "", "AlarmName") {
		return
	}

	if err := s.storage.PutMetricAlarm(r.Context(), &req); err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, struct{}{})

		return
	}

	// PutMetricAlarm returns an empty response on success — XML for the
	// Query-protocol path that terraform-provider-aws uses.
	writeCloudWatchXML(w, xmlPutMetricAlarmResponse{
		Xmlns:            cloudWatchXMLNS,
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteAlarms handles the DeleteAlarms action.
func (s *Service) DeleteAlarms(w http.ResponseWriter, r *http.Request) {
	var req DeleteAlarmsRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, len(req.AlarmNames) != 0, "AlarmNames") {
		return
	}

	if err := s.storage.DeleteAlarms(r.Context(), req.AlarmNames); err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, struct{}{})

		return
	}

	// DeleteAlarms returns an empty response on success — XML for the
	// Query-protocol path that terraform-provider-aws uses.
	writeCloudWatchXML(w, xmlDeleteAlarmsResponse{
		Xmlns:            cloudWatchXMLNS,
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeAlarms handles the DescribeAlarms action.
func (s *Service) DescribeAlarms(w http.ResponseWriter, r *http.Request) {
	var req DescribeAlarmsRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	result, err := s.storage.DescribeAlarms(r.Context(), &req)
	if err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, DescribeAlarmsResponse{
			MetricAlarms: result.MetricAlarms,
			NextToken:    result.NextToken,
		})

		return
	}

	// XML for the Query-protocol path that terraform-provider-aws uses.
	writeCloudWatchXML(w, xmlDescribeAlarmsResponse{
		Xmlns: cloudWatchXMLNS,
		DescribeAlarmsResult: xmlDescribeAlarmsResult{
			MetricAlarms: xmlMetricAlarmList{Members: metricAlarmsToXML(result.MetricAlarms)},
			NextToken:    result.NextToken,
		},
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeAlarmHistory handles the DescribeAlarmHistory action.
func (s *Service) DescribeAlarmHistory(w http.ResponseWriter, r *http.Request) {
	var req DescribeAlarmHistoryRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	result, err := s.storage.DescribeAlarmHistory(r.Context(), &req)
	if err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		items := make([]AlarmHistoryItemJSON, 0, len(result.AlarmHistoryItems))
		for _, item := range result.AlarmHistoryItems {
			items = append(items, AlarmHistoryItemJSON{
				AlarmName:       item.AlarmName,
				AlarmType:       item.AlarmType,
				Timestamp:       jsonTimestamp{item.Timestamp},
				HistoryItemType: item.HistoryItemType,
				HistorySummary:  item.HistorySummary,
				HistoryData:     item.HistoryData,
			})
		}

		writeJSONResponse(w, DescribeAlarmHistoryResponse{AlarmHistoryItems: items, NextToken: result.NextToken})

		return
	}

	writeCloudWatchXML(w, xmlDescribeAlarmHistoryResponse{
		Xmlns: cloudWatchXMLNS,
		DescribeAlarmHistoryResult: xmlDescribeAlarmHistoryResult{
			AlarmHistoryItems: xmlAlarmHistoryItemList{Members: alarmHistoryItemsToXML(result.AlarmHistoryItems)},
			NextToken:         result.NextToken,
		},
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// SetAlarmState handles the SetAlarmState action.
func (s *Service) SetAlarmState(w http.ResponseWriter, r *http.Request) {
	var req SetAlarmStateRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, req.AlarmName != "", "AlarmName") {
		return
	}

	if !requireCloudWatchParameter(w, r, req.StateReason != nil, "StateReason") {
		return
	}

	if err := s.storage.SetAlarmState(r.Context(), req.AlarmName, req.StateValue, *req.StateReason,
		WithStateReasonData(req.StateReasonData)); err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, struct{}{})

		return
	}

	writeCloudWatchXML(w, xmlSetAlarmStateResponse{
		Xmlns:            cloudWatchXMLNS,
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListTagsForResource returns the tags attached to a CloudWatch resource.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, req.ResourceARN != "", "ResourceARN") {
		return
	}

	tags, err := s.storage.ListTagsForResource(r.Context(), req.ResourceARN)
	if err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, ListTagsForResourceResponse{Tags: tags})

		return
	}

	members := make([]xmlTagMember, 0, len(tags))
	for _, tag := range tags {
		members = append(members, xmlTagMember(tag))
	}

	writeCloudWatchXML(w, xmlListTagsForResourceResponse{
		Xmlns: cloudWatchXMLNS,
		ListTagsForResourceResult: xmlListTagsForResourceResult{
			Tags: xmlTagList{Members: members},
		},
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// TagResource attaches tags to a CloudWatch resource.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, req.ResourceARN != "", "ResourceARN") {
		return
	}

	if err := s.storage.TagResource(r.Context(), req.ResourceARN, req.Tags); err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, struct{}{})

		return
	}

	writeCloudWatchXML(w, xmlTagResourceResponse{
		Xmlns:            cloudWatchXMLNS,
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// UntagResource removes tags from a CloudWatch resource.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !decodeCloudWatchRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchParameter(w, r, req.ResourceARN != "", "ResourceARN") {
		return
	}

	if err := s.storage.UntagResource(r.Context(), req.ResourceARN, req.TagKeys); err != nil {
		handleCloudWatchError(w, r, err)

		return
	}

	if !service.IsQueryProtocol(r) {
		writeJSONResponse(w, struct{}{})

		return
	}

	writeCloudWatchXML(w, xmlUntagResourceResponse{
		Xmlns:            cloudWatchXMLNS,
		ResponseMetadata: xmlResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DispatchAction routes the request to the appropriate handler based on X-Amz-Target header.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "GraniteServiceVersion20100801.")

	switch action {
	case actionPutMetricData:
		s.PutMetricData(w, r)
	case actionGetMetricData:
		s.GetMetricData(w, r)
	case actionGetMetricStatistics:
		s.GetMetricStatistics(w, r)
	case actionListMetrics:
		s.ListMetrics(w, r)
	case actionPutMetricAlarm:
		s.PutMetricAlarm(w, r)
	case actionDeleteAlarms:
		s.DeleteAlarms(w, r)
	case actionDescribeAlarms:
		s.DescribeAlarms(w, r)
	case actionDescribeAlarmHistory:
		s.DescribeAlarmHistory(w, r)
	case actionSetAlarmState:
		s.SetAlarmState(w, r)
	case actionListTagsForResource:
		s.ListTagsForResource(w, r)
	case actionTagResource:
		s.TagResource(w, r)
	case actionUntagResource:
		s.UntagResource(w, r)
	default:
		writeCloudWatchError(w, r, errInvalidAction, "The action "+action+" is not valid", http.StatusBadRequest)
	}
}

// errorStatus returns the HTTP status of an error code.
func errorStatus(code string) int {
	if code == errResourceNotFound || code == errTaggedResourceNotFound {
		return http.StatusNotFound
	}

	return http.StatusBadRequest
}

// handleCloudWatchError handles CloudWatch errors.
func handleCloudWatchError(w http.ResponseWriter, r *http.Request, err error) {
	var cwErr *Error
	if errors.As(err, &cwErr) {
		writeCloudWatchError(w, r, cwErr.Code, cwErr.Message, errorStatus(cwErr.Code))

		return
	}

	writeCloudWatchError(w, r, errInternalServiceError, "Internal server error", http.StatusInternalServerError)
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON10, v)
}

// writeCloudWatchError writes a CloudWatch error response in the request's
// protocol: an XML ErrorResponse for Query clients, otherwise JSON 1.0 with
// the x-amzn-query-error header that awsQueryCompatible SDKs read the code from.
func writeCloudWatchError(w http.ResponseWriter, r *http.Request, code, message string, status int) {
	if service.IsQueryProtocol(r) {
		writeCloudWatchXMLError(w, code, message, status)

		return
	}

	w.Header().Set("x-amzn-query-error", code+";"+errorFaultType(status))
	service.WriteJSONError(w, service.ContentTypeAmzJSON10, code, message, status)
}

// errorFaultType returns the AWS fault type for an error status: Receiver
// for server errors, Sender otherwise.
func errorFaultType(status int) string {
	if status >= http.StatusInternalServerError {
		return "Receiver"
	}

	return "Sender"
}

// decodeCloudWatchRequest decodes the JSON request body into req, writing the
// standard CloudWatch decode-failure error and returning false on failure.
func decodeCloudWatchRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	body, err := io.ReadAll(r.Body)
	if err == nil && len(body) > 0 {
		if param, found := findNullListEntry(body); found {
			writeCloudWatchError(w, r, errInvalidParameter, "The parameter "+param+" must not be null.", http.StatusBadRequest)

			return false
		}

		err = service.UnmarshalJSONRequest(r, body, req)
	}

	if err != nil {
		writeCloudWatchError(w, r, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return false
	}

	return true
}

// findNullListEntry returns the Query-style name of the first null list
// entry in a JSON body, such as MetricData.member.1.Dimensions.member.2.
// JSON clients send such nulls, where Query clients drop them.
func findNullListEntry(body []byte) (string, bool) {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return "", false
	}

	return findNullListEntryIn(v, "")
}

func findNullListEntryIn(v any, path string) (string, bool) {
	switch v := v.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if found, ok := findNullListEntryIn(v[key], joinParamPath(path, key)); ok {
				return found, true
			}
		}
	case []any:
		for i, entry := range v {
			entryPath := joinParamPath(path, "member."+strconv.Itoa(i+1))
			if entry == nil {
				return entryPath, true
			}

			if found, ok := findNullListEntryIn(entry, entryPath); ok {
				return found, true
			}
		}
	}

	return "", false
}

func joinParamPath(path, name string) string {
	if path == "" {
		return name
	}

	return path + "." + name
}

// requireCloudWatchParameter writes the standard CloudWatch MissingParameter
// error and returns false if present is false.
func requireCloudWatchParameter(w http.ResponseWriter, r *http.Request, present bool, name string) bool {
	if !present {
		writeCloudWatchError(w, r, errMissingParameter, "The parameter "+name+" is required", http.StatusBadRequest)

		return false
	}

	return true
}

// CBOR Protocol Handlers for RPC v2 CBOR

// PutMetricDataCBOR handles the PutMetricData action with CBOR protocol.
func (s *Service) PutMetricDataCBOR(w http.ResponseWriter, r *http.Request) {
	var req PutMetricDataRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.Namespace != "", "Namespace") {
		return
	}

	if !requireCloudWatchCBORParameter(w, len(req.MetricData) != 0, "MetricData") {
		return
	}

	if err := s.storage.PutMetricData(r.Context(), req.Namespace, req.MetricData); err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	// PutMetricData returns an empty response on success.
	server.WriteCBORResponse(w, struct{}{})
}

// GetMetricDataCBOR handles the GetMetricData action with CBOR protocol.
func (s *Service) GetMetricDataCBOR(w http.ResponseWriter, r *http.Request) {
	var req GetMetricDataCBORRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, len(req.MetricDataQueries) != 0, "MetricDataQueries") {
		return
	}

	storageReq := &GetMetricDataRequest{
		MetricDataQueries: req.MetricDataQueries,
		StartTime:         jsonTimestamp{req.StartTime},
		EndTime:           jsonTimestamp{req.EndTime},
		NextToken:         req.NextToken,
		MaxDatapoints:     req.MaxDatapoints,
		ScanBy:            req.ScanBy,
	}

	result, err := s.storage.GetMetricData(r.Context(), storageReq)
	if err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	cborResults := make([]MetricDataCBORResult, len(result.MetricDataResults))

	for i := range result.MetricDataResults {
		r := result.MetricDataResults[i]
		timestamps := make([]time.Time, len(r.Timestamps))

		for j := range r.Timestamps {
			timestamps[j] = r.Timestamps[j].Time
		}

		cborResults[i] = MetricDataCBORResult{
			ID:         r.ID,
			Label:      r.Label,
			Timestamps: timestamps,
			Values:     r.Values,
			StatusCode: r.StatusCode,
		}
	}

	server.WriteCBORResponse(w, GetMetricDataCBORResponse{
		MetricDataResults: cborResults,
		NextToken:         result.NextToken,
	})
}

// GetMetricStatisticsCBOR handles the GetMetricStatistics action with CBOR protocol.
func (s *Service) GetMetricStatisticsCBOR(w http.ResponseWriter, r *http.Request) {
	var req GetMetricStatisticsCBORRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.Namespace != "", "Namespace") {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.MetricName != "", "MetricName") {
		return
	}

	storageReq := &GetMetricStatisticsRequest{
		Namespace:  req.Namespace,
		MetricName: req.MetricName,
		Dimensions: req.Dimensions,
		StartTime:  jsonTimestamp{req.StartTime},
		EndTime:    jsonTimestamp{req.EndTime},
		Period:     req.Period,
		Statistics: req.Statistics,
		Unit:       req.Unit,

		ExtendedStatistics: req.ExtendedStatistics,
	}

	result, err := s.storage.GetMetricStatistics(r.Context(), storageReq)
	if err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	cborDatapoints := make([]CBORDatapoint, len(result.Datapoints))

	for i := range result.Datapoints {
		dp := result.Datapoints[i]
		cborDatapoints[i] = CBORDatapoint{
			Timestamp:   dp.Timestamp.Time,
			SampleCount: dp.SampleCount,
			Average:     dp.Average,
			Sum:         dp.Sum,
			Minimum:     dp.Minimum,
			Maximum:     dp.Maximum,
			Unit:        dp.Unit,

			ExtendedStatistics: dp.ExtendedStatistics,
		}
	}

	server.WriteCBORResponse(w, GetMetricStatisticsCBORResponse{
		Label:      result.Label,
		Datapoints: cborDatapoints,
	})
}

// ListMetricsCBOR handles the ListMetrics action with CBOR protocol.
func (s *Service) ListMetricsCBOR(w http.ResponseWriter, r *http.Request) {
	var req ListMetricsRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	result, err := s.storage.ListMetrics(r.Context(), &req)
	if err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	server.WriteCBORResponse(w, ListMetricsResponse{
		Metrics:        result.Metrics,
		NextToken:      result.NextToken,
		OwningAccounts: result.OwningAccounts,
	})
}

// PutMetricAlarmCBOR handles the PutMetricAlarm action with CBOR protocol.
func (s *Service) PutMetricAlarmCBOR(w http.ResponseWriter, r *http.Request) {
	var req PutMetricAlarmRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.AlarmName != "", "AlarmName") {
		return
	}

	if err := s.storage.PutMetricAlarm(r.Context(), &req); err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	server.WriteCBORResponse(w, struct{}{})
}

// DeleteAlarmsCBOR handles the DeleteAlarms action with CBOR protocol.
func (s *Service) DeleteAlarmsCBOR(w http.ResponseWriter, r *http.Request) {
	var req DeleteAlarmsRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, len(req.AlarmNames) != 0, "AlarmNames") {
		return
	}

	if err := s.storage.DeleteAlarms(r.Context(), req.AlarmNames); err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	server.WriteCBORResponse(w, struct{}{})
}

// DescribeAlarmsCBOR handles the DescribeAlarms action with CBOR protocol.
func (s *Service) DescribeAlarmsCBOR(w http.ResponseWriter, r *http.Request) {
	var req DescribeAlarmsRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	result, err := s.storage.DescribeAlarms(r.Context(), &req)
	if err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	cborAlarms := make([]MetricAlarmCBOR, len(result.MetricAlarms))

	for i := range result.MetricAlarms {
		alarm := &result.MetricAlarms[i]
		cborAlarms[i] = MetricAlarmCBOR{
			AlarmName:                          alarm.AlarmName,
			AlarmArn:                           alarm.AlarmArn,
			AlarmDescription:                   alarm.AlarmDescription,
			MetricName:                         alarm.MetricName,
			Namespace:                          alarm.Namespace,
			Statistic:                          alarm.Statistic,
			Dimensions:                         alarm.Dimensions,
			Period:                             alarm.Period,
			EvaluationPeriods:                  alarm.EvaluationPeriods,
			Threshold:                          alarm.Threshold,
			ComparisonOperator:                 alarm.ComparisonOperator,
			ActionsEnabled:                     alarm.ActionsEnabled,
			AlarmActions:                       alarm.AlarmActions,
			OKActions:                          alarm.OKActions,
			StateValue:                         alarm.StateValue,
			StateReason:                        alarm.StateReason,
			StateUpdatedTimestamp:              alarm.StateUpdatedTimestamp.Time,
			AlarmConfigurationUpdatedTimestamp: alarm.AlarmConfigurationUpdatedTimestamp.Time,

			ExtendedStatistic:                alarm.ExtendedStatistic,
			Unit:                             alarm.Unit,
			DatapointsToAlarm:                alarm.DatapointsToAlarm,
			TreatMissingData:                 alarm.TreatMissingData,
			InsufficientDataActions:          alarm.InsufficientDataActions,
			EvaluateLowSampleCountPercentile: alarm.EvaluateLowSampleCountPercentile,
			Metrics:                          alarm.Metrics,
			StateReasonData:                  alarm.StateReasonData,
		}
	}

	server.WriteCBORResponse(w, DescribeAlarmsCBORResponse{
		MetricAlarms: cborAlarms,
		NextToken:    result.NextToken,
	})
}

// DescribeAlarmHistoryCBOR handles the DescribeAlarmHistory action with CBOR protocol.
func (s *Service) DescribeAlarmHistoryCBOR(w http.ResponseWriter, r *http.Request) {
	var req DescribeAlarmHistoryCBORRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	// CBOR times are float seconds, which decode slightly off the millisecond.
	result, err := s.storage.DescribeAlarmHistory(r.Context(), &DescribeAlarmHistoryRequest{
		AlarmContributorID: req.AlarmContributorID,
		AlarmName:          req.AlarmName,
		AlarmTypes:         req.AlarmTypes,
		HistoryItemType:    req.HistoryItemType,
		StartDate:          jsonTimestamp{req.StartDate.Round(time.Millisecond)},
		EndDate:            jsonTimestamp{req.EndDate.Round(time.Millisecond)},
		MaxRecords:         req.MaxRecords,
		NextToken:          req.NextToken,
		ScanBy:             req.ScanBy,
	})
	if err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	// aws-sdk-go-v2 cuts the float seconds to milliseconds. Without the extra
	// microsecond, a float just below its millisecond would lose a whole one.
	for i := range result.AlarmHistoryItems {
		item := &result.AlarmHistoryItems[i]
		item.Timestamp = item.Timestamp.Add(time.Microsecond)
	}

	server.WriteCBORResponse(w, DescribeAlarmHistoryCBORResponse{
		AlarmHistoryItems: result.AlarmHistoryItems,
		NextToken:         result.NextToken,
	})
}

// SetAlarmStateCBOR handles the SetAlarmState action via CBOR protocol.
func (s *Service) SetAlarmStateCBOR(w http.ResponseWriter, r *http.Request) {
	var req SetAlarmStateCBORRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.AlarmName != "", "AlarmName") {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.StateReason != nil, "StateReason") {
		return
	}

	if err := s.storage.SetAlarmState(r.Context(), req.AlarmName, req.StateValue, *req.StateReason,
		WithStateReasonData(req.StateReasonData)); err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	server.WriteCBORResponse(w, struct{}{})
}

// ListTagsForResourceCBOR handles the ListTagsForResource action with CBOR protocol.
func (s *Service) ListTagsForResourceCBOR(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.ResourceARN != "", "ResourceARN") {
		return
	}

	tags, err := s.storage.ListTagsForResource(r.Context(), req.ResourceARN)
	if err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	server.WriteCBORResponse(w, ListTagsForResourceCBORResponse{
		Tags: tags,
	})
}

// TagResourceCBOR handles the TagResource action with CBOR protocol.
func (s *Service) TagResourceCBOR(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.ResourceARN != "", "ResourceARN") {
		return
	}

	if err := s.storage.TagResource(r.Context(), req.ResourceARN, req.Tags); err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	server.WriteCBORResponse(w, struct{}{})
}

// UntagResourceCBOR handles the UntagResource action with CBOR protocol.
func (s *Service) UntagResourceCBOR(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !decodeCloudWatchCBORRequest(w, r, &req) {
		return
	}

	if !requireCloudWatchCBORParameter(w, req.ResourceARN != "", "ResourceARN") {
		return
	}

	if err := s.storage.UntagResource(r.Context(), req.ResourceARN, req.TagKeys); err != nil {
		handleCloudWatchCBORError(w, err)

		return
	}

	server.WriteCBORResponse(w, struct{}{})
}

// handleCloudWatchCBORError handles CloudWatch errors for CBOR protocol.
func handleCloudWatchCBORError(w http.ResponseWriter, err error) {
	var cwErr *Error
	if errors.As(err, &cwErr) {
		server.WriteCBORError(w, cwErr.Code, cwErr.Message, errorStatus(cwErr.Code))

		return
	}

	server.WriteCBORError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)
}

// decodeCloudWatchCBORRequest decodes the CBOR request body into req, writing
// the standard CloudWatch decode-failure error and returning false on failure.
func decodeCloudWatchCBORRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := server.DecodeCBORRequest(r, req); err != nil {
		server.WriteCBORError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return false
	}

	return true
}

// requireCloudWatchCBORParameter writes the standard CloudWatch
// MissingParameter error and returns false if present is false.
func requireCloudWatchCBORParameter(w http.ResponseWriter, present bool, name string) bool {
	if !present {
		server.WriteCBORError(w, errMissingParameter, "The parameter "+name+" is required", http.StatusBadRequest)

		return false
	}

	return true
}

// parseTimestamp parses a timestamp string in various formats.
func parseTimestamp(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}

	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}

	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}

	// Try ISO8601 without timezone
	if t, err := time.Parse("2006-01-02T15:04:05", s); err == nil {
		return t, nil
	}

	return time.Time{}, fmt.Errorf("unable to parse timestamp: %s", s)
}
