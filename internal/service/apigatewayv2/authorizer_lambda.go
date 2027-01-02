package apigatewayv2

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/execapi"
)

const (
	// authorizationTypeCustom is the authorization type of a route protected by
	// a Lambda authorizer.
	authorizationTypeCustom = "CUSTOM"
	// authorizerTypeRequest is the type of a Lambda authorizer.
	authorizerTypeRequest = "REQUEST"
	// payloadFormatSimple is the payload format version that may answer in the
	// simple format.
	payloadFormatSimple = "2.0"
)

// lambdaResponse is what a Lambda authorizer of an HTTP API answers with: the
// simple format or an IAM policy.
type lambdaResponse struct {
	IsAuthorized   *bool                  `json:"isAuthorized"`
	PrincipalID    string                 `json:"principalId"`
	PolicyDocument execapi.PolicyDocument `json:"policyDocument"`
	Context        map[string]any         `json:"context"`
}

// authorizeLambda asks the route's Lambda authorizer about the request. It
// returns the authorizer context, or a non-zero status that refuses the request.
//
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-lambda-authorizer.html
func (s *Service) authorizeLambda(
	r *http.Request, authorizer *Authorizer, req *execapi.Request,
) (*execapi.AuthorizerContext, int) {
	fn := execapi.LambdaFunctionNameFromURI(authorizer.AuthorizerURI)
	if authorizer.AuthorizerType != authorizerTypeRequest || fn == "" {
		slog.Error("execute-api: a CUSTOM route needs a REQUEST authorizer with a function",
			"apiId", req.APIID, "authorizerId", authorizer.AuthorizerID)

		return nil, http.StatusInternalServerError
	}

	identity, status := lambdaIdentity(r, authorizer.IdentitySource, req)
	if status != 0 {
		return nil, status
	}

	format := authorizer.AuthorizerPayloadFormatVersion
	if format == "" {
		format = payloadFormatSimple
	}

	// Without an identity there is nothing to tell callers apart by.
	var ttl time.Duration
	if len(identity) > 0 {
		ttl = time.Duration(authorizer.AuthorizerResultTTLInSeconds) * time.Second
	}

	arn := execapi.MethodARN(req.APIID, req.Stage, r.Method, req.Path)
	key := []string{req.APIID, req.Stage, authorizer.AuthorizerID, authorizer.AuthorizerURI, format}

	payload, status := s.authorizers.Invoke(r, &execapi.AuthorizerCall{
		BaseURL: s.baseURLOrDefault(), Function: fn,
		Event:    execapi.HTTPAuthorizerEvent(r, req, format, arn, identity),
		CacheKey: strings.Join(append(key, identity...), "\x00"), TTL: ttl,
	})
	if status != 0 {
		return nil, status
	}

	return lambdaDecision(payload, authorizer.EnableSimpleResponses && format == payloadFormatSimple, arn)
}

// lambdaDecision evaluates an authorizer's response: 403 when it does not allow
// the request, and 500 when it is not in the expected format.
func lambdaDecision(payload []byte, simple bool, arn string) (*execapi.AuthorizerContext, int) {
	var response lambdaResponse

	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()

	err := decoder.Decode(&response)
	invalid := response.PrincipalID == "" || len(response.PolicyDocument.Statement) == 0

	if simple {
		invalid = response.IsAuthorized == nil
	}

	if err != nil || invalid {
		slog.Error("execute-api: invalid authorizer response", "payload", string(payload))

		return nil, http.StatusInternalServerError
	}

	if simple && !*response.IsAuthorized || !simple && !response.PolicyDocument.Allows(arn) {
		return nil, http.StatusForbidden
	}

	if response.Context == nil {
		response.Context = map[string]any{}
	}

	return &execapi.AuthorizerContext{Lambda: response.Context}, 0
}

// lambdaIdentity resolves the identity sources of a request, in their order. A
// source that is missing or empty is a 401 without invoking the authorizer, and
// one kumo cannot evaluate a 500.
func lambdaIdentity(r *http.Request, sources []string, req *execapi.Request) ([]string, int) {
	values := make([]string, 0, len(sources))

	for _, source := range sources {
		value, ok := identityValue(r, source, req)
		if !ok {
			slog.Error("execute-api: unsupported authorizer identity source", "source", source)

			return nil, http.StatusInternalServerError
		}

		if value == "" {
			return nil, http.StatusUnauthorized
		}

		values = append(values, value)
	}

	return values, 0
}

// identityValue resolves one identity source expression. ok reports whether kumo
// knows the expression; the value is empty when it resolves to nothing.
func identityValue(r *http.Request, source string, req *execapi.Request) (string, bool) {
	if name, ok := strings.CutPrefix(source, identityHeader); ok {
		return strings.Join(r.Header.Values(name), ","), true
	}

	if name, ok := strings.CutPrefix(source, identityQueryString); ok {
		return strings.Join(r.URL.Query()[name], ","), true
	}

	if name, ok := strings.CutPrefix(source, "$stageVariables."); ok {
		return req.StageVariables[name], true
	}

	value, ok := map[string]string{
		"$context.accountId":  service.AccountID(),
		"$context.apiId":      req.APIID,
		"$context.httpMethod": r.Method,
		"$context.routeKey":   req.RouteKey,
		"$context.stage":      req.Stage,
	}[source]

	return value, ok
}
