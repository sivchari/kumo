package apigateway

import (
	"encoding/json"
	"net/http"
)

// patchOperations reads the operations of an Update request, answering it if its
// body is not one.
func patchOperations(w http.ResponseWriter, r *http.Request) ([]PatchOperation, bool) {
	var req PatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, errBadRequest, "Invalid request body", http.StatusBadRequest)

		return nil, false
	}

	return req.PatchOperations, true
}

// UpdateRestAPI handles the UpdateRestApi API.
func (s *Service) UpdateRestAPI(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	api, err := s.storage.UpdateRestAPI(r.Context(), r.PathValue("restApiId"), ops)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toRestAPIResponse(api), http.StatusOK)
}

// UpdateResource handles the UpdateResource API.
func (s *Service) UpdateResource(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	resource, err := s.storage.UpdateResource(r.Context(), r.PathValue("restApiId"), r.PathValue("resourceId"), ops)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toResourceResponse(resource), http.StatusOK)
}

// UpdateMethod handles the UpdateMethod API.
func (s *Service) UpdateMethod(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	method, err := s.storage.UpdateMethod(
		r.Context(), r.PathValue("restApiId"), r.PathValue("resourceId"), r.PathValue("httpMethod"), ops)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toMethodOutput(method), http.StatusOK)
}

// UpdateIntegration handles the UpdateIntegration API.
func (s *Service) UpdateIntegration(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	integration, err := s.storage.UpdateIntegration(
		r.Context(), r.PathValue("restApiId"), r.PathValue("resourceId"), r.PathValue("httpMethod"), ops)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toIntegrationOutput(integration), http.StatusOK)
}

// DeleteIntegration handles the DeleteIntegration API.
func (s *Service) DeleteIntegration(w http.ResponseWriter, r *http.Request) {
	err := s.storage.DeleteIntegration(
		r.Context(), r.PathValue("restApiId"), r.PathValue("resourceId"), r.PathValue("httpMethod"))
	if err != nil {
		handleError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UpdateStage handles the UpdateStage API.
func (s *Service) UpdateStage(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	stage, err := s.storage.UpdateStage(r.Context(), r.PathValue("restApiId"), r.PathValue("stageName"), ops)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toStageResponse(stage), http.StatusOK)
}

// UpdateDeployment handles the UpdateDeployment API.
func (s *Service) UpdateDeployment(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	deployment, err := s.storage.UpdateDeployment(
		r.Context(), r.PathValue("restApiId"), r.PathValue("deploymentId"), ops)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toDeploymentResponse(deployment), http.StatusOK)
}

// UpdateAuthorizer handles the UpdateAuthorizer API.
func (s *Service) UpdateAuthorizer(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	authorizer, err := s.storage.UpdateAuthorizer(
		r.Context(), r.PathValue("restApiId"), r.PathValue("authorizerId"), ops)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toAuthorizerResponse(authorizer), http.StatusOK)
}

// TagsResponse represents a GetTags response.
type TagsResponse struct {
	Tags map[string]string `json:"tags"`
}

// GetTags handles the GetTags API.
func (s *Service) GetTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.storage.GetTags(r.Context(), r.PathValue("arn"))
	if err != nil {
		handleError(w, err)

		return
	}

	if tags == nil {
		tags = map[string]string{}
	}

	writeResponse(w, &TagsResponse{Tags: tags}, http.StatusOK)
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagsResponse
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, errBadRequest, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := s.storage.TagResource(r.Context(), r.PathValue("arn"), req.Tags); err != nil {
		handleError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	if err := s.storage.UntagResource(r.Context(), r.PathValue("arn"), r.URL.Query()["tagKeys"]); err != nil {
		handleError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
