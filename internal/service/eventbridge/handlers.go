package eventbridge

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// handlerFunc is a type alias for handler functions.
type handlerFunc func(http.ResponseWriter, *http.Request)

// getActionHandlers returns a map of action names to handler functions.
func (s *Service) getActionHandlers() map[string]handlerFunc {
	return map[string]handlerFunc{
		"CreateEventBus":         s.CreateEventBus,
		"DeleteEventBus":         s.DeleteEventBus,
		"DescribeEventBus":       s.DescribeEventBus,
		"ListEventBuses":         s.ListEventBuses,
		"PutRule":                s.PutRule,
		"DeleteRule":             s.DeleteRule,
		"DescribeRule":           s.DescribeRule,
		"ListRules":              s.ListRules,
		"PutTargets":             s.PutTargets,
		"RemoveTargets":          s.RemoveTargets,
		"ListTargetsByRule":      s.ListTargetsByRule,
		"PutEvents":              s.PutEvents,
		"EnableRule":             s.EnableRule,
		"DisableRule":            s.DisableRule,
		"ListRuleNamesByTarget":  s.ListRuleNamesByTarget,
		"TestEventPattern":       s.TestEventPattern,
		"UpdateEventBus":         s.UpdateEventBus,
		"CreateConnection":       s.CreateConnection,
		"DescribeConnection":     s.DescribeConnection,
		"DeleteConnection":       s.DeleteConnection,
		"ListConnections":        s.ListConnections,
		"UpdateConnection":       s.UpdateConnection,
		"DeauthorizeConnection":  s.DeauthorizeConnection,
		"ListApiDestinations":    s.ListAPIDestinations,
		"UpdateApiDestination":   s.UpdateAPIDestination,
		"CreateApiDestination":   s.CreateAPIDestination,
		"DescribeApiDestination": s.DescribeAPIDestination,
		"DeleteApiDestination":   s.DeleteAPIDestination,
		"ListTagsForResource":    s.ListTagsForResource,
		"TagResource":            s.TagResource,
		"UntagResource":          s.UntagResource,
	}
}

// DispatchAction dispatches the request to the appropriate handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "AWSEvents.")

	handlers := s.getActionHandlers()
	if handler, ok := handlers[action]; ok {
		handler(w, r)

		return
	}

	writeError(w, "InvalidAction", "The action "+action+" is not valid for this endpoint.", http.StatusBadRequest)
}

// CreateEventBus handles the CreateEventBus API.
func (s *Service) CreateEventBus(w http.ResponseWriter, r *http.Request) {
	var req CreateEventBusRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	eventBus, err := s.storage.CreateEventBus(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &CreateEventBusResponse{
		EventBusArn: eventBus.Arn,
	}

	writeResponse(w, resp)
}

// DeleteEventBus handles the DeleteEventBus API.
func (s *Service) DeleteEventBus(w http.ResponseWriter, r *http.Request) {
	var req DeleteEventBusRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	if err := s.storage.DeleteEventBus(r.Context(), req.Name); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteEventBusResponse{})
}

// DescribeEventBus handles the DescribeEventBus API.
func (s *Service) DescribeEventBus(w http.ResponseWriter, r *http.Request) {
	var req DescribeEventBusRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	eventBus, err := s.storage.DescribeEventBus(r.Context(), req.Name)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &DescribeEventBusResponse{
		Name:             eventBus.Name,
		Arn:              eventBus.Arn,
		Description:      eventBus.Description,
		DeadLetterConfig: eventBus.DeadLetterConfig,
		KmsKeyIdentifier: eventBus.KmsKeyIdentifier,
		LogConfig:        eventBus.LogConfig,
		CreationTime:     float64(eventBus.CreationTime.Unix()),
		LastModifiedTime: float64(eventBus.LastModified.Unix()),
	}

	writeResponse(w, resp)
}

// ListEventBuses handles the ListEventBuses API.
func (s *Service) ListEventBuses(w http.ResponseWriter, r *http.Request) {
	var req ListEventBusesRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	limit, ok := pageLimit(w, req.Limit)
	if !ok {
		return
	}

	eventBuses, nextToken, err := s.storage.ListEventBuses(r.Context(), req.NamePrefix, limit, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	outputs := make([]EventBusOutput, len(eventBuses))

	for i, eb := range eventBuses {
		outputs[i] = EventBusOutput{
			Name:        eb.Name,
			Arn:         eb.Arn,
			Description: eb.Description,
			ManagedBy:   eb.ManagedBy,
		}
	}

	resp := &ListEventBusesResponse{
		EventBuses: outputs,
		NextToken:  nextToken,
	}

	writeResponse(w, resp)
}

// PutRule handles the PutRule API.
func (s *Service) PutRule(w http.ResponseWriter, r *http.Request) {
	var req PutRuleRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	rule, err := s.storage.PutRule(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &PutRuleResponse{
		RuleArn: rule.Arn,
	}

	writeResponse(w, resp)
}

// DeleteRule handles the DeleteRule API.
func (s *Service) DeleteRule(w http.ResponseWriter, r *http.Request) {
	var req DeleteRuleRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	if err := s.storage.DeleteRule(r.Context(), req.EventBusName, req.Name, req.Force); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteRuleResponse{})
}

// DescribeRule handles the DescribeRule API.
func (s *Service) DescribeRule(w http.ResponseWriter, r *http.Request) {
	var req DescribeRuleRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	rule, err := s.storage.DescribeRule(r.Context(), req.EventBusName, req.Name)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &DescribeRuleResponse{
		Name:               rule.Name,
		Arn:                rule.Arn,
		EventBusName:       rule.EventBusName,
		EventPattern:       rule.EventPattern,
		ScheduleExpression: rule.ScheduleExpression,
		State:              string(rule.State),
		Description:        rule.Description,
		RoleArn:            rule.RoleArn,
		CreatedBy:          arnAccount(rule.Arn),
	}

	writeResponse(w, resp)
}

// arnAccount returns the account ID in an ARN, or an empty string for anything
// else.
func arnAccount(arn string) string {
	fields := strings.Split(arn, ":")
	if len(fields) < 6 {
		return ""
	}

	return fields[4]
}

// ListRules handles the ListRules API.
func (s *Service) ListRules(w http.ResponseWriter, r *http.Request) {
	var req ListRulesRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	limit, ok := pageLimit(w, req.Limit)
	if !ok {
		return
	}

	rules, nextToken, err := s.storage.ListRules(r.Context(), req.EventBusName, req.NamePrefix, limit, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	outputs := make([]RuleOutput, len(rules))

	for i, rule := range rules {
		outputs[i] = RuleOutput{
			Name:               rule.Name,
			Arn:                rule.Arn,
			EventBusName:       rule.EventBusName,
			EventPattern:       rule.EventPattern,
			ScheduleExpression: rule.ScheduleExpression,
			State:              string(rule.State),
			Description:        rule.Description,
			RoleArn:            rule.RoleArn,
		}
	}

	resp := &ListRulesResponse{
		Rules:     outputs,
		NextToken: nextToken,
	}

	writeResponse(w, resp)
}

// PutTargets handles the PutTargets API.
func (s *Service) PutTargets(w http.ResponseWriter, r *http.Request) {
	var req PutTargetsRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	failedEntries, err := s.storage.PutTargets(r.Context(), req.EventBusName, req.Rule, req.Targets)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &PutTargetsResponse{
		FailedEntryCount: int32(len(failedEntries)), //nolint:gosec // slice length bounded by API limits
		FailedEntries:    failedEntries,
	}

	writeResponse(w, resp)
}

// RemoveTargets handles the RemoveTargets API.
func (s *Service) RemoveTargets(w http.ResponseWriter, r *http.Request) {
	var req RemoveTargetsRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	failedEntries, err := s.storage.RemoveTargets(r.Context(), req.EventBusName, req.Rule, req.IDs, req.Force)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &RemoveTargetsResponse{
		FailedEntryCount: int32(len(failedEntries)), //nolint:gosec // slice length bounded by API limits
		FailedEntries:    failedEntries,
	}

	writeResponse(w, resp)
}

// ListTargetsByRule handles the ListTargetsByRule API.
func (s *Service) ListTargetsByRule(w http.ResponseWriter, r *http.Request) {
	var req ListTargetsByRuleRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	if req.Rule == "" {
		writeError(w, errInvalidParameter,
			"1 validation error detected: Value null at 'rule' failed to satisfy constraint: Member must not be null",
			http.StatusBadRequest)

		return
	}

	limit, ok := pageLimit(w, req.Limit)
	if !ok {
		return
	}

	targets, nextToken, err := s.storage.ListTargetsByRule(r.Context(), req.EventBusName, req.Rule, limit, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	outputs := make([]TargetOutput, len(targets))

	for i, target := range targets {
		outputs[i] = TargetOutput{
			ID:             target.ID,
			Arn:            target.Arn,
			RoleArn:        target.RoleArn,
			Input:          target.Input,
			InputPath:      target.InputPath,
			HTTPParameters: target.HTTPParameters,

			SQSParameters:     target.SQSParameters,
			KinesisParameters: target.KinesisParameters,
			DeadLetterConfig:  target.DeadLetterConfig,
			RetryPolicy:       target.RetryPolicy,
		}

		if target.InputTransformer != nil {
			outputs[i].InputTransformer = &InputTransformerOutput{
				InputPathsMap: target.InputTransformer.InputPathsMap,
				InputTemplate: target.InputTransformer.InputTemplate,
			}
		}
	}

	resp := &ListTargetsByRuleResponse{
		Targets:   outputs,
		NextToken: nextToken,
	}

	writeResponse(w, resp)
}

// PutEvents handles the PutEvents API.
func (s *Service) PutEvents(w http.ResponseWriter, r *http.Request) {
	var req PutEventsRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	entries, err := s.storage.PutEvents(r.Context(), req.Entries)
	if err != nil {
		handleError(w, err)

		return
	}

	var failedCount int32

	for _, entry := range entries {
		if entry.ErrorCode != "" {
			failedCount++
		}
	}

	resp := &PutEventsResponse{
		FailedEntryCount: failedCount,
		Entries:          entries,
	}

	writeResponse(w, resp)
}

// CreateConnection handles the CreateConnection API.
func (s *Service) CreateConnection(w http.ResponseWriter, r *http.Request) {
	var req CreateConnectionRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	conn, err := s.storage.CreateConnection(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &CreateConnectionResponse{
		ConnectionArn:    conn.Arn,
		ConnectionState:  conn.ConnectionState,
		CreationTime:     float64(conn.CreationTime.Unix()),
		LastModifiedTime: float64(conn.LastModifiedTime.Unix()),
	})
}

// DescribeConnection handles the DescribeConnection API.
func (s *Service) DescribeConnection(w http.ResponseWriter, r *http.Request) {
	var req DescribeConnectionRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	conn, err := s.storage.DescribeConnection(r.Context(), req.Name)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DescribeConnectionResponse{
		Name:               conn.Name,
		ConnectionArn:      conn.Arn,
		ConnectionState:    conn.ConnectionState,
		AuthorizationType:  conn.AuthorizationType,
		CreationTime:       float64(conn.CreationTime.Unix()),
		LastModifiedTime:   float64(conn.LastModifiedTime.Unix()),
		LastAuthorizedTime: float64(conn.LastAuthorizedTime.Unix()),
		Description:        conn.Description,
		AuthParameters:     withoutSecrets(conn.AuthParameters),
	})
}

// DeleteConnection handles the DeleteConnection API.
func (s *Service) DeleteConnection(w http.ResponseWriter, r *http.Request) {
	var req DeleteConnectionRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	conn, err := s.storage.DeleteConnection(r.Context(), req.Name)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteConnectionResponse{
		ConnectionArn:   conn.Arn,
		ConnectionState: "DELETING",
	})
}

// CreateAPIDestination handles the CreateApiDestination API.
func (s *Service) CreateAPIDestination(w http.ResponseWriter, r *http.Request) {
	var req CreateAPIDestinationRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	dest, err := s.storage.CreateAPIDestination(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &CreateAPIDestinationResponse{
		APIDestinationArn:   dest.Arn,
		APIDestinationState: dest.APIDestinationState,
		CreationTime:        float64(dest.CreationTime.Unix()),
		LastModifiedTime:    float64(dest.LastModifiedTime.Unix()),
	})
}

// DescribeAPIDestination handles the DescribeApiDestination API.
func (s *Service) DescribeAPIDestination(w http.ResponseWriter, r *http.Request) {
	var req DescribeAPIDestinationRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	dest, err := s.storage.DescribeAPIDestination(r.Context(), req.Name)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DescribeAPIDestinationResponse{
		Name:                         dest.Name,
		APIDestinationArn:            dest.Arn,
		ConnectionArn:                dest.ConnectionArn,
		InvocationEndpoint:           dest.InvocationEndpoint,
		HTTPMethod:                   dest.HTTPMethod,
		InvocationRateLimitPerSecond: dest.InvocationRateLimitPerSecond,
		APIDestinationState:          dest.APIDestinationState,
		CreationTime:                 float64(dest.CreationTime.Unix()),
		LastModifiedTime:             float64(dest.LastModifiedTime.Unix()),
		Description:                  dest.Description,
	})
}

// DeleteAPIDestination handles the DeleteApiDestination API.
func (s *Service) DeleteAPIDestination(w http.ResponseWriter, r *http.Request) {
	var req DeleteAPIDestinationRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	if err := s.storage.DeleteAPIDestination(r.Context(), req.Name); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteAPIDestinationResponse{})
}

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	tags, err := s.storage.ListTagsForResource(r.Context(), req.ResourceARN)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ListTagsForResourceResponse{Tags: tags})
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	if err := s.storage.TagResource(r.Context(), req.ResourceARN, req.Tags); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &TagResourceResponse{})
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	if err := s.storage.UntagResource(r.Context(), req.ResourceARN, req.TagKeys); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UntagResourceResponse{})
}

// GetDeliveredEvents returns events that were matched against rules and delivered to targets.
// This is a kumo-specific endpoint for test verification.
func (s *Service) GetDeliveredEvents(w http.ResponseWriter, r *http.Request) {
	events := s.storage.GetDeliveredEvents(r.Context())

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(events)
}

// writeResponse writes a JSON response.
func writeResponse(w http.ResponseWriter, resp any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)
}

// decodeEventBridgeRequest decodes the JSON request body into req, writing the
// standard EventBridge decode-failure error and returning false on failure.
func decodeEventBridgeRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return false
	}

	return true
}

// handleError handles service errors.
func handleError(w http.ResponseWriter, err error) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		// The API reference gives 400 for every client error, including
		// missing and existing resources.
		writeError(w, svcErr.Code, svcErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "InternalServiceError", err.Error(), http.StatusInternalServerError)
}
