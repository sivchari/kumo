package apigatewayv2

import (
	"context"
	"encoding/json"
	"net/http"
)

// Change applies change to the API apiID and saves it. change must leave the
// API as it was when it fails.
func (s *MemoryStorage) Change(_ context.Context, apiID string, change func(*APIData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.APIs[apiID]
	if !exists {
		return &ServiceError{Code: errNotFound, Message: msgInvalidAPIID}
	}

	if err := change(data); err != nil {
		return err
	}

	s.saveLocked()

	return nil
}

// stage returns the stage called name.
func (d *APIData) stage(name string) (*Stage, error) {
	stage := d.Stages[name]
	if stage == nil {
		return nil, &ServiceError{Code: errNotFound, Message: msgInvalidStageID}
	}

	return stage, nil
}

// remove answers a Delete request whose change removes something from an API.
func (s *Service) remove(w http.ResponseWriter, r *http.Request, change func(*APIData) error) {
	if err := s.storage.Change(r.Context(), r.PathValue("apiId"), change); err != nil {
		handleError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// DeleteCorsConfiguration handles the DeleteCorsConfiguration API.
func (s *Service) DeleteCorsConfiguration(w http.ResponseWriter, r *http.Request) {
	s.remove(w, r, func(data *APIData) error {
		data.API.CorsConfiguration = nil

		return nil
	})
}

// DeleteAccessLogSettings handles the DeleteAccessLogSettings API.
func (s *Service) DeleteAccessLogSettings(w http.ResponseWriter, r *http.Request) {
	s.remove(w, r, func(data *APIData) error {
		stage, err := data.stage(r.PathValue("stageName"))
		if err != nil {
			return err
		}

		stage.AccessLogSettings = nil

		return nil
	})
}

// DeleteRouteSettings handles the DeleteRouteSettings API.
func (s *Service) DeleteRouteSettings(w http.ResponseWriter, r *http.Request) {
	s.remove(w, r, func(data *APIData) error {
		stage, err := data.stage(r.PathValue("stageName"))
		if err != nil {
			return err
		}

		routeKey := r.PathValue("routeKey")
		if _, exists := stage.RouteSettings[routeKey]; !exists {
			return &ServiceError{Code: errNotFound, Message: "Unable to find route settings for route key " + routeKey}
		}

		delete(stage.RouteSettings, routeKey)

		return nil
	})
}

// DeleteRouteRequestParameter handles the DeleteRouteRequestParameter API.
func (s *Service) DeleteRouteRequestParameter(w http.ResponseWriter, r *http.Request) {
	s.remove(w, r, func(data *APIData) error {
		route := data.Routes[r.PathValue("routeId")]
		if route == nil {
			return &ServiceError{Code: errNotFound, Message: msgInvalidRouteID}
		}

		key := r.PathValue("requestParameterKey")
		if _, exists := route.RequestParameters[key]; !exists {
			return &ServiceError{Code: errNotFound, Message: "Invalid request parameter key specified: " + key}
		}

		delete(route.RequestParameters, key)

		return nil
	})
}

// UpdateDeployment handles the UpdateDeployment API, which changes the
// description.
func (s *Service) UpdateDeployment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Description *string `json:"description"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, errBadRequest, "Invalid request body", http.StatusBadRequest)

		return
	}

	var updated *Deployment

	err := s.storage.Change(r.Context(), r.PathValue("apiId"), func(data *APIData) error {
		deployment := data.Deployments[r.PathValue("deploymentId")]
		if deployment == nil {
			return &ServiceError{Code: errNotFound, Message: msgInvalidDeploymentID}
		}

		if req.Description != nil {
			deployment.Description = *req.Description
		}

		updated = deployment.clone()

		return nil
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, toDeploymentResponse(updated), http.StatusOK)
}
