package apigateway

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
)

// UpdateRestAPI applies ops to a REST API.
func (s *MemoryStorage) UpdateRestAPI(_ context.Context, restAPIID string, ops []PatchOperation) (*RestAPI, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.apiLocked(restAPIID)
	if err != nil {
		return nil, err
	}

	next := data.API.clone()
	if err := applyPatch(next, ops, patchRestAPI); err != nil {
		return nil, err
	}

	data.API = next

	s.saveLocked()

	return next.clone(), nil
}

// UpdateResource applies ops to a resource, which moves or renames it and with
// it everything below.
func (s *MemoryStorage) UpdateResource(_ context.Context, restAPIID, resourceID string, ops []PatchOperation) (*Resource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, resource, err := s.resourceLocked(restAPIID, resourceID)
	if err != nil {
		return nil, err
	}

	next := *resource
	if err := applyPatch(&next, ops, patchResource); err != nil {
		return nil, err
	}

	if next.ParentID != resource.ParentID || next.PathPart != resource.PathPart {
		if err := data.moveResource(resource, next.ParentID, next.PathPart); err != nil {
			return nil, err
		}

		s.saveLocked()
	}

	return resource.clone(), nil
}

// UpdateMethod applies ops to a method.
func (s *MemoryStorage) UpdateMethod(
	_ context.Context, restAPIID, resourceID, httpMethod string, ops []PatchOperation,
) (*Method, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, resource, method, err := s.methodLocked(restAPIID, resourceID, httpMethod)
	if err != nil {
		return nil, err
	}

	next := method.clone()
	if err := applyPatch(&next, ops, patchMethod); err != nil {
		return nil, err
	}

	if err := data.checkMethodAuthorizer(next.AuthorizationType, next.AuthorizerID); err != nil {
		return nil, err
	}

	resource.ResourceMethods[httpMethod] = next

	s.saveLocked()

	next = next.clone()

	return &next, nil
}

// UpdateIntegration applies ops to the integration of a method.
func (s *MemoryStorage) UpdateIntegration(
	_ context.Context, restAPIID, resourceID, httpMethod string, ops []PatchOperation,
) (*Integration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	resource, method, err := s.integrationLocked(restAPIID, resourceID, httpMethod)
	if err != nil {
		return nil, err
	}

	next := method.MethodIntegration.clone()
	if err := applyPatch(next, ops, patchIntegration); err != nil {
		return nil, err
	}

	if err := checkIntegration(&PutIntegrationRequest{Type: next.Type, HTTPMethod: next.HTTPMethod, URI: next.URI}); err != nil {
		return nil, err
	}

	method.MethodIntegration = next
	resource.ResourceMethods[httpMethod] = method

	s.saveLocked()

	return next.clone(), nil
}

// ChangeMethod applies change to a copy of a method, which is stored unless
// change fails.
func (s *MemoryStorage) ChangeMethod(
	_ context.Context, restAPIID, resourceID, httpMethod string, change func(*Method) error,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, resource, method, err := s.methodLocked(restAPIID, resourceID, httpMethod)
	if err != nil {
		return err
	}

	next := method.clone()
	if err := change(&next); err != nil {
		return err
	}

	resource.ResourceMethods[httpMethod] = next

	s.saveLocked()

	return nil
}

// DeleteIntegration removes the integration of a method.
func (s *MemoryStorage) DeleteIntegration(_ context.Context, restAPIID, resourceID, httpMethod string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	resource, method, err := s.integrationLocked(restAPIID, resourceID, httpMethod)
	if err != nil {
		return err
	}

	method.MethodIntegration = nil
	resource.ResourceMethods[httpMethod] = method

	s.saveLocked()

	return nil
}

// UpdateStage applies ops to a stage.
func (s *MemoryStorage) UpdateStage(_ context.Context, restAPIID, stageName string, ops []PatchOperation) (*Stage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.apiLocked(restAPIID)
	if err != nil {
		return nil, err
	}

	stage, exists := data.Stages[stageName]
	if !exists {
		return nil, &ServiceError{Code: errStageNotFound, Message: msgInvalidStageID}
	}

	next := stage.clone()
	if err := applyPatch(next, ops, patchStage); err != nil {
		return nil, err
	}

	if _, exists := data.Deployments[next.DeploymentID]; !exists && next.DeploymentID != stage.DeploymentID {
		return nil, badRequest(msgInvalidDeploymentID)
	}

	next.LastUpdatedDate = time.Now()
	data.Stages[stageName] = next

	s.saveLocked()

	return next.clone(), nil
}

// UpdateDeployment applies ops to a deployment.
func (s *MemoryStorage) UpdateDeployment(
	_ context.Context, restAPIID, deploymentID string, ops []PatchOperation,
) (*Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.apiLocked(restAPIID)
	if err != nil {
		return nil, err
	}

	deployment, exists := data.Deployments[deploymentID]
	if !exists {
		return nil, &ServiceError{Code: errDeploymentNotFound, Message: msgInvalidDeploymentID}
	}

	next := deployment.clone()
	if err := applyPatch(next, ops, patchDeployment); err != nil {
		return nil, err
	}

	data.Deployments[deploymentID] = next

	s.saveLocked()

	return next.clone(), nil
}

// UpdateAuthorizer applies ops to an authorizer.
func (s *MemoryStorage) UpdateAuthorizer(
	_ context.Context, restAPIID, authorizerID string, ops []PatchOperation,
) (*Authorizer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := s.apiLocked(restAPIID)
	if err != nil {
		return nil, err
	}

	authorizer, exists := data.Authorizers[authorizerID]
	if !exists {
		return nil, &ServiceError{Code: errAuthorizerNotFound, Message: msgInvalidAuthorizerID}
	}

	next := authorizer.clone()
	if err := applyPatch(next, ops, patchAuthorizer); err != nil {
		return nil, err
	}

	if message := validateAuthorizer(next.createRequest()); message != "" {
		return nil, badRequest(message)
	}

	data.Authorizers[authorizerID] = next

	s.saveLocked()

	return next.clone(), nil
}

// createRequest returns the request that would make an authorizer like a.
func (a *Authorizer) createRequest() *CreateAuthorizerRequest {
	ttl := a.AuthorizerResultTTLInSeconds

	return &CreateAuthorizerRequest{
		Name:                         a.Name,
		Type:                         a.Type,
		IdentitySource:               a.IdentitySource,
		AuthorizerResultTTLInSeconds: &ttl,
	}
}

// GetTags returns the tags of the resource arn names.
func (s *MemoryStorage) GetTags(_ context.Context, arn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tags, err := s.taggedLocked(arn, false)
	if err != nil {
		return nil, err
	}

	return maps.Clone(tags), nil
}

// TagResource adds tags to the resource arn names, replacing those of the same
// keys.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tagged, err := s.taggedLocked(arn, true)
	if err != nil {
		return err
	}

	maps.Copy(tagged, tags)

	s.saveLocked()

	return nil
}

// UntagResource removes the tags of keys from the resource arn names.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tagged, err := s.taggedLocked(arn, false)
	if err != nil {
		return err
	}

	maps.DeleteFunc(tagged, func(key, _ string) bool { return slices.Contains(keys, key) })

	s.saveLocked()

	return nil
}

// taggedLocked returns the tags of the REST API or stage arn names, for the
// caller to change. With create, a resource that has none gets a map for them.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/arn-format-reference.html
func (s *MemoryStorage) taggedLocked(arn string, create bool) (map[string]string, error) {
	_, path, _ := strings.Cut(arn, "::/")
	parts := strings.Split(path, "/")
	unknown := &ServiceError{Code: errRestAPINotFound, Message: "Invalid resource identifier specified: " + arn}

	if len(parts) < 2 || parts[0] != "restapis" || s.RestAPIs[parts[1]] == nil {
		return nil, unknown
	}

	data := s.RestAPIs[parts[1]]

	if len(parts) == 2 {
		if data.API.Tags == nil && create {
			data.API.Tags = map[string]string{}
		}

		return data.API.Tags, nil
	}

	if len(parts) != 4 || parts[2] != "stages" || data.Stages[parts[3]] == nil {
		return nil, unknown
	}

	stage := data.Stages[parts[3]]
	if stage.Tags == nil && create {
		stage.Tags = map[string]string{}
	}

	return stage.Tags, nil
}

// apiLocked returns the REST API restAPIID.
func (s *MemoryStorage) apiLocked(restAPIID string) (*RestAPIData, error) {
	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	return data, nil
}

// resourceLocked returns a resource and its REST API.
func (s *MemoryStorage) resourceLocked(restAPIID, resourceID string) (*RestAPIData, *Resource, error) {
	data, err := s.apiLocked(restAPIID)
	if err != nil {
		return nil, nil, err
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return nil, nil, &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	return data, resource, nil
}

// methodLocked returns a method with its resource and REST API. The method is a
// copy of the map entry: the caller stores it back to change it.
func (s *MemoryStorage) methodLocked(restAPIID, resourceID, httpMethod string) (*RestAPIData, *Resource, Method, error) {
	data, resource, err := s.resourceLocked(restAPIID, resourceID)
	if err != nil {
		return nil, nil, Method{}, err
	}

	method, exists := resource.ResourceMethods[httpMethod]
	if !exists {
		return nil, nil, Method{}, &ServiceError{Code: errMethodNotFound, Message: msgInvalidMethodID}
	}

	return data, resource, method, nil
}

// integrationLocked returns a method that has an integration, and its resource.
func (s *MemoryStorage) integrationLocked(restAPIID, resourceID, httpMethod string) (*Resource, Method, error) {
	_, resource, method, err := s.methodLocked(restAPIID, resourceID, httpMethod)
	if err == nil && method.MethodIntegration == nil {
		err = &ServiceError{Code: errMethodNotFound, Message: msgInvalidIntegrationID}
	}

	return resource, method, err
}
