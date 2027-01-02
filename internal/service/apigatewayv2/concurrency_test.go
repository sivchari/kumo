package apigatewayv2

import (
	"encoding/json"
	"sync"
	"testing"
)

// storedAPI is an API with one resource of each kind.
type storedAPI struct {
	t                                           *testing.T
	s                                           *MemoryStorage
	apiID, routeID, integrationID, authorizerID string
	created                                     []any
}

func newStoredAPI(t *testing.T) *storedAPI {
	t.Helper()

	f := &storedAPI{t: t, s: NewMemoryStorage()}
	ctx := t.Context()

	api, err := f.s.CreateAPI(ctx, &CreateAPIRequest{Name: "a", ProtocolType: "HTTP", Tags: map[string]string{}})
	f.must(err)
	route, err := f.s.CreateRoute(ctx, api.APIID, &CreateRouteRequest{RouteKey: rootRoute})
	f.must(err)
	integration, err := f.s.CreateIntegration(ctx, api.APIID, &CreateIntegrationRequest{IntegrationType: "HTTP_PROXY"})
	f.must(err)
	authorizer, err := f.s.CreateAuthorizer(ctx, api.APIID, &CreateAuthorizerRequest{AuthorizerType: "JWT"})
	f.must(err)
	stage, err := f.s.CreateStage(ctx, api.APIID, &CreateStageRequest{StageName: "dev", Tags: map[string]string{}})
	f.must(err)

	f.apiID, f.routeID = api.APIID, route.RouteID
	f.integrationID, f.authorizerID = integration.IntegrationID, authorizer.AuthorizerID
	f.created = []any{api, route, integration, authorizer, stage}

	return f
}

func (f *storedAPI) must(err error) {
	f.t.Helper()

	if err != nil {
		f.t.Error(err)
	}
}

func (f *storedAPI) arn() string {
	return "arn:aws:apigateway:us-east-1::/apis/" + f.apiID
}

// change changes every stored resource and returns what the updates returned.
func (f *storedAPI) change(value string) []any {
	ctx := f.t.Context()

	api, err := f.s.UpdateAPI(ctx, f.apiID, &UpdateAPIRequest{Name: &value})
	f.must(err)
	route, err := f.s.UpdateRoute(ctx, f.apiID, f.routeID, &CreateRouteRequest{OperationName: value})
	f.must(err)
	integration, err := f.s.UpdateIntegration(ctx, f.apiID, f.integrationID, &CreateIntegrationRequest{Description: value})
	f.must(err)
	authorizer, err := f.s.UpdateAuthorizer(ctx, f.apiID, f.authorizerID, &CreateAuthorizerRequest{Name: value})
	f.must(err)
	stage, err := f.s.UpdateStage(ctx, f.apiID, "dev", &CreateStageRequest{Description: value})
	f.must(err)
	_, err = f.s.CreateDeployment(ctx, f.apiID, &CreateDeploymentRequest{StageName: "dev"})
	f.must(err)
	f.must(f.s.TagResource(ctx, f.arn(), map[string]string{value: value}))
	f.must(f.s.TagResource(ctx, f.arn()+"/stages/dev", map[string]string{value: value}))

	return []any{api, route, integration, authorizer, stage}
}

// read returns what every read of the stored resources returns.
func (f *storedAPI) read() []any {
	ctx := f.t.Context()

	api, err := f.s.GetAPI(ctx, f.apiID)
	f.must(err)
	apis, err := f.s.GetAPIs(ctx)
	f.must(err)
	route, err := f.s.GetRoute(ctx, f.apiID, f.routeID)
	f.must(err)
	routes, err := f.s.GetRoutes(ctx, f.apiID)
	f.must(err)
	integration, err := f.s.GetIntegration(ctx, f.apiID, f.integrationID)
	f.must(err)
	integrations, err := f.s.GetIntegrations(ctx, f.apiID)
	f.must(err)
	authorizer, err := f.s.GetAuthorizer(ctx, f.apiID, f.authorizerID)
	f.must(err)
	authorizers, err := f.s.GetAuthorizers(ctx, f.apiID)
	f.must(err)
	stage, err := f.s.GetStage(ctx, f.apiID, "dev")
	f.must(err)
	stages, err := f.s.GetStages(ctx, f.apiID)
	f.must(err)
	tags, err := f.s.GetTags(ctx, f.arn())
	f.must(err)

	return []any{api, apis, route, routes, integration, integrations, authorizer, authorizers, stage, stages, tags}
}

// TestMemoryStorage_ResultsAreNotShared fails under -race if a returned value
// is part of the stored state, which a handler would then read while another
// request changes it. The race detector reports it whatever the timing.
func TestMemoryStorage_ResultsAreNotShared(t *testing.T) {
	t.Parallel()

	f := newStoredAPI(t)
	results := []any{f.created, f.change("first"), f.read()}

	var wg sync.WaitGroup

	wg.Go(func() { f.change("second") })

	// Marshalling reads everything a response is built from.
	_, err := json.Marshal(results)
	f.must(err)
	wg.Wait()
}
