package execapi

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// HTTPMappings are the parameter mappings of an HTTP API integration. A key is
// an action on a part of a request or response, such as overwrite:header.x-id.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-parameter-mapping.html
type HTTPMappings struct {
	Request  map[string]string            // applied by HTTP_PROXY
	Response map[string]map[string]string // by the status code of the response
}

// The actions of a mapping, in the order they are applied in.
const (
	actionRemove    = "remove"
	actionOverwrite = "overwrite"
	actionAppend    = "append"
)

var mappingActions = []string{actionRemove, actionOverwrite, actionAppend}

// The parts of a request or response a mapping changes.
const (
	locationHeader = "header"
	locationQuery  = "querystring"
	locationPath   = "path"
	locationStatus = "statuscode"
)

var mappingKeyPattern = regexp.MustCompile(`^(?:(append|overwrite|remove):(header|querystring)\.(.+)|` +
	`overwrite:(path|statuscode))$`)

// bracedReference matches a reference inside a value, such as ${request.path}.
var bracedReference = regexp.MustCompile(`\$\{([^}]*)\}`)

// reservedHeaders are the headers no mapping can change, with those under
// reservedPrefixes.
var reservedHeaders = []string{
	"authorization", "connection", "content-encoding", "content-length", "content-location", "forwarded",
	"keep-alive", "origin", "proxy-authenticate", "proxy-authorization", "te", "trailers", "transfer-encoding",
	"upgrade", "x-forwarded-for", "x-forwarded-host", "x-forwarded-proto", "via",
}

var reservedPrefixes = []string{"access-control-", "apigw-", "x-amz-", "x-amzn-"}

// ErrMapping reports a parameter mapping an HTTP API does not take.
var ErrMapping = errors.New("execapi: invalid parameter mapping")

type parameterMapping struct {
	action, location, name, value string
}

func parseMapping(key, value string) (parameterMapping, bool) {
	groups := mappingKeyPattern.FindStringSubmatch(key)
	if groups == nil {
		return parameterMapping{}, false
	}

	if groups[4] != "" {
		return parameterMapping{action: actionOverwrite, location: groups[4], value: value}, true
	}

	return parameterMapping{action: groups[1], location: groups[2], name: groups[3], value: value}, true
}

// CheckRequestMapping refuses a key a request mapping cannot have.
func CheckRequestMapping(key string) error {
	return checkMapping(key, locationHeader, locationQuery, locationPath)
}

// CheckResponseMapping refuses a key a response mapping cannot have.
func CheckResponseMapping(key string) error {
	return checkMapping(key, locationHeader, locationStatus)
}

func checkMapping(key string, locations ...string) error {
	mapping, ok := parseMapping(key, "")
	if !ok || !slices.Contains(locations, mapping.location) {
		return fmt.Errorf("%w: %s", ErrMapping, key)
	}

	if mapping.location == locationHeader && isReservedHeader(mapping.name) {
		return fmt.Errorf("%w: %s changes a reserved header", ErrMapping, key)
	}

	return nil
}

func isReservedHeader(name string) bool {
	name = strings.ToLower(name)

	return slices.Contains(reservedHeaders, name) ||
		slices.ContainsFunc(reservedPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

// orderedMappings returns the mappings in the order they apply in. Keys that
// are none are left out: an earlier version took any.
func orderedMappings(mappings map[string]string) []parameterMapping {
	ordered := make([]parameterMapping, 0, len(mappings))

	for _, key := range slices.Sorted(maps.Keys(mappings)) {
		if mapping, ok := parseMapping(key, mappings[key]); ok {
			ordered = append(ordered, mapping)
		}
	}

	slices.SortStableFunc(ordered, func(a, b parameterMapping) int {
		return cmp.Compare(slices.Index(mappingActions, a.action), slices.Index(mappingActions, b.action))
	})

	return ordered
}

// mappingSource is what the values of mappings refer to.
type mappingSource struct {
	r        *http.Request
	req      *Request
	response *bufferedResponse // nil for a request mapping
}

// value evaluates the value of a mapping: a reference such as
// $request.header.x, or text with references in braces. It reports false for a
// reference to what is not there.
func (s mappingSource) value(text string) (string, bool) {
	if selector, ok := strings.CutPrefix(text, "$"); ok && !strings.HasPrefix(selector, "{") {
		return s.lookup(selector)
	}

	return bracedReference.ReplaceAllStringFunc(text, func(reference string) string {
		found, _ := s.lookup(reference[2 : len(reference)-1])

		return found
	}), true
}

func (s mappingSource) lookup(selector string) (string, bool) {
	scope, rest, _ := strings.Cut(selector, ".")

	var found string

	switch scope {
	case "request":
		return s.requestValue(rest)
	case "response":
		return s.responseValue(rest)
	case "context":
		found = contextVariable(rest, s.r, s.req)
	case "stageVariables":
		found = s.req.StageVariables[rest]
	}

	return found, found != ""
}

func (s mappingSource) requestValue(selector string) (string, bool) {
	if path, ok := strings.CutPrefix(selector, "body"); ok {
		return first(bodyValues(s.req.Body, path))
	}

	location, name, _ := strings.Cut(selector, ".")

	var values []string

	switch {
	case location == locationPath && name == "":
		return s.req.Path, true
	case location == locationPath:
		values = present(s.req.PathParameters[name])
	case location == locationHeader:
		values = s.r.Header.Values(name)
	case location == locationQuery:
		values = s.r.URL.Query()[name]
	}

	// Several values of a header or query string parameter are joined.
	return strings.Join(values, ","), len(values) > 0
}

func (s mappingSource) responseValue(selector string) (string, bool) {
	if s.response == nil {
		return "", false
	}

	if path, ok := strings.CutPrefix(selector, "body"); ok {
		return first(bodyValues(s.response.body.Bytes(), path))
	}

	name, ok := strings.CutPrefix(selector, "header.")
	values := s.response.header.Values(name)

	return strings.Join(values, ","), ok && len(values) > 0
}

func first(values []string) (string, bool) {
	if len(values) == 0 {
		return "", false
	}

	return values[0], true
}

// mapHeader applies a mapping of a header.
func mapHeader(header http.Header, mapping *parameterMapping, source mappingSource) {
	if mapping.action == actionRemove {
		header.Del(mapping.name)

		return
	}

	value, ok := source.value(mapping.value)
	if !ok {
		return
	}

	if mapping.action == actionAppend {
		header.Add(mapping.name, value)

		return
	}

	header.Set(mapping.name, value)
}

// mapRequest applies the request mappings to the backend request out, of the
// caller's request r, and returns the URL to send it to.
func (m *HTTPMappings) mapRequest(out *http.Request, uri string, r *http.Request, req *Request) (string, error) {
	target, err := url.Parse(uri)
	if err != nil {
		return "", fmt.Errorf("execapi: integration URI: %w", err)
	}

	source := mappingSource{r: r, req: req}

	for _, mapping := range orderedMappings(m.Request) {
		switch mapping.location {
		case locationHeader:
			mapHeader(out.Header, &mapping, source)
		case locationQuery:
			query := target.Query()
			mapQuery(query, &mapping, source)
			target.RawQuery = query.Encode()
		case locationPath:
			if value, ok := source.value(mapping.value); ok {
				target.Path, target.RawPath = "/"+strings.TrimPrefix(value, "/"), ""
			}
		}
	}

	return target.String(), nil
}

// mapQuery applies a mapping of a query string parameter, whose name, unlike
// that of a header, is case-sensitive.
func mapQuery(query url.Values, mapping *parameterMapping, source mappingSource) {
	if mapping.action == actionRemove {
		query.Del(mapping.name)

		return
	}

	value, ok := source.value(mapping.value)

	switch {
	case !ok:
	case mapping.action == actionAppend:
		query.Add(mapping.name, value)
	default:
		query.Set(mapping.name, value)
	}
}

// bufferedResponse holds a response until its mappings are applied.
type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

// Header implements http.ResponseWriter.
func (b *bufferedResponse) Header() http.Header { return b.header }

// WriteHeader implements http.ResponseWriter.
func (b *bufferedResponse) WriteHeader(status int) { b.status = cmp.Or(b.status, status) }

// Write implements http.ResponseWriter.
func (b *bufferedResponse) Write(data []byte) (int, error) {
	n, err := b.body.Write(data)
	if err != nil {
		return n, fmt.Errorf("execapi: buffer response: %w", err)
	}

	return n, nil
}

// writeResponse writes the response the mappings of its status code make of
// buffered.
func (m *HTTPMappings) writeResponse(w http.ResponseWriter, buffered *bufferedResponse, r *http.Request, req *Request) {
	status := cmp.Or(buffered.status, http.StatusOK)
	source := mappingSource{r: r, req: req, response: buffered}
	header := buffered.header.Clone()

	for _, mapping := range orderedMappings(m.Response[strconv.Itoa(status)]) {
		switch mapping.location {
		case locationHeader:
			mapHeader(header, &mapping, source)
		case locationStatus:
			if value, ok := source.value(mapping.value); ok {
				status = statusOr(value, status)
			}
		}
	}

	maps.Copy(w.Header(), header)
	w.WriteHeader(status)
	_, _ = io.Copy(w, &buffered.body)
}

// statusOr returns value as a status code, or else fallback.
func statusOr(value string, fallback int) int {
	status, err := strconv.Atoi(value)
	if err != nil || status < http.StatusOK || status > 599 {
		return fallback
	}

	return status
}
