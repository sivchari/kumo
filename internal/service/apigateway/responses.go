package apigateway

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service/execapi"
)

const (
	msgInvalidResponseStatus = "Invalid Response status code specified"
	responseHeaderPrefix     = "method.response.header."
)

// statusCodePattern matches the status codes a response can have.
var statusCodePattern = regexp.MustCompile(`^[1-5]\d{2}$`)

// MethodResponse is a response a method declares.
type MethodResponse struct {
	StatusCode         string            `json:"statusCode"`
	ResponseParameters map[string]bool   `json:"responseParameters,omitempty"`
	ResponseModels     map[string]string `json:"responseModels,omitempty"`
}

// IntegrationResponse is what an integration that is not a proxy answers with.
type IntegrationResponse struct {
	StatusCode         string            `json:"statusCode"`
	SelectionPattern   string            `json:"selectionPattern,omitempty"`
	ResponseParameters map[string]string `json:"responseParameters,omitempty"`
	ResponseTemplates  map[string]string `json:"responseTemplates,omitempty"`
	ContentHandling    string            `json:"contentHandling,omitempty"`
}

func methodResponseNotFound() error {
	return &ServiceError{Code: errMethodNotFound, Message: msgInvalidResponseStatus}
}

// checkHeaderMappings refuses a response parameter that is not one of the
// headers the method response of the status code declares.
func (m *Method) checkHeaderMappings(response *IntegrationResponse) error {
	var declared map[string]bool
	if methodResponse := m.MethodResponses[response.StatusCode]; methodResponse != nil {
		declared = methodResponse.ResponseParameters
	}

	for parameter := range response.ResponseParameters {
		if _, ok := declared[parameter]; !ok || !strings.HasPrefix(parameter, responseHeaderPrefix) {
			return badRequest("Invalid mapping expression parameter specified: " + parameter)
		}
	}

	return nil
}

// mappingOf returns what the integration of method does with requests and
// responses, or nil for a proxy integration.
func mappingOf(method *Method) *execapi.Mapping {
	integration := method.MethodIntegration

	switch integration.Type {
	case execapi.TypeAWS, execapi.TypeHTTP, execapi.TypeMock:
	default:
		return nil
	}

	mapping := &execapi.Mapping{
		RequestTemplates:    integration.RequestTemplates,
		PassthroughBehavior: integration.PassthroughBehavior,
	}

	for code, response := range integration.IntegrationResponses {
		status, err := strconv.Atoi(code)
		if err != nil || response == nil {
			continue
		}

		mapping.Responses = append(mapping.Responses, execapi.IntegrationResponse{
			StatusCode:       status,
			SelectionPattern: response.SelectionPattern,
			Parameters:       response.ResponseParameters,
			Templates:        response.ResponseTemplates,
			Declared:         method.MethodResponses[code] != nil,
		})
	}

	return mapping
}

// responseRequest reads the body of a Put request of a response and the status
// code of its path, answering the request if either is not valid.
func responseRequest(w http.ResponseWriter, r *http.Request, body any) (string, bool) {
	code := r.PathValue("statusCode")
	if !statusCodePattern.MatchString(code) {
		writeError(w, errBadRequest, "Invalid status code specified", http.StatusBadRequest)

		return "", false
	}

	if err := json.NewDecoder(r.Body).Decode(body); err != nil {
		writeError(w, errBadRequest, "Invalid request body", http.StatusBadRequest)

		return "", false
	}

	return code, true
}

// changeMethod applies change to the method the path of r names, answering the
// request if that fails.
func (s *Service) changeMethod(w http.ResponseWriter, r *http.Request, change func(context.Context, *Method) error) bool {
	err := s.storage.ChangeMethod(
		r.Context(), r.PathValue("restApiId"), r.PathValue("resourceId"), r.PathValue("httpMethod"),
		func(method *Method) error { return change(r.Context(), method) })
	if err != nil {
		handleError(w, err)

		return false
	}

	return true
}

// method returns the method the path of r names, answering the request if
// there is none.
func (s *Service) method(w http.ResponseWriter, r *http.Request) (*Method, bool) {
	method, err := s.storage.GetMethod(
		r.Context(), r.PathValue("restApiId"), r.PathValue("resourceId"), r.PathValue("httpMethod"))
	if err != nil {
		handleError(w, err)

		return nil, false
	}

	return method, true
}

// PutMethodResponse handles the PutMethodResponse API.
func (s *Service) PutMethodResponse(w http.ResponseWriter, r *http.Request) {
	response := &MethodResponse{}

	code, ok := responseRequest(w, r, response)
	if !ok {
		return
	}

	response.StatusCode = code

	if s.changeMethod(w, r, func(_ context.Context, method *Method) error {
		if method.MethodResponses[code] != nil {
			return &ServiceError{Code: errConflict, Message: "Response already exists for this resource"}
		}

		if method.MethodResponses == nil {
			method.MethodResponses = map[string]*MethodResponse{}
		}

		method.MethodResponses[code] = response

		return nil
	}) {
		writeResponse(w, response, http.StatusCreated)
	}
}

// GetMethodResponse handles the GetMethodResponse API.
func (s *Service) GetMethodResponse(w http.ResponseWriter, r *http.Request) {
	method, ok := s.method(w, r)
	if !ok {
		return
	}

	response := method.MethodResponses[r.PathValue("statusCode")]
	if response == nil {
		handleError(w, methodResponseNotFound())

		return
	}

	writeResponse(w, response, http.StatusOK)
}

// UpdateMethodResponse handles the UpdateMethodResponse API.
func (s *Service) UpdateMethodResponse(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	var updated *MethodResponse

	if s.changeMethod(w, r, func(_ context.Context, method *Method) error {
		updated = method.MethodResponses[r.PathValue("statusCode")]
		if updated == nil {
			return methodResponseNotFound()
		}

		return applyPatch(updated, ops, patchMethodResponse)
	}) {
		writeResponse(w, updated, http.StatusOK)
	}
}

// DeleteMethodResponse handles the DeleteMethodResponse API.
func (s *Service) DeleteMethodResponse(w http.ResponseWriter, r *http.Request) {
	if s.changeMethod(w, r, func(_ context.Context, method *Method) error {
		code := r.PathValue("statusCode")
		if method.MethodResponses[code] == nil {
			return methodResponseNotFound()
		}

		delete(method.MethodResponses, code)

		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// integrationOf returns the integration of method.
func integrationOf(method *Method) (*Integration, error) {
	if method.MethodIntegration == nil {
		return nil, &ServiceError{Code: errMethodNotFound, Message: msgInvalidIntegrationID}
	}

	return method.MethodIntegration, nil
}

// integrationResponseOf returns the response of the integration of method with
// the status code.
func integrationResponseOf(method *Method, code string) (*IntegrationResponse, error) {
	integration, err := integrationOf(method)
	if err != nil {
		return nil, err
	}

	if integration.IntegrationResponses[code] == nil {
		return nil, methodResponseNotFound()
	}

	return integration.IntegrationResponses[code], nil
}

// PutIntegrationResponse handles the PutIntegrationResponse API.
func (s *Service) PutIntegrationResponse(w http.ResponseWriter, r *http.Request) {
	response := &IntegrationResponse{}

	code, ok := responseRequest(w, r, response)
	if !ok {
		return
	}

	response.StatusCode = code

	if s.changeMethod(w, r, func(_ context.Context, method *Method) error {
		integration, err := integrationOf(method)
		if err != nil {
			return err
		}

		if integration.IntegrationResponses == nil {
			integration.IntegrationResponses = map[string]*IntegrationResponse{}
		}

		integration.IntegrationResponses[code] = response

		return method.checkHeaderMappings(response)
	}) {
		writeResponse(w, response, http.StatusCreated)
	}
}

// GetIntegrationResponse handles the GetIntegrationResponse API.
func (s *Service) GetIntegrationResponse(w http.ResponseWriter, r *http.Request) {
	method, ok := s.method(w, r)
	if !ok {
		return
	}

	response, err := integrationResponseOf(method, r.PathValue("statusCode"))
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, response, http.StatusOK)
}

// UpdateIntegrationResponse handles the UpdateIntegrationResponse API.
func (s *Service) UpdateIntegrationResponse(w http.ResponseWriter, r *http.Request) {
	ops, ok := patchOperations(w, r)
	if !ok {
		return
	}

	var updated *IntegrationResponse

	if s.changeMethod(w, r, func(_ context.Context, method *Method) error {
		response, err := integrationResponseOf(method, r.PathValue("statusCode"))
		if err != nil {
			return err
		}

		updated = response
		if err := applyPatch(response, ops, patchIntegrationResponse); err != nil {
			return err
		}

		return method.checkHeaderMappings(response)
	}) {
		writeResponse(w, updated, http.StatusOK)
	}
}

// DeleteIntegrationResponse handles the DeleteIntegrationResponse API.
func (s *Service) DeleteIntegrationResponse(w http.ResponseWriter, r *http.Request) {
	if s.changeMethod(w, r, func(_ context.Context, method *Method) error {
		code := r.PathValue("statusCode")
		if _, err := integrationResponseOf(method, code); err != nil {
			return err
		}

		delete(method.MethodIntegration.IntegrationResponses, code)

		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// patchMethodResponse applies one operation of UpdateMethodResponse.
func patchMethodResponse(response *MethodResponse, op PatchOperation) error {
	member, key, err := op.entryOf()
	if err != nil {
		return err
	}

	switch member {
	case "responseModels":
		response.ResponseModels, err = patchEntry(op, response.ResponseModels, key, asText)
	case "responseParameters":
		response.ResponseParameters, err = patchEntry(op, response.ResponseParameters, key, strconv.ParseBool)
	default:
		err = op.invalid()
	}

	return err
}

// patchIntegrationResponse applies one operation of UpdateIntegrationResponse.
func patchIntegrationResponse(response *IntegrationResponse, op PatchOperation) error {
	switch op.Path {
	case "/selectionPattern":
		return op.text(&response.SelectionPattern)
	case "/contentHandling":
		return op.text(&response.ContentHandling)
	}

	member, key, err := op.entryOf()
	if err != nil {
		return err
	}

	switch member {
	case "responseParameters":
		response.ResponseParameters, err = patchEntry(op, response.ResponseParameters, key, asText)
	case "responseTemplates":
		response.ResponseTemplates, err = patchEntry(op, response.ResponseTemplates, key, asText)
	default:
		err = op.invalid()
	}

	return err
}
