// Package execapi provides the shared execute-api data-plane engine used by
// the API Gateway v1 (REST) and v2 (HTTP) services: it builds the Lambda
// proxy-integration event, invokes the function via kumo's own Lambda invoke
// endpoint (delegating execution to the function's InvokeEndpoint), unwraps
// the proxy response envelope, and forwards HTTP_PROXY integrations.
package execapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/awsauth"
	"github.com/sivchari/kumo/internal/awsname"
	"github.com/sivchari/kumo/internal/httpclient"
)

// Integration types.
const (
	TypeAWSProxy  = "AWS_PROXY"
	TypeHTTPProxy = "HTTP_PROXY"
)

// payloadFormat2 is the HTTP API payload format version with the simplified
// request/response shape and optional statusCode.
const payloadFormat2 = "2.0"

// payloadFormat1 is the payload format version REST APIs use too.
const payloadFormat1 = "1.0"

// methodAny is the integration method that keeps the caller's.
const methodAny = "ANY"

// Target is the resolved integration to dispatch to.
type Target struct {
	Type string
	URI  string
	// PayloadFormatVersion selects the Lambda event/response shape: "2.0"
	// uses the HTTP API v2 format; anything else uses the 1.0 / REST proxy
	// format.
	PayloadFormatVersion string
	// RequestParameters are the parameter mappings of a REST integration, which
	// HTTP_PROXY applies to its backend request.
	RequestParameters map[string]string
	// Method is the method HTTP_PROXY calls its backend with; "" and "ANY" keep
	// the caller's.
	Method string
	// Mapping is set for a REST integration that is not a proxy, whose backend
	// receives only what is mapped to it.
	Mapping *Mapping
	// HTTPMappings are the parameter mappings of an HTTP API integration.
	HTTPMappings *HTTPMappings
}

// Request carries the metadata needed to build the Lambda event.
type Request struct {
	BaseURL string
	APIID   string
	Stage   string
	// Path is the path the caller asked for, without the stage.
	Path           string
	ResourcePath   string // matched resource path template (v1) or route path
	RouteKey       string // v2 route key, e.g. "GET /items" or "$default"
	PathParameters map[string]string
	StageVariables map[string]string
	// Authorizer carries the result of a JWT authorizer evaluation for the
	// route (v2 payload format only). Nil for routes without an authorizer.
	Authorizer *AuthorizerContext
	// Body is the request body, set by Dispatch when a request parameter is
	// mapped from it.
	Body []byte
}

// Dispatch resolves the integration target and writes the HTTP response. It is
// the single entry point shared by the v1 and v2 execute-api handlers.
func Dispatch(w http.ResponseWriter, r *http.Request, target *Target, req *Request) {
	if mappings := target.HTTPMappings; mappings != nil && len(mappings.Response) > 0 {
		buffered := &bufferedResponse{header: http.Header{}}
		dispatch(buffered, r, target, req)
		mappings.writeResponse(w, buffered, r, req)

		return
	}

	dispatch(w, r, target, req)
}

// dispatch is Dispatch without the response mappings of an HTTP API.
func dispatch(w http.ResponseWriter, r *http.Request, target *Target, req *Request) {
	// A copy, so that the caller's target keeps its stage variables.
	t := *target
	t.URI = substituteStageVariables(t.URI, req.StageVariables)

	if mapsBody(&t) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusInternalServerError)

			return
		}

		req.Body, r.Body = body, io.NopCloser(bytes.NewReader(body))
	}

	switch t.Type {
	case TypeAWSProxy:
		invokeLambda(w, r, &t, req)
	case TypeHTTPProxy:
		out, uri, err := backendRequest(&t, r, req)
		if err == nil && t.HTTPMappings != nil && uri != "" {
			uri, err = t.HTTPMappings.mapRequest(out, uri, r, req)
		}

		if err != nil {
			slog.Warn("execute-api: invalid integration URI", "error", err, "apiId", req.APIID)
			writeError(w, http.StatusInternalServerError)

			return
		}

		forwardHTTP(w, out, uri)
	case TypeMock, TypeHTTP, TypeAWS:
		if t.Mapping == nil {
			writeError(w, http.StatusInternalServerError)

			return
		}

		dispatchMapped(w, r, &t, req)
	default:
		slog.Warn("execute-api: unsupported integration type", "type", t.Type, "apiId", req.APIID)
		writeError(w, http.StatusInternalServerError)
	}
}

// invokeLambda builds the proxy event, invokes the Lambda, and writes the
// unwrapped response.
func invokeLambda(w http.ResponseWriter, r *http.Request, t *Target, req *Request) {
	name := LambdaFunctionNameFromURI(t.URI)
	if name == "" {
		writeError(w, http.StatusInternalServerError)

		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusInternalServerError)

		return
	}

	var event []byte
	if t.PayloadFormatVersion == payloadFormat2 {
		event, err = buildEventV2(r, req, body)
	} else {
		event, err = buildEventV1(r, req, body)
	}

	if err != nil {
		writeError(w, http.StatusInternalServerError)

		return
	}

	result, err := InvokeFunctionSync(r.Context(), req.BaseURL, name, event, WithTraceOf(r))
	if err != nil {
		slog.Error("execute-api: lambda invoke failed", "function", name, "error", err)
		writeError(w, http.StatusInternalServerError)

		return
	}

	v2 := t.PayloadFormatVersion == payloadFormat2

	// The error document of a failed function has no statusCode, which 2.0
	// would otherwise answer 200 with.
	if v2 && result.FunctionError != "" {
		writeError(w, http.StatusInternalServerError)

		return
	}

	writeProxyResponse(w, result.Payload, v2)
}

// InvokeResult is a synchronous invocation's outcome: the response payload and,
// when the function failed, the X-Amz-Function-Error header value. A failing
// function still yields a payload — its error envelope — so the caller decides
// how to interpret it.
type InvokeResult struct {
	Payload       []byte
	FunctionError string
}

// headerTraceID carries the X-Ray tracing header of a caller.
const headerTraceID = "X-Amzn-Trace-Id"

// InvokeOption sets an optional part of the request InvokeFunctionSync sends.
type InvokeOption func(*http.Request)

// WithTraceOf passes the X-Ray tracing header of caller, if it has one, on to
// the function.
func WithTraceOf(caller *http.Request) InvokeOption {
	return func(req *http.Request) {
		if trace := caller.Header.Get(headerTraceID); trace != "" {
			req.Header.Set(headerTraceID, trace)
		}
	}
}

// InvokeFunctionSync POSTs the event to kumo's own Lambda invoke endpoint and
// returns the function's response.
//
// Going through the HTTP endpoint rather than the lambda package keeps the
// execute-api data plane free of a dependency on it, and means every execution
// backend (Runtime API handler, InvokeEndpoint) is reached the same way.
func InvokeFunctionSync(
	ctx context.Context, baseURL, name string, event []byte, opts ...InvokeOption,
) (InvokeResult, error) {
	endpoint := fmt.Sprintf("%s/2015-03-31/functions/%s/invocations", baseURL, name)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(event))
	if err != nil {
		return InvokeResult{}, fmt.Errorf("execapi: build invoke request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Amz-Invocation-Type", "RequestResponse")
	req.Header.Set("Authorization", awsauth.ScopeHeader("lambda"))

	for _, opt := range opts {
		opt(req)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("execapi: invoke lambda: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("execapi: read invoke response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return InvokeResult{}, fmt.Errorf("execapi: lambda invoke returned status %d", resp.StatusCode)
	}

	return InvokeResult{Payload: respBody, FunctionError: resp.Header.Get("X-Amz-Function-Error")}, nil
}

// proxyResponseEnvelope is the response a Lambda proxy integration returns.
// StatusCode is a pointer to distinguish "absent" from zero.
type proxyResponseEnvelope struct {
	StatusCode        *int                `json:"statusCode"`
	Headers           map[string]string   `json:"headers"`
	MultiValueHeaders map[string][]string `json:"multiValueHeaders"`
	Body              string              `json:"body"`
	IsBase64Encoded   bool                `json:"isBase64Encoded"`
	Cookies           []string            `json:"cookies"` // payload 2.0 only
}

// inferredBody returns the body of the 200 answer payload format 2.0 makes of a
// function's output that is JSON without a statusCode: the text of a string, and
// any other value as it was written.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-develop-integrations-lambda.html
func inferredBody(output []byte) ([]byte, bool) {
	if !json.Valid(output) {
		return nil, false
	}

	var object map[string]json.RawMessage
	if json.Unmarshal(output, &object) == nil && object["statusCode"] != nil && string(object["statusCode"]) != "null" {
		return nil, false
	}

	var text string
	if bytes.HasPrefix(bytes.TrimSpace(output), []byte(`"`)) && json.Unmarshal(output, &text) == nil {
		return []byte(text), true
	}

	return output, true
}

// writeProxyResponse unwraps the Lambda proxy response envelope and writes it.
//
// For 1.0 a missing statusCode is a malformed response -> 502 (matching real
// API Gateway). For 2.0, per the HTTP API spec, a response without statusCode
// that is valid JSON is returned as a 200 with that JSON as the body.
func writeProxyResponse(w http.ResponseWriter, respBody []byte, v2 bool) {
	var env proxyResponseEnvelope

	err := json.Unmarshal(respBody, &env)
	if err != nil || env.StatusCode == nil {
		if body, ok := inferredBody(respBody); v2 && ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)

			return
		}

		writeError(w, http.StatusBadGateway)

		return
	}

	out := []byte(env.Body)

	if env.IsBase64Encoded {
		decoded, derr := base64.StdEncoding.DecodeString(env.Body)
		if derr != nil {
			writeError(w, http.StatusBadGateway)

			return
		}

		out = decoded
	}

	for k, v := range env.Headers {
		w.Header().Set(k, v)
	}

	for k, vs := range env.MultiValueHeaders {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}

	if v2 {
		for _, cookie := range env.Cookies {
			w.Header().Add("Set-Cookie", cookie)
		}
	}

	w.WriteHeader(*env.StatusCode)
	_, _ = w.Write(out)
}

// forwardClient sends the requests of HTTP_PROXY integrations.
var forwardClient = &http.Client{Transport: httpclient.NewTransport()}

// backendRequest returns the request an HTTP_PROXY integration forwards and the
// URL it sends it to: the caller's request with the method of the integration
// and its parameter mappings applied.
func backendRequest(t *Target, r *http.Request, req *Request) (*http.Request, string, error) {
	uri, err := httpProxyURL(t, r, req)
	if err != nil {
		return nil, "", err
	}

	out := r.Clone(r.Context())
	if t.Method != "" && t.Method != methodAny {
		out.Method = t.Method
	}

	for _, p := range mappedParameters(t, r, req, toHeader) {
		out.Header.Set(p.name, p.values[0])
	}

	for _, p := range mappedParameters(t, r, req, toMultiValue) {
		out.Header.Del(p.name)

		for _, v := range p.values {
			out.Header.Add(p.name, v)
		}
	}

	return out, uri, nil
}

// httpProxyURL returns the URL an HTTP_PROXY integration forwards to: its URI,
// each {name} filled with the path parameter of that name or the value mapped to
// it, and the query string of the request, with the mapped parameters set, added
// to its own. It is empty without a URI.
func httpProxyURL(t *Target, r *http.Request, req *Request) (string, error) {
	if t.URI == "" {
		return "", nil
	}

	values := maps.Clone(req.PathParameters)
	if values == nil || t.Mapping != nil {
		values = map[string]string{}
	}

	for _, p := range mappedParameters(t, r, req, toPath) {
		values[p.name] = p.values[0]
	}

	pairs := make([]string, 0, 4*len(values))

	for name, value := range values {
		// A greedy value keeps its slashes.
		segments := strings.Split(value, "/")
		for i := range segments {
			segments[i] = url.PathEscape(segments[i])
		}

		escaped := strings.Join(segments, "/")
		pairs = append(pairs, "{"+name+"}", escaped, "{"+name+"+}", escaped)
	}

	target, err := url.Parse(strings.NewReplacer(pairs...).Replace(t.URI))
	if err != nil {
		return "", fmt.Errorf("execapi: integration URI: %w", err)
	}

	rawQuery := mappedQuery(t, r, req)
	if target.RawQuery != "" && rawQuery != "" {
		rawQuery = target.RawQuery + "&" + rawQuery
	}

	if rawQuery != "" {
		target.RawQuery = rawQuery
	}

	return target.String(), nil
}

// forwardHTTP proxies the request to uri, the target of an HTTP_PROXY
// integration.
func forwardHTTP(w http.ResponseWriter, r *http.Request, uri string) {
	if uri == "" {
		writeError(w, http.StatusInternalServerError)

		return
	}

	status, header, body, err := callBackend(r, uri)
	if err != nil {
		writeError(w, http.StatusBadGateway)

		return
	}

	for k, vs := range header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}

	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// callBackend sends the method, headers and body of r to uri and returns what
// the backend answered.
func callBackend(r *http.Request, uri string) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, uri, r.Body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("execapi: build backend request: %w", err)
	}

	for k, vs := range r.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	resp, err := forwardClient.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("execapi: call backend: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("execapi: read backend response: %w", err)
	}

	return resp.StatusCode, resp.Header, body, nil
}

// LambdaFunctionNameFromURI extracts the FunctionName to invoke, qualifier
// included, from an AWS_PROXY integration URI. It accepts both the v1 REST form
//
//	arn:aws:apigateway:{region}:lambda:path/2015-03-31/functions/{lambdaArn}/invocations
//
// and the v2 HTTP API form, which is the bare Lambda function ARN
//
//	arn:aws:lambda:{region}:{account}:function:{name}[:qualifier]
//
// The same URI shape is used by API Gateway authorizerUri, so the API Gateway
// service reuses this to resolve a REQUEST authorizer's target function.
func LambdaFunctionNameFromURI(uri string) string {
	const (
		marker = "/functions/"
		suffix = "/invocations"
	)

	rest := uri

	if start := strings.Index(uri, marker); start >= 0 {
		rest = uri[start+len(marker):]
		if end := strings.Index(rest, suffix); end >= 0 {
			rest = rest[:end]
		}
	}

	// rest is the Lambda ARN (or bare name).
	name := awsname.LambdaFunctionName(rest)

	// A qualifier written as a stage variable that was not substituted cannot
	// be passed on.
	if base, _, found := strings.Cut(name, ":${"); found {
		return base
	}

	return name
}

// writeError writes an API Gateway style error body.
func writeError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": "Internal server error"})
}
