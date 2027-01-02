// Package apigateway provides API Gateway service emulation for kumo.
package apigateway

import (
	"fmt"
	"io"
	"os"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/execapi"
)

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the API Gateway service.
type Service struct {
	storage Storage
	baseURL string
	// authorizers invokes Lambda authorizers, caching their responses for
	// their authorizerResultTtlInSeconds.
	authorizers execapi.Authorizers
}

// New creates a new API Gateway service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return "apigateway"
}

// RegisterRoutes registers the AWS-faithful API Gateway routes.
func (s *Service) RegisterRoutes(r service.Router) {
	s.registerAPIRoutes(r)
}

// SigningName returns the SigV4 credential scope service name, shared with
// API Gateway v2.
func (s *Service) SigningName() string {
	return "apigateway"
}

// registerAPIRoutes registers the API Gateway routes.
func (s *Service) registerAPIRoutes(r service.Router) {
	s.registerUpdateRoutes(r)

	// REST API routes.
	r.HandleFunc("POST", "/restapis", s.CreateRestAPI)
	r.HandleFunc("GET", "/restapis", s.GetRestAPIs)
	r.HandleFunc("GET", "/restapis/{restApiId}", s.GetRestAPI)
	r.HandleFunc("DELETE", "/restapis/{restApiId}", s.DeleteRestAPI)

	// Resource routes.
	r.HandleFunc("POST", "/restapis/{restApiId}/resources/{parentId}", s.CreateResource)
	r.HandleFunc("GET", "/restapis/{restApiId}/resources", s.GetResources)
	r.HandleFunc("GET", "/restapis/{restApiId}/resources/{resourceId}", s.GetResource)
	r.HandleFunc("DELETE", "/restapis/{restApiId}/resources/{resourceId}", s.DeleteResource)

	// Method routes.
	r.HandleFunc("PUT", "/restapis/{restApiId}/resources/{resourceId}/methods/{httpMethod}", s.PutMethod)
	r.HandleFunc("GET", "/restapis/{restApiId}/resources/{resourceId}/methods/{httpMethod}", s.GetMethod)
	r.HandleFunc("DELETE", "/restapis/{restApiId}/resources/{resourceId}/methods/{httpMethod}", s.DeleteMethod)

	// Integration routes.
	r.HandleFunc("PUT", "/restapis/{restApiId}/resources/{resourceId}/methods/{httpMethod}/integration", s.PutIntegration)
	r.HandleFunc("GET", "/restapis/{restApiId}/resources/{resourceId}/methods/{httpMethod}/integration", s.GetIntegration)

	// Deployment routes.
	r.HandleFunc("POST", "/restapis/{restApiId}/deployments", s.CreateDeployment)
	r.HandleFunc("GET", "/restapis/{restApiId}/deployments", s.GetDeployments)
	r.HandleFunc("GET", "/restapis/{restApiId}/deployments/{deploymentId}", s.GetDeployment)
	r.HandleFunc("DELETE", "/restapis/{restApiId}/deployments/{deploymentId}", s.DeleteDeployment)

	// Stage routes.
	r.HandleFunc("POST", "/restapis/{restApiId}/stages", s.CreateStage)
	r.HandleFunc("GET", "/restapis/{restApiId}/stages", s.GetStages)
	r.HandleFunc("GET", "/restapis/{restApiId}/stages/{stageName}", s.GetStage)
	r.HandleFunc("DELETE", "/restapis/{restApiId}/stages/{stageName}", s.DeleteStage)

	// Authorizer routes.
	r.HandleFunc("POST", "/restapis/{restApiId}/authorizers", s.CreateAuthorizer)
	r.HandleFunc("GET", "/restapis/{restApiId}/authorizers", s.GetAuthorizers)
	r.HandleFunc("GET", "/restapis/{restApiId}/authorizers/{authorizerId}", s.GetAuthorizer)
	r.HandleFunc("DELETE", "/restapis/{restApiId}/authorizers/{authorizerId}", s.DeleteAuthorizer)
}

// registerUpdateRoutes registers the routes that change what exists, and those
// of tags.
func (s *Service) registerUpdateRoutes(r service.Router) {
	const (
		api    = "/restapis/{restApiId}"
		method = api + "/resources/{resourceId}/methods/{httpMethod}"
	)

	r.HandleFunc("PATCH", api, s.UpdateRestAPI)
	r.HandleFunc("PATCH", api+"/resources/{resourceId}", s.UpdateResource)
	r.HandleFunc("PATCH", method, s.UpdateMethod)
	r.HandleFunc("PATCH", method+"/integration", s.UpdateIntegration)
	r.HandleFunc("DELETE", method+"/integration", s.DeleteIntegration)
	r.HandleFunc("PATCH", api+"/stages/{stageName}", s.UpdateStage)
	r.HandleFunc("PATCH", api+"/deployments/{deploymentId}", s.UpdateDeployment)
	r.HandleFunc("PATCH", api+"/authorizers/{authorizerId}", s.UpdateAuthorizer)

	const (
		methodResponse      = method + "/responses/{statusCode}"
		integrationResponse = method + "/integration/responses/{statusCode}"
	)

	r.HandleFunc("PUT", methodResponse, s.PutMethodResponse)
	r.HandleFunc("GET", methodResponse, s.GetMethodResponse)
	r.HandleFunc("PATCH", methodResponse, s.UpdateMethodResponse)
	r.HandleFunc("DELETE", methodResponse, s.DeleteMethodResponse)
	r.HandleFunc("PUT", integrationResponse, s.PutIntegrationResponse)
	r.HandleFunc("GET", integrationResponse, s.GetIntegrationResponse)
	r.HandleFunc("PATCH", integrationResponse, s.UpdateIntegrationResponse)
	r.HandleFunc("DELETE", integrationResponse, s.DeleteIntegrationResponse)

	r.HandleFunc("GET", "/tags/{arn...}", s.GetTags)
	r.HandleFunc("PUT", "/tags/{arn...}", s.TagResource)
	r.HandleFunc("DELETE", "/tags/{arn...}", s.UntagResource)
}

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "API Gateway",
		Category:    "Networking & Content Delivery",
		Description: "API management (REST API)",
	}
}
