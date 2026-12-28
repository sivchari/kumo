package lambda

import (
	"encoding/json"
	"net/http"
)

const pathSegmentEventInvokeConfig = "event-invoke-config"

// PutFunctionEventInvokeConfig handles the PutFunctionEventInvokeConfig API.
func (s *Service) PutFunctionEventInvokeConfig(w http.ResponseWriter, r *http.Request) {
	name, settings, ok := eventInvokeSettingsOf(w, r)
	if !ok {
		return
	}

	config, err := s.storage.PutFunctionEventInvokeConfig(r.Context(), name, settings)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, config.response())
}

// UpdateFunctionEventInvokeConfig handles the UpdateFunctionEventInvokeConfig API.
func (s *Service) UpdateFunctionEventInvokeConfig(w http.ResponseWriter, r *http.Request) {
	name, settings, ok := eventInvokeSettingsOf(w, r)
	if !ok {
		return
	}

	config, err := s.storage.UpdateFunctionEventInvokeConfig(r.Context(), name, settings)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, config.response())
}

// GetFunctionEventInvokeConfig handles the GetFunctionEventInvokeConfig API.
func (s *Service) GetFunctionEventInvokeConfig(w http.ResponseWriter, r *http.Request) {
	name, ok := eventInvokeTarget(w, r)
	if !ok {
		return
	}

	config, err := s.storage.GetFunctionEventInvokeConfig(r.Context(), name)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, config.response())
}

// DeleteFunctionEventInvokeConfig handles the DeleteFunctionEventInvokeConfig API.
func (s *Service) DeleteFunctionEventInvokeConfig(w http.ResponseWriter, r *http.Request) {
	name, ok := eventInvokeTarget(w, r)
	if !ok {
		return
	}

	if err := s.storage.DeleteFunctionEventInvokeConfig(r.Context(), name); err != nil {
		handleFunctionError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListFunctionEventInvokeConfigs handles the ListFunctionEventInvokeConfigs
// API, in ARN order.
func (s *Service) ListFunctionEventInvokeConfigs(w http.ResponseWriter, r *http.Request) {
	name := extractFunctionNameForListChild(r.URL.Path, pathSegmentEventInvokeConfig)
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	maxItems, ok := parseListMaxItems(w, r, maxEventInvokeConfigsPerPage)
	if !ok {
		return
	}

	configs, err := s.storage.ListFunctionEventInvokeConfigs(r.Context(), name)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	page, nextMarker := pageAfter(configs, func(c *FunctionEventInvokeConfig) string { return c.FunctionArn },
		r.URL.Query().Get("Marker"), maxItems, maxEventInvokeConfigsPerPage)

	resp := listFunctionEventInvokeConfigsResponse{
		FunctionEventInvokeConfigs: make([]functionEventInvokeConfigResponse, 0, len(page)),
		NextMarker:                 nextMarker,
	}
	for _, config := range page {
		resp.FunctionEventInvokeConfigs = append(resp.FunctionEventInvokeConfigs, config.response())
	}

	writeJSONResponse(w, http.StatusOK, resp)
}

// eventInvokeTarget returns the function, version or alias a request on one
// event invoke config addresses. It writes the error response and returns false
// when the request cannot be served.
func eventInvokeTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := extractFunctionNameForListChild(r.URL.Path, pathSegmentEventInvokeConfig)
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return "", false
	}

	return qualifiedName(w, r, name)
}

// eventInvokeSettingsOf is eventInvokeTarget for a request that carries
// settings, which it returns too.
func eventInvokeSettingsOf(w http.ResponseWriter, r *http.Request) (string, *FunctionEventInvokeSettings, bool) {
	name, ok := eventInvokeTarget(w, r)
	if !ok {
		return "", nil, false
	}

	var settings FunctionEventInvokeSettings
	if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return "", nil, false
	}

	return name, &settings, true
}

// response returns c as the API reports it, with LastModified in Unix seconds.
func (c *FunctionEventInvokeConfig) response() functionEventInvokeConfigResponse {
	return functionEventInvokeConfigResponse{
		FunctionArn:                 c.FunctionArn,
		LastModified:                float64(c.LastModified.UnixMilli()) / 1000,
		FunctionEventInvokeSettings: c.FunctionEventInvokeSettings,
	}
}
