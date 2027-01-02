//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
)

// Terraform removes a CORS configuration, access log settings, route settings
// and request parameters with operations of their own, and reads them back as
// gone.
func TestAPIGatewayV2_Removals(t *testing.T) {
	client := executeAPIV2Client(t)
	ctx := t.Context()
	apiID := createHTTPAPI(t, client, "apigwv2-removals")

	if _, err := client.UpdateApi(ctx, &apigatewayv2.UpdateApiInput{
		ApiId: apiID, CorsConfiguration: &types.Cors{AllowOrigins: []string{"*"}},
	}); err != nil {
		t.Fatalf("UpdateApi: %v", err)
	}

	route, err := client.CreateRoute(ctx, &apigatewayv2.CreateRouteInput{
		ApiId: apiID, RouteKey: aws.String("GET /pets"),
		RequestParameters: map[string]types.ParameterConstraints{
			"route.request.querystring.q": {Required: aws.Bool(true)},
		},
	})
	if err != nil {
		t.Fatalf("CreateRoute: %v", err)
	}

	if _, err := client.CreateStage(ctx, &apigatewayv2.CreateStageInput{
		ApiId: apiID, StageName: aws.String("$default"),
		RouteSettings:     map[string]types.RouteSettings{"GET /pets": {ThrottlingBurstLimit: aws.Int32(1)}},
		AccessLogSettings: &types.AccessLogSettings{DestinationArn: aws.String("arn:aws:logs:::log-group:a")},
	}); err != nil {
		t.Fatalf("CreateStage: %v", err)
	}

	deployment, err := client.CreateDeployment(ctx, &apigatewayv2.CreateDeploymentInput{ApiId: apiID})
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	if _, err := client.UpdateDeployment(ctx, &apigatewayv2.UpdateDeploymentInput{
		ApiId: apiID, DeploymentId: deployment.DeploymentId, Description: aws.String("second"),
	}); err != nil {
		t.Fatalf("UpdateDeployment: %v", err)
	}

	if _, err := client.DeleteCorsConfiguration(ctx, &apigatewayv2.DeleteCorsConfigurationInput{
		ApiId: apiID,
	}); err != nil {
		t.Fatalf("DeleteCorsConfiguration: %v", err)
	}

	if _, err := client.DeleteAccessLogSettings(ctx, &apigatewayv2.DeleteAccessLogSettingsInput{
		ApiId: apiID, StageName: aws.String("$default"),
	}); err != nil {
		t.Fatalf("DeleteAccessLogSettings: %v", err)
	}

	if _, err := client.DeleteRouteSettings(ctx, &apigatewayv2.DeleteRouteSettingsInput{
		ApiId: apiID, StageName: aws.String("$default"), RouteKey: aws.String("GET /pets"),
	}); err != nil {
		t.Fatalf("DeleteRouteSettings: %v", err)
	}

	if _, err := client.DeleteRouteRequestParameter(ctx, &apigatewayv2.DeleteRouteRequestParameterInput{
		ApiId: apiID, RouteId: route.RouteId, RequestParameterKey: aws.String("route.request.querystring.q"),
	}); err != nil {
		t.Fatalf("DeleteRouteRequestParameter: %v", err)
	}

	api, err := client.GetApi(ctx, &apigatewayv2.GetApiInput{ApiId: apiID})
	if err != nil {
		t.Fatalf("GetApi: %v", err)
	}

	stage, err := client.GetStage(ctx, &apigatewayv2.GetStageInput{ApiId: apiID, StageName: aws.String("$default")})
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}

	gotRoute, err := client.GetRoute(ctx, &apigatewayv2.GetRouteInput{ApiId: apiID, RouteId: route.RouteId})
	if err != nil {
		t.Fatalf("GetRoute: %v", err)
	}

	described, err := client.GetDeployment(ctx, &apigatewayv2.GetDeploymentInput{
		ApiId: apiID, DeploymentId: deployment.DeploymentId,
	})
	if err != nil {
		t.Fatalf("GetDeployment: %v", err)
	}

	if api.CorsConfiguration != nil || stage.AccessLogSettings != nil || len(stage.RouteSettings) != 0 ||
		len(gotRoute.RequestParameters) != 0 || aws.ToString(described.Description) != "second" {
		t.Errorf("after removing: cors %+v, access logs %+v, route settings %v, parameters %v, description %q",
			api.CorsConfiguration, stage.AccessLogSettings, stage.RouteSettings, gotRoute.RequestParameters,
			aws.ToString(described.Description))
	}
}
