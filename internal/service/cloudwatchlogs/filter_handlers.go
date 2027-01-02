package cloudwatchlogs

import (
	"net/http"
	"strings"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/cloudwatchlogs/filterpattern"
)

// maxTestMessages is how many messages TestMetricFilter takes.
const maxTestMessages = 50

// What PutSubscriptionFilter says of a destination it cannot deliver to.
const (
	lambdaDestinationMessage = "Could not execute the lambda function. Make sure you have given CloudWatch Logs permission to execute your function."
	destinationMessage       = "Could not deliver test message to specified destination. Check if the destination is valid."
)

// readFilterRequest decodes the body of a request, and answers the request if it
// cannot.
func readFilterRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := service.ReadJSONRequest(r, req); err != nil {
		writeLogsError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return false
	}

	return true
}

// respond writes the response of an action, or its error.
func respond(w http.ResponseWriter, response any, err error) {
	if err != nil {
		handleLogsError(w, err)

		return
	}

	writeJSONResponse(w, response)
}

// respondEmpty writes the response of an action that answers nothing, or its
// error.
func respondEmpty(w http.ResponseWriter, err error) {
	if err != nil {
		handleLogsError(w, err)

		return
	}

	writeEmptyResponse(w)
}

// PutMetricFilter handles the PutMetricFilter action.
func (s *Service) PutMetricFilter(w http.ResponseWriter, r *http.Request) {
	var req MetricFilter
	if readFilterRequest(w, r, &req) {
		respondEmpty(w, s.storage.PutMetricFilter(r.Context(), &req))
	}
}

// DescribeMetricFilters handles the DescribeMetricFilters action.
func (s *Service) DescribeMetricFilters(w http.ResponseWriter, r *http.Request) {
	var req DescribeMetricFiltersRequest
	if readFilterRequest(w, r, &req) {
		resp, err := s.storage.DescribeMetricFilters(r.Context(), &req)
		respond(w, resp, err)
	}
}

// DeleteMetricFilter handles the DeleteMetricFilter action.
func (s *Service) DeleteMetricFilter(w http.ResponseWriter, r *http.Request) {
	var req DeleteFilterRequest
	if readFilterRequest(w, r, &req) {
		respondEmpty(w, s.storage.DeleteMetricFilter(r.Context(), req.LogGroupName, req.FilterName))
	}
}

// TestMetricFilter handles the TestMetricFilter action.
func (s *Service) TestMetricFilter(w http.ResponseWriter, r *http.Request) {
	var req TestMetricFilterRequest
	if readFilterRequest(w, r, &req) {
		resp, err := testMetricFilter(&req)
		respond(w, resp, err)
	}
}

// testMetricFilter returns the messages of the request that its pattern selects.
func testMetricFilter(req *TestMetricFilterRequest) (*TestMetricFilterResponse, error) {
	if req.FilterPattern == nil {
		return nil, invalidParameter("1 validation error detected: Value at 'filterPattern' failed to satisfy constraint: Member must not be null")
	}

	if len(req.LogEventMessages) == 0 || len(req.LogEventMessages) > maxTestMessages {
		return nil, invalidParameter("1 validation error detected: Value at 'logEventMessages' failed to satisfy constraint: Member must have length between 1 and %d", maxTestMessages)
	}

	matches, err := patternMatcher(*req.FilterPattern, filterpattern.Parse)
	if err != nil {
		return nil, err
	}

	extract := filterpattern.Fields(*req.FilterPattern)
	if extract == nil && strings.HasPrefix(strings.TrimSpace(*req.FilterPattern), "{") {
		extract = filterpattern.Leaves
	}

	resp := &TestMetricFilterResponse{Matches: []MetricFilterMatch{}}

	for i, message := range req.LogEventMessages {
		if message == "" {
			return nil, invalidParameter("1 validation error detected: Value at 'logEventMessages.%d.member' failed to satisfy constraint: Member must have length greater than or equal to 1", i+1)
		}

		if !matches(message) {
			continue
		}

		values := map[string]string{}
		if extract != nil {
			values = extract(message)
		}

		resp.Matches = append(resp.Matches, MetricFilterMatch{EventNumber: i + 1, EventMessage: message, ExtractedValues: values})
	}

	return resp, nil
}

// PutSubscriptionFilter handles the PutSubscriptionFilter action.
func (s *Service) PutSubscriptionFilter(w http.ResponseWriter, r *http.Request) {
	var req SubscriptionFilter
	if !readFilterRequest(w, r, &req) {
		return
	}

	// AWS sends the destination a test message before it takes the filter.
	if arn := req.DestinationARN; arn != "" && s.destinations != nil && !s.destinations.Exists(r.Context(), arn) {
		message := destinationMessage
		if destinationService(arn) == serviceLambda {
			message = lambdaDestinationMessage
		}

		writeLogsError(w, errInvalidParameter, message, http.StatusBadRequest)

		return
	}

	respondEmpty(w, s.storage.PutSubscriptionFilter(r.Context(), &req))
}

// DescribeSubscriptionFilters handles the DescribeSubscriptionFilters action.
func (s *Service) DescribeSubscriptionFilters(w http.ResponseWriter, r *http.Request) {
	var req DescribeSubscriptionFiltersRequest
	if readFilterRequest(w, r, &req) {
		resp, err := s.storage.DescribeSubscriptionFilters(r.Context(), &req)
		respond(w, resp, err)
	}
}

// DeleteSubscriptionFilter handles the DeleteSubscriptionFilter action.
func (s *Service) DeleteSubscriptionFilter(w http.ResponseWriter, r *http.Request) {
	var req DeleteFilterRequest
	if readFilterRequest(w, r, &req) {
		respondEmpty(w, s.storage.DeleteSubscriptionFilter(r.Context(), req.LogGroupName, req.FilterName))
	}
}
