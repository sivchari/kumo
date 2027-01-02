package apigateway

// What API Gateway reports for a member a request leaves out.
const (
	apiKeySourceHeader     = "HEADER"
	apiKeySourceAuthorizer = "AUTHORIZER"
	endpointTypeEdge       = "EDGE"
	endpointTypeRegional   = "REGIONAL"
	endpointTypePrivate    = "PRIVATE"
	connectionTypeInternet = "INTERNET"

	// The settings of a method whose stage has changed only some of them.
	loggingLevelOff             = "OFF"
	defaultBurstLimit           = 5000
	defaultRateLimit            = 10000
	defaultCacheTTL             = 300
	defaultCacheControlStrategy = "SUCCEED_WITH_RESPONSE_HEADER"
)

// endpointConfigurationOf returns the endpoint configuration of a new REST API,
// which is edge optimized unless req says otherwise.
func endpointConfigurationOf(req *CreateRestAPIRequest) *EndpointConfig {
	if req.EndpointConfiguration != nil {
		return req.EndpointConfiguration
	}

	return &EndpointConfig{Types: []string{endpointTypeEdge}}
}

// connectionTypeOf returns the connection type of a new integration. A MOCK
// integration connects to nothing and has none.
func connectionTypeOf(req *PutIntegrationRequest) string {
	if req.Type == integrationTypeMock {
		return req.ConnectionType
	}

	if req.ConnectionType == "" {
		return connectionTypeInternet
	}

	return req.ConnectionType
}
