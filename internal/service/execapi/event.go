package execapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// defaultStage is the HTTP API catch-all stage, served at the root of the
// API's invoke URL.
const defaultStage = "$default"

// stagePath builds the path of a request as the invoke URL has it. The $default
// stage is not part of that path on AWS, so only a named stage contributes a
// segment.
func stagePath(stage, path string) string {
	if stage == defaultStage {
		return path
	}

	return "/" + stage + path
}

// proxyEventV1 is the API Gateway proxy integration input event for REST APIs
// and HTTP API payload format 1.0.
type proxyEventV1 struct {
	Resource                        string              `json:"resource"`
	Path                            string              `json:"path"`
	HTTPMethod                      string              `json:"httpMethod"`
	Headers                         map[string]string   `json:"headers"`
	MultiValueHeaders               map[string][]string `json:"multiValueHeaders"`
	QueryStringParameters           map[string]string   `json:"queryStringParameters"`
	MultiValueQueryStringParameters map[string][]string `json:"multiValueQueryStringParameters"`
	PathParameters                  map[string]string   `json:"pathParameters"`
	StageVariables                  map[string]string   `json:"stageVariables"`
	RequestContext                  requestContextV1    `json:"requestContext"`
	Body                            string              `json:"body"`
	IsBase64Encoded                 bool                `json:"isBase64Encoded"`
}

type requestContextV1 struct {
	ResourcePath string `json:"resourcePath"`
	HTTPMethod   string `json:"httpMethod"`
	Path         string `json:"path"`
	APIID        string `json:"apiId"`
	Stage        string `json:"stage"`
	RequestID    string `json:"requestId"`
	// Authorizer is absent from a request no authorizer allowed.
	Authorizer map[string]any `json:"authorizer,omitempty"`
}

// newRequestContextV1 returns the requestContext of a payload 1.0 event.
func newRequestContextV1(r *http.Request, req *Request) requestContextV1 {
	return requestContextV1{
		ResourcePath: req.ResourcePath,
		HTTPMethod:   r.Method,
		Path:         stagePath(req.Stage, req.Path),
		APIID:        req.APIID,
		Stage:        req.Stage,
		RequestID:    uuid.New().String(),
		Authorizer:   req.Authorizer.payload1(),
	}
}

// buildEventV1 builds the payload-1.0 proxy event from the HTTP request.
func buildEventV1(r *http.Request, req *Request, body []byte) ([]byte, error) {
	headers, multiHeaders := collectHeaders(r)
	query, multiQuery := collectQuery(r)

	event := proxyEventV1{
		Resource:                        req.ResourcePath,
		Path:                            req.Path,
		HTTPMethod:                      r.Method,
		Headers:                         headers,
		MultiValueHeaders:               multiHeaders,
		QueryStringParameters:           emptyToNil(query),
		MultiValueQueryStringParameters: emptyMultiToNil(multiQuery),
		PathParameters:                  emptyToNil(req.PathParameters),
		StageVariables:                  emptyToNil(req.StageVariables),
		Body:                            string(body),
		RequestContext:                  newRequestContextV1(r, req),
	}

	data, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("marshal v1 event: %w", err)
	}

	return data, nil
}

// proxyEventV2 is the HTTP API payload format 2.0 input event.
type proxyEventV2 struct {
	Version               string            `json:"version"`
	RouteKey              string            `json:"routeKey"`
	RawPath               string            `json:"rawPath"`
	RawQueryString        string            `json:"rawQueryString"`
	Cookies               []string          `json:"cookies,omitempty"`
	Headers               map[string]string `json:"headers"`
	QueryStringParameters map[string]string `json:"queryStringParameters,omitempty"`
	PathParameters        map[string]string `json:"pathParameters,omitempty"`
	StageVariables        map[string]string `json:"stageVariables,omitempty"`
	RequestContext        requestContextV2  `json:"requestContext"`
	Body                  string            `json:"body,omitempty"`
	IsBase64Encoded       bool              `json:"isBase64Encoded"`
}

type requestContextV2 struct {
	AccountID    string             `json:"accountId"`
	APIID        string             `json:"apiId"`
	DomainName   string             `json:"domainName"`
	DomainPrefix string             `json:"domainPrefix"`
	Stage        string             `json:"stage"`
	RouteKey     string             `json:"routeKey"`
	RequestID    string             `json:"requestId"`
	Time         string             `json:"time"`
	TimeEpoch    int64              `json:"timeEpoch"`
	HTTP         httpV2             `json:"http"`
	Authorizer   *AuthorizerContext `json:"authorizer,omitempty"`
}

type httpV2 struct {
	Method    string `json:"method"`
	Path      string `json:"path"`
	Protocol  string `json:"protocol"`
	SourceIP  string `json:"sourceIp"`
	UserAgent string `json:"userAgent"`
}

// AuthorizerContext is the requestContext.authorizer block of a request an
// authorizer allowed. It marshals as the block of a payload 2.0 event.
type AuthorizerContext struct {
	JWT *JWTAuthorizerClaims `json:"jwt,omitempty"`
	// Lambda is the context a Lambda authorizer of an HTTP API answered with.
	Lambda map[string]any `json:"lambda,omitempty"`
	// REST is the whole block as a REST API hands it to an integration.
	REST map[string]any `json:"-"`
}

// payload1 returns the requestContext.authorizer of a payload 1.0 event.
func (a *AuthorizerContext) payload1() map[string]any {
	switch {
	case a == nil:
		return nil
	case a.JWT != nil:
		return map[string]any{"claims": a.JWT.Claims, "scopes": a.JWT.Scopes}
	case a.Lambda != nil:
		return a.Lambda
	default:
		return a.REST
	}
}

// JWTAuthorizerClaims is requestContext.authorizer.jwt: the validated
// token's claims (stringified the way API Gateway renders them) and scopes.
type JWTAuthorizerClaims struct {
	Claims map[string]string `json:"claims"`
	Scopes []string          `json:"scopes,omitempty"`
}

// buildEventV2 builds the payload-2.0 proxy event from the HTTP request.
func buildEventV2(r *http.Request, req *Request, body []byte) ([]byte, error) {
	data, err := json.Marshal(newEventV2(r, req, body))
	if err != nil {
		return nil, fmt.Errorf("marshal v2 event: %w", err)
	}

	return data, nil
}

// newEventV2 returns the payload-2.0 proxy event of the request.
func newEventV2(r *http.Request, req *Request, body []byte) proxyEventV2 {
	path := stagePath(req.Stage, req.Path)
	now := time.Now().UTC()
	domain := hostWithoutPort(r.Host)
	domainPrefix, _, _ := strings.Cut(domain, ".")
	sourceIP := remoteIP(r.RemoteAddr)
	proto, port := forwardedProtoAndPort(r)
	headers, cookies := payload2Headers(r.Header, r.Host, sourceIP, proto, port)
	text, isBase64 := encodeBody(body)

	return proxyEventV2{
		Version:               payloadFormat2,
		RouteKey:              req.RouteKey,
		RawPath:               path,
		RawQueryString:        r.URL.RawQuery,
		Cookies:               cookies,
		Headers:               headers,
		QueryStringParameters: joinedQuery(r.URL.Query()),
		PathParameters:        emptyToNil(req.PathParameters),
		StageVariables:        emptyToNil(req.StageVariables),
		Body:                  text,
		IsBase64Encoded:       isBase64,
		RequestContext: requestContextV2{
			AccountID:    service.AccountID(),
			APIID:        req.APIID,
			DomainName:   domain,
			DomainPrefix: domainPrefix,
			Stage:        req.Stage,
			RouteKey:     req.RouteKey,
			RequestID:    uuid.New().String(),
			Time:         now.Format(payload2TimeLayout),
			TimeEpoch:    now.UnixMilli(),
			HTTP: httpV2{
				Method:    r.Method,
				Path:      path,
				Protocol:  r.Proto,
				SourceIP:  sourceIP,
				UserAgent: r.UserAgent(),
			},
			Authorizer: req.Authorizer,
		},
	}
}

func collectHeaders(r *http.Request) (map[string]string, map[string][]string) {
	single := map[string]string{}
	multi := map[string][]string{}

	for k, vs := range r.Header {
		multi[k] = vs

		if len(vs) > 0 {
			single[k] = vs[len(vs)-1]
		}
	}

	return single, multi
}

func collectQuery(r *http.Request) (map[string]string, map[string][]string) {
	single := map[string]string{}
	multi := map[string][]string{}

	for k, vs := range r.URL.Query() {
		multi[k] = vs

		if len(vs) > 0 {
			single[k] = vs[len(vs)-1]
		}
	}

	return single, multi
}

// encodeBody returns a request body as an event carries it: as it is when it is
// text, and in base64 otherwise, which JSON would not keep intact.
func encodeBody(body []byte) (text string, isBase64 bool) {
	if utf8.Valid(body) {
		return string(body), false
	}

	return base64.StdEncoding.EncodeToString(body), true
}

func emptyToNil(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}

	return m
}

func emptyMultiToNil(m map[string][]string) map[string][]string {
	if len(m) == 0 {
		return nil
	}

	return m
}
