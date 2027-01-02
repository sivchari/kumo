package apigateway

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errRestAPINotFound    = "NotFoundException"
	errResourceNotFound   = "NotFoundException"
	errMethodNotFound     = "NotFoundException"
	errDeploymentNotFound = "NotFoundException"
	errStageNotFound      = "NotFoundException"
	errAuthorizerNotFound = "NotFoundException"
	errBadRequest         = "BadRequestException"
	errConflict           = "ConflictException"

	msgInvalidRestAPIID    = "Invalid REST API identifier specified"
	msgInvalidResourceID   = "Invalid resource identifier specified"
	msgInvalidMethodID     = "Invalid method identifier specified"
	msgInvalidDeploymentID = "Invalid deployment identifier specified"
	msgInvalidAuthorizerID = "Invalid authorizer identifier specified"
	msgInvalidLimit        = "Invalid limit"

	msgInvalidStageID       = "Invalid stage identifier specified"
	msgInvalidIntegrationID = "Invalid integration identifier specified"
)

// Storage defines the API Gateway storage interface.
type Storage interface {
	CreateRestAPI(ctx context.Context, req *CreateRestAPIRequest) (*RestAPI, error)
	GetRestAPI(ctx context.Context, restAPIID string) (*RestAPI, error)
	GetRestAPIs(ctx context.Context, limit int32, position string) ([]*RestAPI, string, error)
	DeleteRestAPI(ctx context.Context, restAPIID string) error

	CreateResource(ctx context.Context, restAPIID, parentID, pathPart string) (*Resource, error)
	GetResource(ctx context.Context, restAPIID, resourceID string) (*Resource, error)
	GetResources(ctx context.Context, restAPIID string, limit int32, position string) ([]*Resource, string, error)
	DeleteResource(ctx context.Context, restAPIID, resourceID string) error

	PutMethod(ctx context.Context, restAPIID, resourceID, httpMethod string, req *PutMethodRequest) (*Method, error)
	DeleteMethod(ctx context.Context, restAPIID, resourceID, httpMethod string) error
	GetMethod(ctx context.Context, restAPIID, resourceID, httpMethod string) (*Method, error)

	PutIntegration(ctx context.Context, restAPIID, resourceID, httpMethod string, req *PutIntegrationRequest) (*Integration, error)
	GetIntegration(ctx context.Context, restAPIID, resourceID, httpMethod string) (*Integration, error)

	CreateDeployment(ctx context.Context, restAPIID string, req *CreateDeploymentRequest) (*Deployment, error)
	GetDeployment(ctx context.Context, restAPIID, deploymentID string) (*Deployment, error)
	GetDeployments(ctx context.Context, restAPIID string, limit int32, position string) ([]*Deployment, string, error)
	DeleteDeployment(ctx context.Context, restAPIID, deploymentID string) error

	CreateStage(ctx context.Context, restAPIID string, req *CreateStageRequest) (*Stage, error)
	GetStage(ctx context.Context, restAPIID, stageName string) (*Stage, error)
	GetStages(ctx context.Context, restAPIID string) ([]*Stage, error)
	DeleteStage(ctx context.Context, restAPIID, stageName string) error

	CreateAuthorizer(ctx context.Context, restAPIID string, req *CreateAuthorizerRequest) (*Authorizer, error)
	GetAuthorizer(ctx context.Context, restAPIID, authorizerID string) (*Authorizer, error)
	GetAuthorizers(ctx context.Context, restAPIID string) ([]*Authorizer, error)
	DeleteAuthorizer(ctx context.Context, restAPIID, authorizerID string) error

	UpdateRestAPI(ctx context.Context, restAPIID string, ops []PatchOperation) (*RestAPI, error)
	UpdateResource(ctx context.Context, restAPIID, resourceID string, ops []PatchOperation) (*Resource, error)
	UpdateMethod(ctx context.Context, restAPIID, resourceID, httpMethod string, ops []PatchOperation) (*Method, error)
	UpdateIntegration(
		ctx context.Context, restAPIID, resourceID, httpMethod string, ops []PatchOperation,
	) (*Integration, error)
	DeleteIntegration(ctx context.Context, restAPIID, resourceID, httpMethod string) error
	// ChangeMethod applies change to a copy of a method, which is stored
	// unless change fails.
	ChangeMethod(ctx context.Context, restAPIID, resourceID, httpMethod string, change func(*Method) error) error
	UpdateStage(ctx context.Context, restAPIID, stageName string, ops []PatchOperation) (*Stage, error)
	UpdateDeployment(ctx context.Context, restAPIID, deploymentID string, ops []PatchOperation) (*Deployment, error)
	UpdateAuthorizer(ctx context.Context, restAPIID, authorizerID string, ops []PatchOperation) (*Authorizer, error)

	GetTags(ctx context.Context, arn string) (map[string]string, error)
	TagResource(ctx context.Context, arn string, tags map[string]string) error
	UntagResource(ctx context.Context, arn string, keys []string) error
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu       sync.RWMutex            `json:"-"`
	RestAPIs map[string]*RestAPIData `json:"restApis"`
	dataDir  string
}

// RestAPIData holds REST API information and its resources.
type RestAPIData struct {
	API         *RestAPI               `json:"api"`
	Resources   map[string]*Resource   `json:"resources"` // keyed by resource ID
	Deployments map[string]*Deployment `json:"deployments"`
	Stages      map[string]*Stage      `json:"stages"`      // keyed by stage name
	Authorizers map[string]*Authorizer `json:"authorizers"` // keyed by authorizer ID
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		RestAPIs: make(map[string]*RestAPIData),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "apigateway", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.RestAPIs == nil {
		s.RestAPIs = make(map[string]*RestAPIData)
	}

	for _, api := range s.RestAPIs {
		if api != nil {
			api.initMaps()
			api.restoreRootResourceID()
		}
	}

	return nil
}

// initMaps makes the maps of a loaded REST API that its snapshot does not hold:
// Authorizers is absent from older ones, and a resource without methods is
// saved without its map.
func (d *RestAPIData) initMaps() {
	if d.Resources == nil {
		d.Resources = make(map[string]*Resource)
	}

	if d.Deployments == nil {
		d.Deployments = make(map[string]*Deployment)
	}

	if d.Stages == nil {
		d.Stages = make(map[string]*Stage)
	}

	if d.Authorizers == nil {
		d.Authorizers = make(map[string]*Authorizer)
	}

	for _, resource := range d.Resources {
		if resource != nil && resource.ResourceMethods == nil {
			resource.ResourceMethods = make(map[string]Method)
		}
	}
}

// restoreRootResourceID sets the root resource ID of the API, which snapshots
// do not hold, to that of the only resource without a parent.
func (d *RestAPIData) restoreRootResourceID() {
	if d.API == nil {
		return
	}

	for id, resource := range d.Resources {
		if resource != nil && resource.ParentID == "" {
			d.API.RootResourceID = id

			return
		}
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "apigateway", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "apigateway", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateRestAPI creates a new REST API.
func (s *MemoryStorage) CreateRestAPI(_ context.Context, req *CreateRestAPIRequest) (*RestAPI, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := generateID()
	rootResourceID := generateID()
	now := time.Now()

	api := &RestAPI{
		ID:                     id,
		Name:                   req.Name,
		Description:            req.Description,
		CreatedDate:            now,
		Version:                req.Version,
		APIKeySource:           cmp.Or(req.APIKeySource, apiKeySourceHeader),
		EndpointConfiguration:  endpointConfigurationOf(req),
		DisableExecuteAPIEndpt: req.DisableExecuteAPIEndpt,
		Tags:                   req.Tags,
		RootResourceID:         rootResourceID,
	}

	rootResource := &Resource{
		ID:              rootResourceID,
		Path:            "/",
		ResourceMethods: make(map[string]Method),
	}

	s.RestAPIs[id] = &RestAPIData{
		API:         api,
		Resources:   map[string]*Resource{rootResourceID: rootResource},
		Deployments: make(map[string]*Deployment),
		Stages:      make(map[string]*Stage),
		Authorizers: make(map[string]*Authorizer),
	}

	s.saveLocked()

	return api.clone(), nil
}

// GetRestAPI returns a REST API by ID.
func (s *MemoryStorage) GetRestAPI(_ context.Context, restAPIID string) (*RestAPI, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	return data.API.clone(), nil
}

// GetRestAPIs returns all REST APIs.
func (s *MemoryStorage) GetRestAPIs(_ context.Context, limit int32, position string) ([]*RestAPI, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	apis := make([]*RestAPI, 0, len(s.RestAPIs))
	for _, data := range s.RestAPIs {
		apis = append(apis, data.API.clone())
	}

	return pageOf(apis, func(api *RestAPI) string { return createdKey(api.CreatedDate, api.ID) }, limit, position)
}

// DeleteRestAPI deletes a REST API.
func (s *MemoryStorage) DeleteRestAPI(_ context.Context, restAPIID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.RestAPIs[restAPIID]; !exists {
		return &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	delete(s.RestAPIs, restAPIID)

	s.saveLocked()

	return nil
}

// CreateResource creates a new resource.
func (s *MemoryStorage) CreateResource(_ context.Context, restAPIID, parentID, pathPart string) (*Resource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	parent, exists := data.Resources[parentID]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	if err := data.checkPathPart(parentID, pathPart); err != nil {
		return nil, err
	}

	id := generateID()
	path := buildPath(parent.Path, pathPart)

	resource := &Resource{
		ID:              id,
		ParentID:        parentID,
		PathPart:        pathPart,
		Path:            path,
		ResourceMethods: make(map[string]Method),
	}

	data.Resources[id] = resource

	s.saveLocked()

	return resource.clone(), nil
}

// GetResource returns a resource by ID.
func (s *MemoryStorage) GetResource(_ context.Context, restAPIID, resourceID string) (*Resource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	return resource.clone(), nil
}

// GetResources returns all resources for a REST API.
func (s *MemoryStorage) GetResources(_ context.Context, restAPIID string, limit int32, position string) ([]*Resource, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, "", &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resources := make([]*Resource, 0, len(data.Resources))
	for _, r := range data.Resources {
		resources = append(resources, r.clone())
	}

	// Two resources can share a path in snapshots of earlier versions.
	return pageOf(resources, func(r *Resource) string { return r.Path + "\x00" + r.ID }, limit, position)
}

// DeleteResource deletes a resource.
func (s *MemoryStorage) DeleteResource(_ context.Context, restAPIID, resourceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	if resource.Path == "/" {
		return &ServiceError{Code: errBadRequest, Message: "Cannot delete root resource"}
	}

	data.removeResource(resourceID)

	s.saveLocked()

	return nil
}

// PutMethod creates or updates a method.
func (s *MemoryStorage) PutMethod(_ context.Context, restAPIID, resourceID, httpMethod string, req *PutMethodRequest) (*Method, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	if err := data.checkMethod(resource, httpMethod, req); err != nil {
		return nil, err
	}

	method := Method{
		HTTPMethod:          httpMethod,
		AuthorizationType:   req.AuthorizationType,
		AuthorizerID:        req.AuthorizerID,
		AuthorizationScopes: req.AuthorizationScopes,
		APIKeyRequired:      req.APIKeyRequired,
		OperationName:       req.OperationName,
		RequestParameters:   req.RequestParameters,
		RequestModels:       req.RequestModels,
		RequestValidatorID:  req.RequestValidatorID,
	}

	resource.ResourceMethods[httpMethod] = method

	s.saveLocked()

	return &method, nil
}

// GetMethod returns a method.
func (s *MemoryStorage) GetMethod(_ context.Context, restAPIID, resourceID, httpMethod string) (*Method, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	method, exists := resource.ResourceMethods[httpMethod]
	if !exists {
		return nil, &ServiceError{Code: errMethodNotFound, Message: msgInvalidMethodID}
	}

	method = method.clone()

	return &method, nil
}

// DeleteMethod removes a method from a resource.
func (s *MemoryStorage) DeleteMethod(_ context.Context, restAPIID, resourceID, httpMethod string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	if _, exists := resource.ResourceMethods[httpMethod]; !exists {
		return &ServiceError{Code: errMethodNotFound, Message: msgInvalidMethodID}
	}

	delete(resource.ResourceMethods, httpMethod)

	s.saveLocked()

	return nil
}

// PutIntegration creates or updates an integration.
func (s *MemoryStorage) PutIntegration(_ context.Context, restAPIID, resourceID, httpMethod string, req *PutIntegrationRequest) (*Integration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	method, exists := resource.ResourceMethods[httpMethod]
	if !exists {
		return nil, &ServiceError{Code: errMethodNotFound, Message: msgInvalidMethodID}
	}

	if err := checkIntegration(req); err != nil {
		return nil, err
	}

	integration := &Integration{
		Type:                req.Type,
		HTTPMethod:          req.HTTPMethod,
		URI:                 req.URI,
		ConnectionType:      connectionTypeOf(req),
		ConnectionID:        req.ConnectionID,
		PassthroughBehavior: req.PassthroughBehavior,
		ContentHandling:     req.ContentHandling,
		TimeoutInMillis:     req.TimeoutInMillis,
		CacheNamespace:      req.CacheNamespace,
		CacheKeyParameters:  req.CacheKeyParameters,
		RequestParameters:   req.RequestParameters,
		RequestTemplates:    req.RequestTemplates,
		Credentials:         req.Credentials,
	}

	method.MethodIntegration = integration
	resource.ResourceMethods[httpMethod] = method

	s.saveLocked()

	return integration.clone(), nil
}

// GetIntegration returns an integration.
func (s *MemoryStorage) GetIntegration(_ context.Context, restAPIID, resourceID, httpMethod string) (*Integration, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	resource, exists := data.Resources[resourceID]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	method, exists := resource.ResourceMethods[httpMethod]
	if !exists {
		return nil, &ServiceError{Code: errMethodNotFound, Message: msgInvalidMethodID}
	}

	if method.MethodIntegration == nil {
		return nil, &ServiceError{Code: errMethodNotFound, Message: "Integration not found"}
	}

	return method.MethodIntegration.clone(), nil
}

// CreateDeployment creates a new deployment.
func (s *MemoryStorage) CreateDeployment(_ context.Context, restAPIID string, req *CreateDeploymentRequest) (*Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	if err := data.checkDeployable(); err != nil {
		return nil, err
	}

	if req.StageName != "" {
		if err := checkStageName(req.StageName); err != nil {
			return nil, err
		}
	}

	id := generateID()
	now := time.Now()

	deployment := &Deployment{
		ID:          id,
		Description: req.Description,
		CreatedDate: now,
		Resources:   cloneResources(data.Resources),
		Authorizers: cloneAuthorizers(data.Authorizers),
	}

	data.Deployments[id] = deployment

	if req.StageName != "" {
		data.deployToStage(req, id, now)
	}

	s.saveLocked()

	return deployment.clone(), nil
}

// deployToStage points the stage of req at the deployment, creating the stage
// if there is none. A stage that exists keeps everything else, except that
// variables given in req replace its own.
func (d *RestAPIData) deployToStage(req *CreateDeploymentRequest, deploymentID string, now time.Time) {
	stage, exists := d.Stages[req.StageName]
	if !exists {
		stage = &Stage{
			StageName:           req.StageName,
			Description:         req.StageDescription,
			CacheClusterEnabled: req.CacheClusterEnabled,
			CacheClusterSize:    req.CacheClusterSize,
			CreatedDate:         now,
			TracingEnabled:      req.TracingEnabled,
		}
		d.Stages[req.StageName] = stage
	}

	stage.DeploymentID = deploymentID
	stage.LastUpdatedDate = now

	if req.Variables != nil {
		stage.Variables = req.Variables
	}
}

// GetDeployment returns a deployment.
func (s *MemoryStorage) GetDeployment(_ context.Context, restAPIID, deploymentID string) (*Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	deployment, exists := data.Deployments[deploymentID]
	if !exists {
		return nil, &ServiceError{Code: errDeploymentNotFound, Message: msgInvalidDeploymentID}
	}

	return deployment.clone(), nil
}

// GetDeployments returns all deployments.
func (s *MemoryStorage) GetDeployments(_ context.Context, restAPIID string, limit int32, position string) ([]*Deployment, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, "", &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	deployments := make([]*Deployment, 0, len(data.Deployments))
	for _, d := range data.Deployments {
		deployments = append(deployments, d.clone())
	}

	return pageOf(deployments, func(d *Deployment) string { return createdKey(d.CreatedDate, d.ID) }, limit, position)
}

// DeleteDeployment deletes a deployment.
func (s *MemoryStorage) DeleteDeployment(_ context.Context, restAPIID, deploymentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	if _, exists := data.Deployments[deploymentID]; !exists {
		return &ServiceError{Code: errDeploymentNotFound, Message: msgInvalidDeploymentID}
	}

	for _, stage := range data.Stages {
		if stage.DeploymentID == deploymentID {
			return &ServiceError{
				Code:    errBadRequest,
				Message: "Active stages pointing to this deployment must be moved or deleted",
			}
		}
	}

	delete(data.Deployments, deploymentID)

	s.saveLocked()

	return nil
}

// CreateStage creates a new stage.
func (s *MemoryStorage) CreateStage(_ context.Context, restAPIID string, req *CreateStageRequest) (*Stage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	if _, exists := data.Deployments[req.DeploymentID]; !exists {
		return nil, &ServiceError{Code: errDeploymentNotFound, Message: msgInvalidDeploymentID}
	}

	if err := checkStageName(req.StageName); err != nil {
		return nil, err
	}

	if _, exists := data.Stages[req.StageName]; exists {
		return nil, &ServiceError{Code: errConflict, Message: "Stage already exists"}
	}

	now := time.Now()

	stage := &Stage{
		StageName:           req.StageName,
		DeploymentID:        req.DeploymentID,
		Description:         req.Description,
		CacheClusterEnabled: req.CacheClusterEnabled,
		CacheClusterSize:    req.CacheClusterSize,
		CreatedDate:         now,
		LastUpdatedDate:     now,
		Tags:                req.Tags,
		Variables:           req.Variables,
		TracingEnabled:      req.TracingEnabled,
	}

	data.Stages[req.StageName] = stage

	s.saveLocked()

	return stage.clone(), nil
}

// GetStage returns a stage.
func (s *MemoryStorage) GetStage(_ context.Context, restAPIID, stageName string) (*Stage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	stage, exists := data.Stages[stageName]
	if !exists {
		return nil, &ServiceError{Code: errStageNotFound, Message: msgInvalidStageID}
	}

	return stage.clone(), nil
}

// GetStages returns all stages.
func (s *MemoryStorage) GetStages(_ context.Context, restAPIID string) ([]*Stage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	var stages []*Stage

	for _, name := range slices.Sorted(maps.Keys(data.Stages)) {
		stages = append(stages, data.Stages[name].clone())
	}

	return stages, nil
}

// DeleteStage deletes a stage.
func (s *MemoryStorage) DeleteStage(_ context.Context, restAPIID, stageName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	if _, exists := data.Stages[stageName]; !exists {
		return &ServiceError{Code: errStageNotFound, Message: msgInvalidStageID}
	}

	delete(data.Stages, stageName)

	s.saveLocked()

	return nil
}

// CreateAuthorizer creates a new authorizer for a REST API.
func (s *MemoryStorage) CreateAuthorizer(_ context.Context, restAPIID string, req *CreateAuthorizerRequest) (*Authorizer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	authorizer := &Authorizer{
		ID:                           generateID(),
		RestAPIID:                    restAPIID,
		Name:                         req.Name,
		Type:                         req.Type,
		ProviderARNs:                 req.ProviderARNs,
		AuthorizerURI:                req.AuthorizerURI,
		IdentitySource:               req.IdentitySource,
		IdentityValidationExpression: req.IdentityValidationExpression,
		AuthorizerResultTTLInSeconds: req.resolvedTTL(),
		AuthorizerCredentials:        req.AuthorizerCredentials,
	}

	if data.Authorizers == nil {
		data.Authorizers = make(map[string]*Authorizer)
	}

	data.Authorizers[authorizer.ID] = authorizer

	s.saveLocked()

	return authorizer.clone(), nil
}

// GetAuthorizer returns an authorizer by ID.
func (s *MemoryStorage) GetAuthorizer(_ context.Context, restAPIID, authorizerID string) (*Authorizer, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	authorizer, exists := data.Authorizers[authorizerID]
	if !exists {
		return nil, &ServiceError{Code: errAuthorizerNotFound, Message: msgInvalidAuthorizerID}
	}

	return authorizer.clone(), nil
}

// GetAuthorizers returns all authorizers for a REST API.
func (s *MemoryStorage) GetAuthorizers(_ context.Context, restAPIID string) ([]*Authorizer, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return nil, &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	authorizers := make([]*Authorizer, 0, len(data.Authorizers))
	for _, a := range data.Authorizers {
		authorizers = append(authorizers, a.clone())
	}

	return authorizers, nil
}

// DeleteAuthorizer deletes an authorizer.
func (s *MemoryStorage) DeleteAuthorizer(_ context.Context, restAPIID, authorizerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.RestAPIs[restAPIID]
	if !exists {
		return &ServiceError{Code: errRestAPINotFound, Message: msgInvalidRestAPIID}
	}

	if _, exists := data.Authorizers[authorizerID]; !exists {
		return &ServiceError{Code: errAuthorizerNotFound, Message: msgInvalidAuthorizerID}
	}

	delete(data.Authorizers, authorizerID)

	s.saveLocked()

	return nil
}

// generateID generates a unique ID.
func generateID() string {
	return uuid.New().String()[:10]
}

// buildPath builds a full path from parent path and path part.
func buildPath(parentPath, pathPart string) string {
	if parentPath == "/" {
		return "/" + pathPart
	}

	return fmt.Sprintf("%s/%s", parentPath, pathPart)
}
