package eventbridge

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// EnableRule handles the EnableRule API.
func (s *Service) EnableRule(w http.ResponseWriter, r *http.Request) {
	s.setRuleState(w, r, RuleStateEnabled)
}

// DisableRule handles the DisableRule API.
func (s *Service) DisableRule(w http.ResponseWriter, r *http.Request) {
	s.setRuleState(w, r, RuleStateDisabled)
}

func (s *Service) setRuleState(w http.ResponseWriter, r *http.Request, state RuleState) {
	var req RuleStateRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	if err := s.storage.SetRuleState(r.Context(), req.EventBusName, req.Name, state); err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, struct{}{})
}

// ListRuleNamesByTarget handles the ListRuleNamesByTarget API.
func (s *Service) ListRuleNamesByTarget(w http.ResponseWriter, r *http.Request) {
	var req ListRuleNamesByTargetRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	limit, ok := pageLimit(w, req.Limit)
	if !ok {
		return
	}

	names, nextToken, err := s.storage.ListRuleNamesByTarget(r.Context(), req.EventBusName, req.TargetArn, limit, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &ListRuleNamesByTargetResponse{RuleNames: names, NextToken: nextToken})
}

// TestEventPattern handles the TestEventPattern API.
func (s *Service) TestEventPattern(w http.ResponseWriter, r *http.Request) {
	var req TestEventPatternRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	matches, err := testEventPattern(req.EventPattern, []byte(req.Event))
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &TestEventPatternResponse{Result: matches})
}

// testEventPattern reports whether an event, which needs the members that
// every delivered event has, matches a pattern.
func testEventPattern(pattern string, event []byte) (bool, error) {
	if err := validateEventPattern(pattern); err != nil {
		return false, err
	}

	var members map[string]json.RawMessage
	if err := json.Unmarshal(event, &members); err != nil || members == nil {
		return false, &ServiceError{Code: errInvalidParameter, Message: "Parameter Event is not valid."}
	}

	for _, name := range []string{"id", "account", "source", "time", "region", "resources", "detail-type"} {
		if _, ok := members[name]; !ok {
			return false, &ServiceError{Code: errInvalidParameter, Message: "Parameter Event is not valid. It has no " + name + "."}
		}
	}

	return matchEventPattern(pattern, decodeEnvelope(event)), nil
}

// UpdateEventBus handles the UpdateEventBus API.
func (s *Service) UpdateEventBus(w http.ResponseWriter, r *http.Request) {
	var req UpdateEventBusRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	bus, err := s.storage.UpdateEventBus(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UpdateEventBusResponse{
		Arn:              bus.Arn,
		Name:             bus.Name,
		Description:      bus.Description,
		DeadLetterConfig: bus.DeadLetterConfig,
		KmsKeyIdentifier: bus.KmsKeyIdentifier,
		LogConfig:        bus.LogConfig,
	})
}

// SetRuleState enables or disables a rule.
func (s *MemoryStorage) SetRuleState(_ context.Context, eventBusName, ruleName string, state RuleState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	eventBusName = busName(eventBusName)

	rule, exists := s.Rules[eventBusName][ruleName]
	if !exists {
		return &ServiceError{Code: errRuleNotFound, Message: msgRuleNotFound}
	}

	// A copy: readers hold the stored rule without the lock.
	updated := *rule
	updated.State = state
	updated.LastModified = time.Now()
	s.Rules[eventBusName][ruleName] = &updated

	s.saveLocked()

	return nil
}

// ListRuleNamesByTarget lists the names of the rules of a bus that have a
// target of the given ARN, in name order.
func (s *MemoryStorage) ListRuleNamesByTarget(_ context.Context, eventBusName, targetARN string, limit int32, nextToken string) ([]string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	eventBusName = busName(eventBusName)

	if _, exists := s.EventBuses[eventBusName]; !exists {
		return nil, "", &ServiceError{Code: errEventBusNotFound, Message: msgEventBusNotFound}
	}

	names := []string{}

	for ruleName := range s.Rules[eventBusName] {
		for _, target := range s.Targets[eventBusName+":"+ruleName][ruleName] {
			if target.Arn == targetARN {
				names = append(names, ruleName)

				break
			}
		}
	}

	return pageByName(names, func(name string) string { return name }, limit, nextToken,
		"ListRuleNamesByTarget", eventBusName, targetARN)
}

// UpdateEventBus changes the settings that the request has of an event bus.
func (s *MemoryStorage) UpdateEventBus(_ context.Context, req *UpdateEventBusRequest) (*EventBus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := busName(req.Name)

	bus, exists := s.EventBuses[name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: msgEventBusNotFound}
	}

	// A copy: readers hold the stored bus without the lock.
	updated := *bus
	updated.LastModified = time.Now()

	if req.Description != nil {
		updated.Description = *req.Description
	}

	if req.KmsKeyIdentifier != nil {
		updated.KmsKeyIdentifier = *req.KmsKeyIdentifier
	}

	if req.DeadLetterConfig != nil {
		updated.DeadLetterConfig = req.DeadLetterConfig
	}

	if req.LogConfig != nil {
		updated.LogConfig = req.LogConfig
	}

	s.EventBuses[name] = &updated

	s.saveLocked()

	return &updated, nil
}
