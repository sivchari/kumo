package apigateway

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/execapi"
)

// maxExecuteResources bounds how many resources are scanned when resolving a
// request path to a resource.
const maxExecuteResources = 10000

// HandleExecuteAPI implements service.ExecuteAPIHandler for REST APIs. It
// returns false when apiID is not a REST API managed by this service, so the
// router can try the v2 service.
func (s *Service) HandleExecuteAPI(w http.ResponseWriter, r *http.Request, apiID, invokePath string) bool {
	api, err := s.storage.GetRestAPI(r.Context(), apiID)
	if err != nil {
		return false
	}

	if api.DisableExecuteAPIEndpt {
		writeExecuteError(w, http.StatusForbidden, "Forbidden")

		return true
	}

	// invokePath is /{stage}/{resource-path}; the first segment is the stage.
	segs := execapi.SplitPath(invokePath)
	if len(segs) == 0 {
		writeExecuteError(w, http.StatusForbidden, "Missing Authentication Token")

		return true
	}

	stage := segs[0]
	reqPath := execapi.AfterStage(invokePath)

	resolved, status := s.resolveExecuteTarget(r, apiID, stage, reqPath)
	if status != 0 {
		writeExecuteError(w, status, executeErrorMessage(status))

		return true
	}

	if status := s.authorizeMethod(r, apiID, stage, &resolved); status != 0 {
		writeExecuteError(w, status, authorizerErrorMessage(status))

		return true
	}

	execapi.Dispatch(w, r,
		&execapi.Target{
			Type:              resolved.method.MethodIntegration.Type,
			URI:               resolved.method.MethodIntegration.URI,
			RequestParameters: resolved.method.MethodIntegration.RequestParameters,
			Method:            resolved.method.MethodIntegration.HTTPMethod,
			Mapping:           mappingOf(&resolved.method),
		},
		&execapi.Request{
			BaseURL:        s.baseURLOrDefault(),
			APIID:          apiID,
			Stage:          stage,
			Path:           reqPath,
			ResourcePath:   resolved.resource.Path,
			PathParameters: resolved.pathParams,
			StageVariables: resolved.stage.Variables,
			Authorizer:     resolved.authorizer,
		},
	)

	return true
}

// served returns the resources and authorizers stage serves: those of its
// deployment. The live ones stand in for what the deployment was saved without.
func (s *Service) served(
	ctx context.Context, apiID string, stage *Stage,
) ([]*Resource, map[string]*Authorizer, error) {
	deployment, err := s.storage.GetDeployment(ctx, apiID, stage.DeploymentID)
	if err == nil && len(deployment.Resources) > 0 {
		return slices.Collect(maps.Values(deployment.Resources)), deployment.Authorizers, nil
	}

	resources, _, err := s.storage.GetResources(ctx, apiID, maxExecuteResources, "")
	if err != nil {
		return nil, nil, fmt.Errorf("apigateway: resources of %s: %w", apiID, err)
	}

	return resources, nil, nil
}

// methodAuthorizer returns the authorizer of the resolved method.
func (s *Service) methodAuthorizer(ctx context.Context, apiID string, resolved *resolvedTarget) (*Authorizer, error) {
	if authorizer := resolved.authorizers[resolved.method.AuthorizerID]; authorizer != nil {
		return authorizer, nil
	}

	authorizer, err := s.storage.GetAuthorizer(ctx, apiID, resolved.method.AuthorizerID)
	if err != nil {
		return nil, fmt.Errorf("apigateway: authorizer of %s: %w", apiID, err)
	}

	return authorizer, nil
}

// resolvedTarget is the resource/method/params resolved for an execute-api
// request.
type resolvedTarget struct {
	path       string // the path the caller asked for, without the stage
	resource   *Resource
	method     Method
	stage      *Stage
	pathParams map[string]string
	authorizer *execapi.AuthorizerContext // set once an authorizer allowed it

	authorizers map[string]*Authorizer // those the stage was deployed with
}

// resolveExecuteTarget validates the stage and resolves the resource, method,
// and path parameters. A non-zero status is the HTTP error to return.
func (s *Service) resolveExecuteTarget(r *http.Request, apiID, stage, reqPath string) (resolvedTarget, int) {
	stageObj, err := s.storage.GetStage(r.Context(), apiID, stage)
	if err != nil {
		return resolvedTarget{}, http.StatusNotFound
	}

	resources, authorizers, err := s.served(r.Context(), apiID, stageObj)
	if err != nil {
		return resolvedTarget{}, http.StatusNotFound
	}

	resource, pathParams, ok := matchResource(resources, reqPath)
	if !ok {
		return resolvedTarget{}, http.StatusForbidden
	}

	method, ok := matchMethod(resource, r.Method)
	if !ok {
		return resolvedTarget{}, http.StatusForbidden
	}

	if method.MethodIntegration == nil {
		return resolvedTarget{}, http.StatusInternalServerError
	}

	return resolvedTarget{
		path: reqPath, resource: resource, method: method, stage: stageObj, pathParams: pathParams,
		authorizers: authorizers,
	}, 0
}

// executeErrorMessage maps an execute-api error status to its AWS message.
func executeErrorMessage(status int) string {
	switch status {
	case http.StatusNotFound:
		return "Not Found"
	case http.StatusInternalServerError:
		return "Internal server error"
	default:
		return "Missing Authentication Token"
	}
}

// authorizerErrorMessage maps an authorizer rejection status to its AWS message.
func authorizerErrorMessage(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "Unauthorized"
	case http.StatusInternalServerError:
		return "Internal server error"
	default:
		return "User is not authorized to access this resource"
	}
}

// baseURLOrDefault returns the configured base URL, defaulting to the address
// the kumo server listens on when unset.
func (s *Service) baseURLOrDefault() string {
	if s.baseURL == "" {
		return service.BaseURL()
	}

	return s.baseURL
}

// matchResource finds the most specific resource whose Path matches reqPath,
// returning any captured path parameters. The resource tree is resolved level by
// level, a literal segment before {param} and {param} before {proxy+}.
func matchResource(resources []*Resource, reqPath string) (*Resource, map[string]string, bool) {
	reqSegs := execapi.SplitPath(reqPath)

	var (
		best     *Resource
		bestVals map[string]string
		bestRank string
	)

	for _, res := range resources {
		vals, rank, ok := execapi.MatchPath(res.Path, reqSegs)
		if !ok {
			continue
		}

		// Paths of one rank can only differ in parameter names; the order of the
		// list must not decide between them.
		if best == nil || cmp.Or(cmp.Compare(rank, bestRank), cmp.Compare(best.Path, res.Path),
			cmp.Compare(best.ID, res.ID)) > 0 {
			best = res
			bestVals = vals
			bestRank = rank
		}
	}

	if best == nil {
		return nil, nil, false
	}

	return best, bestVals, true
}

// matchMethod returns the resource method for the request method, falling back
// to an "ANY" method when defined.
func matchMethod(resource *Resource, httpMethod string) (Method, bool) {
	if m, ok := resource.ResourceMethods[httpMethod]; ok {
		return m, true
	}

	if m, ok := resource.ResourceMethods["ANY"]; ok {
		return m, true
	}

	return Method{}, false
}

// writeExecuteError writes an API Gateway style error body for the pre-dispatch
// resolution failures (404 / 403 / 500).
func writeExecuteError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}
