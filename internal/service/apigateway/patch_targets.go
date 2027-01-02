package apigateway

import (
	"slices"
	"strconv"
	"strings"
)

// patchRestAPI applies one operation of UpdateRestApi.
func patchRestAPI(api *RestAPI, op PatchOperation) error {
	parts := op.segments()

	switch parts[0] {
	case "name":
		if op.Value == "" || op.Op != opReplace {
			return op.invalid()
		}

		return op.text(&api.Name)
	case "description":
		return op.text(&api.Description)
	case "apiKeySource":
		if op.Value != apiKeySourceHeader && op.Value != apiKeySourceAuthorizer {
			return op.invalid()
		}

		return op.text(&api.APIKeySource)
	case "disableExecuteApiEndpoint":
		return op.boolean(&api.DisableExecuteAPIEndpt)
	case "endpointConfiguration":
		return patchEndpointConfiguration(api, op, parts[1:])
	default:
		return op.invalid()
	}
}

// patchEndpointConfiguration applies an operation on the path
// /endpointConfiguration/...
func patchEndpointConfiguration(api *RestAPI, op PatchOperation, parts []string) error {
	if api.EndpointConfiguration == nil {
		api.EndpointConfiguration = &EndpointConfig{}
	}

	config := api.EndpointConfiguration

	switch {
	case len(parts) == 2 && parts[0] == "types" && op.Op == opReplace:
		i := slices.Index(config.Types, parts[1])
		if i < 0 || !slices.Contains([]string{endpointTypeEdge, endpointTypeRegional, endpointTypePrivate}, op.Value) {
			return op.invalid()
		}

		config.Types[i] = op.Value

		return nil
	case len(parts) == 1 && parts[0] == "vpcEndpointIds":
		return op.member(&config.VpcEndpointIDs)
	case len(parts) == 1 && parts[0] == "ipAddressType":
		return op.text(&config.IPAddressType)
	default:
		return op.invalid()
	}
}

// patchResource applies one operation of UpdateResource.
func patchResource(resource *Resource, op PatchOperation) error {
	switch {
	case op.Path == "/pathPart" && op.Op == opReplace:
		return op.text(&resource.PathPart)
	case op.Path == "/parentId" && op.Op == opReplace:
		return op.text(&resource.ParentID)
	default:
		return op.invalid()
	}
}

// patchMethod applies one operation of UpdateMethod.
func patchMethod(method *Method, op PatchOperation) error {
	parts := op.segments()
	if len(parts) == 2 {
		return patchMethodEntry(method, op, parts[0], parts[1])
	}

	switch op.Path {
	case "/authorizationType":
		return op.text(&method.AuthorizationType)
	case "/authorizerId":
		return op.text(&method.AuthorizerID)
	case "/apiKeyRequired":
		return op.boolean(&method.APIKeyRequired)
	case "/operationName":
		return op.text(&method.OperationName)
	case "/requestValidatorId":
		return op.text(&method.RequestValidatorID)
	case "/authorizationScopes":
		return op.member(&method.AuthorizationScopes)
	default:
		return op.invalid()
	}
}

// patchMethodEntry applies an operation on an entry of one of the maps of a
// method.
func patchMethodEntry(method *Method, op PatchOperation, member, key string) error {
	var err error

	switch member {
	case "requestModels":
		method.RequestModels, err = patchEntry(op, method.RequestModels, key, asText)
	case "requestParameters":
		method.RequestParameters, err = patchEntry(op, method.RequestParameters, key, strconv.ParseBool)
	default:
		err = op.invalid()
	}

	return err
}

// patchIntegration applies one operation of UpdateIntegration.
func patchIntegration(integration *Integration, op PatchOperation) error {
	parts := op.segments()

	var err error

	switch {
	case len(parts) == 2 && parts[0] == "requestParameters":
		integration.RequestParameters, err = patchEntry(op, integration.RequestParameters, parts[1], asText)

		return err
	case len(parts) == 2 && parts[0] == "requestTemplates":
		integration.RequestTemplates, err = patchEntry(op, integration.RequestTemplates, parts[1], asText)

		return err
	case len(parts) == 2 && parts[0] == "cacheKeyParameters":
		op.Value = parts[1]

		return op.member(&integration.CacheKeyParameters)
	case op.Path == "/timeoutInMillis":
		return op.number(&integration.TimeoutInMillis)
	default:
		return patchIntegrationText(integration, op)
	}
}

// patchIntegrationText applies an operation on a string member of an
// integration.
func patchIntegrationText(integration *Integration, op PatchOperation) error {
	targets := map[string]*string{
		"/httpMethod":          &integration.HTTPMethod,
		"/uri":                 &integration.URI,
		"/connectionType":      &integration.ConnectionType,
		"/connectionId":        &integration.ConnectionID,
		"/passthroughBehavior": &integration.PassthroughBehavior,
		"/contentHandling":     &integration.ContentHandling,
		"/cacheNamespace":      &integration.CacheNamespace,
		"/credentials":         &integration.Credentials,
	}

	target, ok := targets[op.Path]
	if !ok {
		return op.invalid()
	}

	return op.text(target)
}

// patchDeployment applies one operation of UpdateDeployment.
func patchDeployment(deployment *Deployment, op PatchOperation) error {
	if op.Path != "/description" {
		return op.invalid()
	}

	return op.text(&deployment.Description)
}

// patchAuthorizer applies one operation of UpdateAuthorizer.
func patchAuthorizer(authorizer *Authorizer, op PatchOperation) error {
	switch op.Path {
	case "/name":
		return op.text(&authorizer.Name)
	case "/type":
		return op.text(&authorizer.Type)
	case "/authorizerUri":
		return op.text(&authorizer.AuthorizerURI)
	case "/authorizerCredentials":
		return op.text(&authorizer.AuthorizerCredentials)
	case "/identitySource":
		return op.text(&authorizer.IdentitySource)
	case "/identityValidationExpression":
		return op.text(&authorizer.IdentityValidationExpression)
	case "/authorizerResultTtlInSeconds":
		return op.number(&authorizer.AuthorizerResultTTLInSeconds)
	case "/providerARNs":
		return op.member(&authorizer.ProviderARNs)
	default:
		return op.invalid()
	}
}

// patchStage applies one operation of UpdateStage.
func patchStage(stage *Stage, op PatchOperation) error {
	parts := op.segments()

	switch parts[0] {
	case "deploymentId":
		return op.text(&stage.DeploymentID)
	case "description":
		return op.text(&stage.Description)
	case "cacheClusterEnabled":
		return op.boolean(&stage.CacheClusterEnabled)
	case "cacheClusterSize":
		return op.text(&stage.CacheClusterSize)
	case "tracingEnabled":
		return op.boolean(&stage.TracingEnabled)
	case "accessLogSettings":
		return patchAccessLog(stage, op, parts[1:])
	case "variables":
		if len(parts) != 2 {
			return op.invalid()
		}

		var err error

		stage.Variables, err = patchEntry(op, stage.Variables, parts[1], asText)

		return err
	default:
		return patchMethodSettings(stage, op)
	}
}

// patchAccessLog applies an operation on the path /accessLogSettings/...
func patchAccessLog(stage *Stage, op PatchOperation, parts []string) error {
	if len(parts) == 0 && op.Op == opRemove {
		stage.AccessLogSettings = nil

		return nil
	}

	if stage.AccessLogSettings == nil {
		stage.AccessLogSettings = &AccessLogSettings{}
	}

	switch {
	case len(parts) == 1 && parts[0] == "destinationArn":
		return op.text(&stage.AccessLogSettings.DestinationArn)
	case len(parts) == 1 && parts[0] == "format":
		return op.text(&stage.AccessLogSettings.Format)
	default:
		return op.invalid()
	}
}

// patchMethodSettings applies an operation on the path
// /{resource_path}/{http_method}/{group}/{name}, or removes the settings of
// /{resource_path}/{http_method}. The resource path stays as written: it is the
// key GetStage reports the settings under.
func patchMethodSettings(stage *Stage, op PatchOperation) error {
	key := strings.TrimPrefix(op.Path, "/")

	if _, exists := stage.MethodSettings[key]; exists && op.Op == opRemove {
		delete(stage.MethodSettings, key)

		return nil
	}

	parts := strings.Split(key, "/")
	if len(parts) < 4 || op.Op != opReplace {
		return op.invalid()
	}

	key = strings.Join(parts[:len(parts)-2], "/")

	setting, exists := stage.MethodSettings[key]
	if !exists {
		setting = newMethodSetting()
	}

	if err := patchMethodSetting(setting, strings.Join(parts[len(parts)-2:], "/"), op); err != nil {
		return err
	}

	if stage.MethodSettings == nil {
		stage.MethodSettings = make(map[string]*MethodSetting)
	}

	stage.MethodSettings[key] = setting

	return nil
}

// newMethodSetting returns the settings a method has until they are changed.
func newMethodSetting() *MethodSetting {
	return &MethodSetting{
		LoggingLevel:                           loggingLevelOff,
		ThrottlingBurstLimit:                   defaultBurstLimit,
		ThrottlingRateLimit:                    defaultRateLimit,
		CacheTTLInSeconds:                      defaultCacheTTL,
		RequireAuthorizationForCacheControl:    true,
		UnauthorizedCacheControlHeaderStrategy: defaultCacheControlStrategy,
	}
}

// patchMethodSetting applies an operation to the member of setting called name.
func patchMethodSetting(setting *MethodSetting, name string, op PatchOperation) error {
	flags := map[string]*bool{
		"metrics/enabled":                             &setting.MetricsEnabled,
		"logging/dataTrace":                           &setting.DataTraceEnabled,
		"caching/enabled":                             &setting.CachingEnabled,
		"caching/dataEncrypted":                       &setting.CacheDataEncrypted,
		"caching/requireAuthorizationForCacheControl": &setting.RequireAuthorizationForCacheControl,
	}

	if flag, ok := flags[name]; ok {
		return op.boolean(flag)
	}

	switch name {
	case "logging/loglevel":
		return op.text(&setting.LoggingLevel)
	case "caching/unauthorizedCacheControlHeaderStrategy":
		return op.text(&setting.UnauthorizedCacheControlHeaderStrategy)
	case "caching/ttlInSeconds":
		return op.number(&setting.CacheTTLInSeconds)
	case "throttling/burstLimit":
		return op.number(&setting.ThrottlingBurstLimit)
	case "throttling/rateLimit":
		rate, err := strconv.ParseFloat(op.Value, 64)
		if err != nil {
			return op.invalid()
		}

		setting.ThrottlingRateLimit = rate

		return nil
	default:
		return op.invalid()
	}
}
