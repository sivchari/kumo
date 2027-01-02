package execapi

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// unauthorizedErrorMessage is the error a Lambda authorizer raises to ask for a
// 401 instead of a failure.
const unauthorizedErrorMessage = "Unauthorized"

// region is kumo's conventional region, matching the Lambda service default. It
// appears in the ARN an authorizer's policy is matched against.
const region = "us-east-1"

// MethodARN returns the execute-api ARN of a method or route that a request
// invokes. path starts with a slash.
func MethodARN(apiID, stage, method, path string) string {
	return fmt.Sprintf("arn:aws:execute-api:%s:%s:%s/%s/%s%s",
		region, service.AccountID(), apiID, stage, method, path)
}

// Authorizers invokes Lambda authorizers and holds their responses for their
// TTL. The zero value is ready to use.
//
// The function's response is what is held, so the policy it carries is evaluated
// against each request's ARN rather than a decision being frozen, as on AWS,
// where a cached policy must cover every method of the API.
type Authorizers struct {
	mu      sync.Mutex
	results map[string]authorizerResult
}

// authorizerResult is one held authorizer response and its deadline.
type authorizerResult struct {
	payload   []byte
	expiresAt time.Time
}

// AuthorizerCall is one invocation of a Lambda authorizer.
type AuthorizerCall struct {
	BaseURL  string
	Function string
	Event    any
	// CacheKey names the result and TTL is how long it is held. A TTL of zero
	// holds nothing.
	CacheKey string
	TTL      time.Duration
}

// Invoke returns the authorizer's response, the held one while it is live. A
// non-zero status refuses the request: 401 when the function raises
// "Unauthorized" and 500 when it cannot be run or fails otherwise.
func (a *Authorizers) Invoke(r *http.Request, call *AuthorizerCall) ([]byte, int) {
	if call.TTL > 0 {
		if payload, ok := a.held(call.CacheKey); ok {
			return payload, 0
		}
	}

	event, err := json.Marshal(call.Event)
	if err != nil {
		slog.Error("execute-api: marshal authorizer event failed", "error", err)

		return nil, http.StatusInternalServerError
	}

	result, err := InvokeFunctionSync(r.Context(), call.BaseURL, call.Function, event, WithTraceOf(r))
	if err != nil {
		slog.Error("execute-api: authorizer invoke failed", "function", call.Function, "error", err)

		return nil, http.StatusInternalServerError
	}

	if result.FunctionError != "" {
		return nil, functionErrorStatus(result.Payload)
	}

	a.hold(call.CacheKey, result.Payload, call.TTL)

	return result.Payload, 0
}

// held returns the response held under key while it is live.
func (a *Authorizers) held(key string) ([]byte, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result, ok := a.results[key]
	if !ok {
		return nil, false
	}

	if !time.Now().Before(result.expiresAt) {
		delete(a.results, key)

		return nil, false
	}

	return result.payload, true
}

// hold keeps payload under key for ttl. A non-positive ttl keeps nothing.
func (a *Authorizers) hold(key string, payload []byte, ttl time.Duration) {
	if ttl <= 0 {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.results == nil {
		a.results = make(map[string]authorizerResult)
	}

	a.results[key] = authorizerResult{payload: payload, expiresAt: time.Now().Add(ttl)}
}

// functionErrorStatus maps a failed authorizer invocation to a status.
func functionErrorStatus(payload []byte) int {
	var envelope struct {
		ErrorMessage string `json:"errorMessage"`
	}

	if err := json.Unmarshal(payload, &envelope); err == nil &&
		strings.TrimSpace(envelope.ErrorMessage) == unauthorizedErrorMessage {
		return http.StatusUnauthorized
	}

	slog.Warn("execute-api: authorizer function failed", "payload", string(payload))

	return http.StatusInternalServerError
}

// authorizerEventV2 is the payload 2.0 input of an HTTP API authorizer: the
// event of the request without its body.
type authorizerEventV2 struct {
	Type           string   `json:"type"`
	RouteArn       string   `json:"routeArn"`
	IdentitySource []string `json:"identitySource"`
	proxyEventV2
	// IsBase64Encoded hides the member of the request event.
	IsBase64Encoded *bool `json:"isBase64Encoded,omitempty"`
}

// authorizerEventV1 is the payload 1.0 input of an HTTP API authorizer.
type authorizerEventV1 struct {
	Version               string            `json:"version"`
	Type                  string            `json:"type"`
	MethodArn             string            `json:"methodArn"`
	IdentitySource        string            `json:"identitySource"`
	AuthorizationToken    string            `json:"authorizationToken"`
	Resource              string            `json:"resource"`
	Path                  string            `json:"path"`
	HTTPMethod            string            `json:"httpMethod"`
	Headers               map[string]string `json:"headers"`
	QueryStringParameters map[string]string `json:"queryStringParameters"`
	PathParameters        map[string]string `json:"pathParameters"`
	StageVariables        map[string]string `json:"stageVariables"`
	RequestContext        requestContextV1  `json:"requestContext"`
}

// HTTPAuthorizerEvent returns the input of an HTTP API authorizer of the payload
// format version, asked about the request with these identity source values.
//
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-lambda-authorizer.html
func HTTPAuthorizerEvent(r *http.Request, req *Request, format, arn string, identity []string) any {
	if format == payloadFormat1 {
		headers, _ := collectHeaders(r)
		query, _ := collectQuery(r)
		joined := strings.Join(identity, ",")

		return &authorizerEventV1{
			Version: payloadFormat1, Type: "REQUEST", MethodArn: arn,
			IdentitySource: joined, AuthorizationToken: joined,
			Resource: req.ResourcePath, Path: req.Path, HTTPMethod: r.Method,
			Headers: headers, QueryStringParameters: query,
			PathParameters: req.PathParameters, StageVariables: req.StageVariables,
			RequestContext: newRequestContextV1(r, req),
		}
	}

	event := newEventV2(r, req, nil)

	return &authorizerEventV2{Type: "REQUEST", RouteArn: arn, IdentitySource: identity, proxyEventV2: event}
}
