package apigatewayv2

import (
	"cmp"
	"net/http"
	"time"
)

const (
	// defaultRouteKey is the route that takes what no other route takes.
	defaultRouteKey = "$default"
	// connectionTypeInternet is the connection type of an integration that
	// names none.
	connectionTypeInternet = "INTERNET"
	// defaultTimeoutInMillis is how long an HTTP API waits for an integration.
	defaultTimeoutInMillis = 30000
)

// quickCreate gives a new HTTP API what a CreateApi request with a target asks
// for: an integration with the target, a route to it and the $default stage.
// https://docs.aws.amazon.com/apigatewayv2/latest/api-reference/apis.html
func (d *APIData) quickCreate(req *CreateAPIRequest) {
	integration := &Integration{
		IntegrationID:        generateID(),
		IntegrationType:      "HTTP_PROXY",
		IntegrationMethod:    "ANY",
		IntegrationURI:       req.Target,
		ConnectionType:       connectionTypeInternet,
		CredentialsArn:       req.CredentialsArn,
		PayloadFormatVersion: "1.0",
		TimeoutInMillis:      defaultTimeoutInMillis,
		APIGatewayManaged:    true,
	}

	if isFunctionARN(req.Target) {
		integration.IntegrationType = "AWS_PROXY"
		integration.IntegrationMethod = http.MethodPost
		integration.PayloadFormatVersion = defaultPayloadFormatVersion
	}

	d.Integrations[integration.IntegrationID] = integration

	route := &Route{
		RouteID:           generateID(),
		RouteKey:          cmp.Or(req.RouteKey, defaultRouteKey),
		Target:            integrationTargetPrefix + integration.IntegrationID,
		AuthorizationType: authorizationTypeNone,
		APIGatewayManaged: true,
	}
	d.Routes[route.RouteID] = route

	now := time.Now().UTC()
	deployment := d.deploy("")
	deployment.AutoDeployed = true

	d.Stages[defaultStageName] = &Stage{
		StageName:         defaultStageName,
		DeploymentID:      deployment.DeploymentID,
		AutoDeploy:        true,
		APIGatewayManaged: true,
		CreatedDate:       now,
		LastUpdatedDate:   now,
	}
}
