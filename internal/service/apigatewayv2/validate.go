package apigatewayv2

import (
	"cmp"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/service/execapi"
)

// The protocols of an API.
const (
	protocolHTTP      = "HTTP"
	protocolWebSocket = "WEBSOCKET"
)

// The route keys of an HTTP API: a method and a path, or $default.
var httpRouteKeyPattern = regexp.MustCompile(`^(\$default|(ANY|DELETE|GET|HEAD|OPTIONS|PATCH|POST|PUT) /\S*)$`)

// The status codes response parameters are given by.
var responseStatusPattern = regexp.MustCompile(`^[2-5]\d{2}$`)

// integrationTargetPrefix precedes the integration id in the target of a route.
const integrationTargetPrefix = "integrations/"

// checkAPI refuses a CreateApi request for an API that cannot be made.
func checkAPI(req *CreateAPIRequest) error {
	switch {
	case req.ProtocolType != protocolHTTP && req.ProtocolType != protocolWebSocket:
		return badRequest("Invalid value for ProtocolType: '" + req.ProtocolType + "'. Valid values are: HTTP, WEBSOCKET.")
	case req.ProtocolType != protocolHTTP:
		return nil
	case req.Target == "" && req.RouteKey != "":
		return badRequest("Target is a required property in this context")
	case req.Target != "" && !isProxyTarget(req.Target):
		return badRequest("Target must be a URL or the ARN of a Lambda function")
	case req.RouteKey != "" && !httpRouteKeyPattern.MatchString(req.RouteKey):
		return badRequest("The route key " + req.RouteKey + " is not a method and a path, or $default")
	default:
		return nil
	}
}

func isProxyTarget(target string) bool {
	return isFunctionARN(target) || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")
}

func isFunctionARN(target string) bool {
	return strings.HasPrefix(target, "arn:") && strings.Contains(target, ":lambda:")
}

// checkRouteKey refuses a route key that is malformed or that another route of
// the API has. routeID is the route being changed, or "" for a new one.
func (d *APIData) checkRouteKey(routeID, routeKey string) error {
	if d.API != nil && d.API.ProtocolType == protocolHTTP && !httpRouteKeyPattern.MatchString(routeKey) {
		return badRequest("The route key " + routeKey + " is not a method and a path, or $default")
	}

	for id, route := range d.Routes {
		if id != routeID && route.RouteKey == routeKey {
			return &ServiceError{Code: errConflict, Message: "Route with key " + routeKey + " already exists for this API"}
		}
	}

	return nil
}

// checkRouteTarget refuses a target that names no integration of the API. A
// route need not have one.
func (d *APIData) checkRouteTarget(target string) error {
	if target == "" {
		return nil
	}

	id, ok := strings.CutPrefix(target, integrationTargetPrefix)
	if !ok || d.Integrations[id] == nil {
		return badRequest("Invalid Target: " + target + " names no integration of this API")
	}

	return nil
}

// checkRouteChange refuses the route key or target req gives route. Only what
// changes is checked, so what an earlier version saved stays.
func (d *APIData) checkRouteChange(route *Route, req *CreateRouteRequest) error {
	if req.RouteKey != "" && req.RouteKey != route.RouteKey {
		if err := d.checkRouteKey(route.RouteID, req.RouteKey); err != nil {
			return err
		}
	}

	if req.Target == route.Target {
		return nil
	}

	return d.checkRouteTarget(req.Target)
}

// checkDeployable refuses to deploy an API without routes.
func (d *APIData) checkDeployable() error {
	switch {
	case len(d.Routes) > 0:
		return nil
	case d.API != nil && d.API.ProtocolType == protocolWebSocket:
		return badRequest("At least one route is required before deploying the Api.")
	default:
		return badRequest("Unable to deploy API because no valid routes exist in this API")
	}
}

// checkIntegrationUnused refuses to delete an integration that routes target.
func (d *APIData) checkIntegrationUnused(integrationID string) error {
	var routeIDs []string

	for _, id := range slices.Sorted(maps.Keys(d.Routes)) {
		if d.Routes[id].Target == integrationTargetPrefix+integrationID {
			routeIDs = append(routeIDs, id)
		}
	}

	if len(routeIDs) == 0 {
		return nil
	}

	return &ServiceError{
		Code: errConflict,
		Message: "Cannot delete Integration because it is referenced by the following Routes with Ids: [" +
			strings.Join(routeIDs, ", ") + "]",
	}
}

// checkDeploymentUnused refuses to delete a deployment a stage serves.
func (d *APIData) checkDeploymentUnused(deploymentID string) error {
	for _, stage := range d.Stages {
		if stage.DeploymentID == deploymentID {
			return badRequest("Active stages pointing to this deployment must be moved or deleted")
		}
	}

	return nil
}

// checkParameterMappings refuses the parameter mappings an HTTP API does not
// take. integration is the one req creates or changes.
func (d *APIData) checkParameterMappings(integration *Integration, req *CreateIntegrationRequest) error {
	// The parameters of a service integration, which has a subtype, are no
	// mappings.
	if d.API == nil || d.API.ProtocolType != protocolHTTP || integration.IntegrationSubtype != "" {
		return nil
	}

	var errs []error

	if cmp.Or(req.IntegrationType, integration.IntegrationType) == execapi.TypeHTTPProxy {
		for _, key := range slices.Sorted(maps.Keys(req.RequestParameters)) {
			errs = append(errs, execapi.CheckRequestMapping(key))
		}
	}

	for _, status := range slices.Sorted(maps.Keys(req.ResponseParameters)) {
		if !responseStatusPattern.MatchString(status) {
			return badRequest("Invalid status code in the response parameters: " + status)
		}

		for _, key := range slices.Sorted(maps.Keys(req.ResponseParameters[status])) {
			errs = append(errs, execapi.CheckResponseMapping(key))
		}
	}

	if err := errors.Join(errs...); err != nil {
		return badRequest(err.Error())
	}

	return nil
}

func badRequest(message string) error {
	return &ServiceError{Code: errBadRequest, Message: message}
}
