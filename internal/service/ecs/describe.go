package ecs

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

const (
	includeTags = "TAGS"

	// maxDescribedServices is how many services one request may describe.
	maxDescribedServices = 10

	defaultListedServices = 10
	maxListed             = 100
)

// DescribeServices handles the DescribeServices action.
func (s *Service) DescribeServices(w http.ResponseWriter, r *http.Request) {
	var req DescribeServicesRequest
	if !readRequest(w, r, &req) {
		return
	}

	if len(req.Services) == 0 || len(req.Services) > maxDescribedServices {
		writeECSError(w, errInvalidParameter, "Specify between 1 and 10 services", http.StatusBadRequest)

		return
	}

	services, failures, err := s.storage.DescribeServices(r.Context(), req.Cluster, req.Services)
	if err != nil {
		handleECSError(w, err)

		return
	}

	if !slices.Contains(req.Include, includeTags) {
		for i := range services {
			services[i].Tags = nil
		}
	}

	writeJSONResponse(w, DescribeServicesResponse{Services: services, Failures: failures})
}

// ListServices handles the ListServices action.
func (s *Service) ListServices(w http.ResponseWriter, r *http.Request) {
	var req ListServicesRequest
	if !readRequest(w, r, &req) {
		return
	}

	arns, err := s.storage.ListServices(r.Context(), &req)
	if err != nil {
		handleECSError(w, err)

		return
	}

	page, next, err := pageOfArns(arns, req.MaxResults, req.NextToken, defaultListedServices)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, ListServicesResponse{ServiceArns: page, NextToken: next})
}

// ListTasks handles the ListTasks action.
func (s *Service) ListTasks(w http.ResponseWriter, r *http.Request) {
	var req ListTasksRequest
	if !readRequest(w, r, &req) {
		return
	}

	arns, err := s.storage.ListTasks(r.Context(), &req)
	if err != nil {
		handleECSError(w, err)

		return
	}

	page, next, err := pageOfArns(arns, req.MaxResults, req.NextToken, maxListed)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, ListTasksResponse{TaskArns: page, NextToken: next})
}

// DescribeTaskDefinition handles the DescribeTaskDefinition action.
func (s *Service) DescribeTaskDefinition(w http.ResponseWriter, r *http.Request) {
	var req DescribeTaskDefinitionRequest
	if !readRequest(w, r, &req) {
		return
	}

	if req.TaskDefinition == "" {
		writeECSError(w, errInvalidParameter, "TaskDefinition is required", http.StatusBadRequest)

		return
	}

	definition, err := s.storage.DescribeTaskDefinition(r.Context(), req.TaskDefinition)
	if err != nil {
		handleECSError(w, err)

		return
	}

	// The tags of a task definition are reported beside it.
	var tags []Tag
	if slices.Contains(req.Include, includeTags) {
		tags = definition.Tags
	}

	writeJSONResponse(w, DescribeTaskDefinitionResponse{TaskDefinition: definition.reported(), Tags: tags})
}

// pageOfArns returns the page of the sorted ARNs after the token, and the token
// of the next one.
func pageOfArns(arns []string, maxResults int, token string, size int) ([]string, string, error) {
	return pageOf(arns, maxResults, token, size, strings.Compare)
}

// pageOf is pageOfArns for names in the order of compare.
func pageOf(arns []string, maxResults int, token string, size int, compare func(a, b string) int) ([]string, string, error) {
	if maxResults < 0 || maxResults > maxListed {
		return nil, "", &Error{Code: errInvalidParameter, Message: "maxResults must be between 1 and 100"}
	}

	if maxResults > 0 {
		size = maxResults
	}

	if token != "" {
		start, found := slices.BinarySearchFunc(arns, token, compare)
		if found {
			start++
		}

		arns = arns[start:]
	}

	if len(arns) <= size {
		return arns, "", nil
	}

	return arns[:size], arns[size-1], nil
}

// readRequest decodes the body into req, answering the request if it cannot.
func readRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := service.ReadJSONRequest(r, req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return false
	}

	return true
}

// handleECSError answers with the error of an action.
func handleECSError(w http.ResponseWriter, err error) {
	var ecsErr *Error
	if errors.As(err, &ecsErr) {
		writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

		return
	}

	writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)
}
