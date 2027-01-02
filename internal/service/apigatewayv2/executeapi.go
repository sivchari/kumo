package apigatewayv2

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/execapi"
)

// defaultStageName is the HTTP API auto-deploy catch-all stage.
const defaultStageName = "$default"

// defaultPayloadFormatVersion is the HTTP API default when an integration does
// not specify one.
const defaultPayloadFormatVersion = "2.0"

// HandleExecuteAPI implements service.ExecuteAPIHandler for HTTP APIs. It
// returns false when apiID is not an API managed by this service.
func (s *Service) HandleExecuteAPI(w http.ResponseWriter, r *http.Request, apiID, invokePath string) bool {
	api, err := s.storage.GetAPI(r.Context(), apiID)
	if err != nil {
		return false
	}

	if api.DisableExecuteAPIEndpoint {
		writeExecuteErrorV2(w, http.StatusForbidden, "Forbidden")

		return true
	}

	stage, stageObj, routePath := s.resolveStage(r, apiID, invokePath)
	if stage == "" {
		writeExecuteErrorV2(w, http.StatusNotFound, "Not Found")

		return true
	}

	snapshot := s.snapshotOf(r, apiID, stageObj)
	route, pathParams, ok := s.matchRequestRoute(r, apiID, routePath, snapshot)

	if answerPreflight(w, r, api.CorsConfiguration, route) {
		return true
	}

	if !ok {
		writeExecuteErrorV2(w, http.StatusNotFound, "Not Found")

		return true
	}

	path := invokePath
	if stage != defaultStageName {
		path = execapi.AfterStage(invokePath)
	}

	req := &execapi.Request{
		BaseURL:        s.baseURLOrDefault(),
		APIID:          apiID,
		Stage:          stage,
		Path:           path,
		ResourcePath:   routePath,
		RouteKey:       route.RouteKey,
		PathParameters: pathParams,
		StageVariables: stageObj.StageVariables,
	}

	s.serveRoute(w, r, api, snapshot, route, req)

	return true
}

// serveRoute authorizes a request that matched route and sends it to the
// route's integration.
func (s *Service) serveRoute(
	w http.ResponseWriter, r *http.Request, api *API, snapshot *Deployment, route *Route, req *execapi.Request,
) {
	var status int

	req.Authorizer, status = s.authorizeRoute(r, route, req)
	if status != 0 {
		writeExecuteErrorV2(w, status, http.StatusText(status))

		return
	}

	integration, ok := s.integrationForRoute(r, req.APIID, route, snapshot)
	if !ok {
		writeExecuteErrorV2(w, http.StatusInternalServerError, "Internal server error")

		return
	}

	execapi.Dispatch(api.CorsConfiguration.wrap(w, r.Header.Get(headerOrigin)), r, targetFor(integration), req)
}

// snapshotOf returns the deployment whose routes and integrations stage serves,
// or nil if it serves the live ones: a stage that deploys by itself or was never
// deployed to, and a deployment saved by an earlier version.
func (s *Service) snapshotOf(r *http.Request, apiID string, stage *Stage) *Deployment {
	if stage.AutoDeploy {
		return nil
	}

	deployment, err := s.storage.GetDeployment(r.Context(), apiID, stage.DeploymentID)
	if err != nil || len(deployment.Routes) == 0 {
		return nil
	}

	return deployment
}

// matchRequestRoute matches the request against the routes of snapshot, or of
// the API if snapshot is nil.
func (s *Service) matchRequestRoute(
	r *http.Request, apiID, routePath string, snapshot *Deployment,
) (*Route, map[string]string, bool) {
	if snapshot != nil {
		return matchRoute(slices.Collect(maps.Values(snapshot.Routes)), r.Method, routePath)
	}

	routes, err := s.storage.GetRoutes(r.Context(), apiID)
	if err != nil {
		return nil, nil, false
	}

	return matchRoute(routes, r.Method, routePath)
}

// authorizeRoute enforces the route's authorizer, if any. A non-zero status
// rejects the request. Routes with neither a JWT nor a CUSTOM authorizer are
// authorized with a nil authorizer context; AWS_IAM is among them, as kumo
// checks no signatures.
func (s *Service) authorizeRoute(
	r *http.Request, route *Route, req *execapi.Request,
) (*execapi.AuthorizerContext, int) {
	custom := route.AuthorizationType == authorizationTypeCustom
	if route.AuthorizationType != authorizerTypeJWT && !custom || route.AuthorizerID == "" {
		return nil, 0
	}

	authorizer, err := s.storage.GetAuthorizer(r.Context(), req.APIID, route.AuthorizerID)
	if err != nil {
		return nil, http.StatusUnauthorized
	}

	if custom {
		return s.authorizeLambda(r, authorizer, req)
	}

	authorized, ok := authorizeJWT(r, authorizer)
	if !ok {
		return nil, http.StatusUnauthorized
	}

	if !hasScope(authorized, route.AuthorizationScopes) {
		return nil, http.StatusForbidden
	}

	return authorized, 0
}

// targetFor builds the execapi.Target for an integration, defaulting the
// payload format version when the integration does not specify one.
func targetFor(integration *Integration) *execapi.Target {
	payloadFormat := integration.PayloadFormatVersion
	if payloadFormat == "" {
		payloadFormat = defaultPayloadFormatVersion
	}

	target := &execapi.Target{
		Type:                 integration.IntegrationType,
		URI:                  integration.IntegrationURI,
		PayloadFormatVersion: payloadFormat,
		Method:               integration.IntegrationMethod,
	}

	// The parameters of a service integration, which has a subtype, are no
	// mappings.
	if integration.IntegrationSubtype == "" &&
		(len(integration.RequestParameters) > 0 || len(integration.ResponseParameters) > 0) {
		target.HTTPMappings = &execapi.HTTPMappings{
			Request:  integration.RequestParameters,
			Response: integration.ResponseParameters,
		}
	}

	return target
}

// resolveStage determines the stage, the resolved stage object, and the
// route path from the invoke path. The path is /{stage}/{route} for a named
// stage, or /{route} for $default.
func (s *Service) resolveStage(r *http.Request, apiID, invokePath string) (stage string, stageObj *Stage, routePath string) {
	segs := execapi.SplitPath(invokePath)

	if len(segs) > 0 {
		if st, err := s.storage.GetStage(r.Context(), apiID, segs[0]); err == nil {
			return segs[0], st, normalizeRoutePath(segs[1:])
		}
	}

	if st, err := s.storage.GetStage(r.Context(), apiID, defaultStageName); err == nil {
		return defaultStageName, st, normalizeRoutePath(segs)
	}

	return "", nil, ""
}

// integrationForRoute resolves the integration referenced by a route's target
// (of the form "integrations/{integrationId}").
func (s *Service) integrationForRoute(
	r *http.Request, apiID string, route *Route, snapshot *Deployment,
) (*Integration, bool) {
	id := strings.TrimPrefix(route.Target, integrationTargetPrefix)
	if id == "" || id == route.Target {
		return nil, false
	}

	if snapshot != nil {
		integration, ok := snapshot.Integrations[id]

		return integration, ok
	}

	integration, err := s.storage.GetIntegration(r.Context(), apiID, id)
	if err != nil {
		return nil, false
	}

	return integration, true
}

// baseURLOrDefault returns the configured base URL, defaulting to the address
// the kumo server listens on when unset.
func (s *Service) baseURLOrDefault() string {
	if s.baseURL == "" {
		return service.BaseURL()
	}

	return s.baseURL
}

// matchRoute selects the route matching the request method and path. A route
// without a greedy segment beats one with it, then the more specific path wins,
// then the method over "ANY"; the "$default" route is the catch-all fallback.
//
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-routes.html
func matchRoute(routes []*Route, method, routePath string) (*Route, map[string]string, bool) {
	reqSegs := execapi.SplitPath(routePath)

	var (
		best     *routeMatch
		fallback *Route
	)

	for _, route := range routes {
		if route.RouteKey == defaultStageName { // "$default"
			fallback = route

			continue
		}

		match, ok := matchRouteKey(route, method, reqSegs)
		if ok && (best == nil || match.compare(best) > 0) {
			best = match
		}
	}

	if best != nil {
		return best.route, best.params, true
	}

	if fallback != nil {
		return fallback, nil, true
	}

	return nil, nil, false
}

// routeMatch is a route that matches a request.
type routeMatch struct {
	route       *Route
	params      map[string]string
	full        bool // the path has no greedy segment
	rank        string
	namesMethod bool // the route key names the method rather than ANY
}

// matchRouteKey matches the route's key against a request.
func matchRouteKey(route *Route, method string, reqSegs []string) (*routeMatch, bool) {
	routeMethod, routeTemplate, ok := splitRouteKey(route.RouteKey)
	if !ok || (routeMethod != method && routeMethod != "ANY") {
		return nil, false
	}

	params, rank, ok := execapi.MatchPath(routeTemplate, reqSegs)
	if !ok {
		return nil, false
	}

	return &routeMatch{
		route:       route,
		params:      params,
		full:        !execapi.IsGreedyRank(rank),
		rank:        rank,
		namesMethod: routeMethod == method,
	}, true
}

// compare is positive when m is more specific than other. Route keys that
// differ only in parameter names are ordered by their text, so that the order of
// the list does not decide.
func (m *routeMatch) compare(other *routeMatch) int {
	return cmp.Or(
		compareBool(m.full, other.full),
		cmp.Compare(m.rank, other.rank),
		compareBool(m.namesMethod, other.namesMethod),
		cmp.Compare(other.route.RouteKey, m.route.RouteKey),
		cmp.Compare(other.route.RouteID, m.route.RouteID),
	)
}

// compareBool orders true above false.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

// splitRouteKey splits a route key like "GET /items" into method and path.
func splitRouteKey(routeKey string) (method, path string, ok bool) {
	parts := strings.SplitN(routeKey, " ", 2)
	if len(parts) != 2 {
		return "", "", false
	}

	return parts[0], parts[1], true
}

// normalizeRoutePath joins remaining segments into a leading-slash path.
func normalizeRoutePath(segs []string) string {
	if len(segs) == 0 {
		return "/"
	}

	return "/" + strings.Join(segs, "/")
}

// writeExecuteErrorV2 writes an API Gateway style error body.
func writeExecuteErrorV2(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}
