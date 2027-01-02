package execapi

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Where a REST integration can map a request parameter to.
const (
	toPath       = "integration.request.path."
	toQuery      = "integration.request.querystring."
	toMultiQuery = "integration.request.multivaluequerystring."
	toHeader     = "integration.request.header."
	toMultiValue = "integration.request.multivalueheader."
)

// mappedParameter is the value a REST integration gives one of the parameters of
// its backend request.
type mappedParameter struct {
	name   string
	values []string
}

// substituteStageVariables replaces each ${stageVariables.name} of uri with the
// variable's value. A variable the stage does not define stays as written.
func substituteStageVariables(uri string, variables map[string]string) string {
	pairs := make([]string, 0, 2*len(variables))
	for name, value := range variables {
		pairs = append(pairs, "${stageVariables."+name+"}", value)
	}

	return strings.NewReplacer(pairs...).Replace(uri)
}

// mappedParameters returns what the requestParameters of t give the parameters
// under prefix. A parameter whose source the request does not have is left out.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/request-response-data-mappings.html
func mappedParameters(t *Target, r *http.Request, req *Request, prefix string) []mappedParameter {
	var mapped []mappedParameter

	// In the order of the targets, so that two mappings of one name always
	// apply the same way.
	for _, target := range slices.Sorted(maps.Keys(t.RequestParameters)) {
		name, ok := strings.CutPrefix(target, prefix)
		if !ok {
			continue
		}

		if values := sourceValues(t.RequestParameters[target], r, req); len(values) > 0 {
			mapped = append(mapped, mappedParameter{name: name, values: values})
		}
	}

	return mapped
}

// mappedQuery returns the query string of the backend request: the caller's,
// as it was written unless a mapping sets one of its parameters. An integration
// that is not a proxy sends only the mapped ones.
func mappedQuery(t *Target, r *http.Request, req *Request) string {
	mapped := append(mappedParameters(t, r, req, toQuery), mappedParameters(t, r, req, toMultiQuery)...)
	if len(mapped) == 0 && t.Mapping == nil {
		return r.URL.RawQuery
	}

	query := url.Values{}
	if t.Mapping == nil {
		query = r.URL.Query()
	}

	for _, p := range mapped {
		query[p.name] = p.values
	}

	return query.Encode()
}

// sourceValues returns the values of the source of a mapping: a 'literal', a
// part of the method request, a stage variable or a context variable.
func sourceValues(source string, r *http.Request, req *Request) []string {
	if len(source) >= 2 && strings.HasPrefix(source, "'") && strings.HasSuffix(source, "'") {
		return []string{source[1 : len(source)-1]}
	}

	if name, ok := strings.CutPrefix(source, "stageVariables."); ok {
		return present(req.StageVariables[name])
	}

	if name, ok := strings.CutPrefix(source, "context."); ok {
		return present(contextVariable(name, r, req))
	}

	rest, ok := strings.CutPrefix(source, "method.request.")
	if !ok {
		return nil
	}

	if path, ok := strings.CutPrefix(rest, "body"); ok {
		return bodyValues(req.Body, path)
	}

	location, name, _ := strings.Cut(rest, ".")

	switch location {
	case "path":
		return present(req.PathParameters[name])
	case "querystring":
		return last(r.URL.Query()[name])
	case "multivaluequerystring":
		return r.URL.Query()[name]
	case "header":
		return last(r.Header.Values(name))
	case "multivalueheader":
		return r.Header.Values(name)
	default:
		return nil
	}
}

// bodyValues returns the whole body, or what the JSON path of a source such as
// body.pets[0].name selects in it.
func bodyValues(body []byte, path string) []string {
	if path == "" {
		return present(string(body))
	}

	if path[0] != '.' && path[0] != '[' {
		return nil
	}

	value, ok := selectJSON(body, path)
	if !ok {
		return nil
	}

	return present(jsonText(value))
}

// mapsBody reports whether a request parameter of t, or a parameter mapping of
// an HTTP API, comes from the body.
func mapsBody(t *Target) bool {
	sources := slices.Collect(maps.Values(t.RequestParameters))

	if t.HTTPMappings != nil {
		sources = append(sources, slices.Collect(maps.Values(t.HTTPMappings.Request))...)

		for _, parameters := range t.HTTPMappings.Response {
			sources = append(sources, slices.Collect(maps.Values(parameters))...)
		}
	}

	return slices.ContainsFunc(sources, func(source string) bool { return strings.Contains(source, "request.body") })
}

// contextVariable returns the $context variable called name, or "" for one kumo
// does not have. $context.requestId differs each time it is read.
func contextVariable(name string, r *http.Request, req *Request) string {
	if key, ok := strings.CutPrefix(name, "authorizer."); ok {
		if value, ok := req.Authorizer.payload1()[key]; ok {
			return fmt.Sprint(value)
		}

		return ""
	}

	switch name {
	case "accountId":
		return service.AccountID()
	case "apiId":
		return req.APIID
	case "domainName":
		return r.Host
	case "httpMethod":
		return r.Method
	case "identity.sourceIp":
		return remoteIP(r.RemoteAddr)
	case "path":
		return stagePath(req.Stage, req.Path)
	case "requestId":
		return uuid.New().String()
	case "resourcePath":
		return req.ResourcePath
	case "stage":
		return req.Stage
	default:
		return ""
	}
}

func present(value string) []string {
	if value == "" {
		return nil
	}

	return []string{value}
}

func last(values []string) []string {
	if len(values) == 0 {
		return nil
	}

	return values[len(values)-1:]
}
