package execapi

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Integration types of a REST API that are not proxies.
const (
	TypeAWS  = "AWS"
	TypeHTTP = "HTTP"
	TypeMock = "MOCK"
)

// The passthrough behaviors that refuse a request no template is for.
const (
	passthroughNever       = "NEVER"
	passthroughNoTemplates = "WHEN_NO_TEMPLATES"
)

const contentTypeJSON = "application/json"

// responseHeader is what a response parameter of a header starts with.
const responseHeader = "method.response.header."

// Mapping is what a REST integration that is not a proxy does with a request
// and with what its backend answers.
type Mapping struct {
	RequestTemplates    map[string]string // by content type
	PassthroughBehavior string
	Responses           []IntegrationResponse
}

// IntegrationResponse is one of the responses of an integration.
type IntegrationResponse struct {
	StatusCode       int
	SelectionPattern string            // empty for the default response
	Parameters       map[string]string // method.response.header.{name} to its source
	Templates        map[string]string // by content type
	Declared         bool              // the method has a response of StatusCode
}

// answer is what the backend of a mapped integration answered.
type answer struct {
	match  string // what the selection patterns of the responses are matched with
	header http.Header
	body   []byte
}

// mockStatusCode matches the status code a MOCK integration is asked for, in
// JSON or in the looser notation API Gateway takes too.
var mockStatusCode = regexp.MustCompile(`["']?statusCode["']?\s*:\s*["']?(\d{3})`)

var errUnsupportedBackend = errors.New("execapi: kumo calls only Lambda functions of the AWS integrations")

// dispatchMapped serves a request with an integration that is not a proxy.
func dispatchMapped(w http.ResponseWriter, r *http.Request, t *Target, req *Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusInternalServerError)

		return
	}

	payload, templated, status := requestPayload(t.Mapping, r, req, body)
	if status != 0 {
		writeMappingError(w, status, req)

		return
	}

	var got answer

	switch t.Type {
	case TypeMock:
		got, err = mockAnswer(payload, templated)
	case TypeHTTP:
		got, err = httpAnswer(t, r, req, payload)
	default:
		got, err = lambdaAnswer(t, r, req, payload)
	}

	if err != nil {
		slog.Warn("execute-api: integration failed", "error", err, "apiId", req.APIID)
		writeError(w, http.StatusInternalServerError)

		return
	}

	response, ok := selectResponse(t.Mapping.Responses, got.match)
	if !ok || !response.Declared {
		slog.Warn("execute-api: no integration response with a method response", "match", got.match, "apiId", req.APIID)
		writeError(w, http.StatusInternalServerError)

		return
	}

	writeMapped(w, r, req, &response, &got)
}

// writeMappingError answers a request the request mapping refused.
func writeMappingError(w http.ResponseWriter, status int, req *Request) {
	if status != http.StatusUnsupportedMediaType {
		slog.Warn("execute-api: mapping template kumo cannot evaluate", "apiId", req.APIID)
		writeError(w, status)

		return
	}

	w.Header().Set("Content-Type", contentTypeJSON)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": "Unsupported Media Type"})
}

// requestPayload returns what the integration receives: the template for the
// content type of the request, or else its body. A non-zero status refuses the
// request.
// https://docs.aws.amazon.com/apigateway/latest/developerguide/integration-passthrough-behaviors.html
func requestPayload(m *Mapping, r *http.Request, req *Request, body []byte) ([]byte, bool, int) {
	contentType := mediaType(r.Header.Get("Content-Type"))

	if template, ok := m.RequestTemplates[cmp.Or(contentType, contentTypeJSON)]; ok {
		rendered, ok := renderTemplate(template, body, r, req)
		if !ok {
			return nil, false, http.StatusInternalServerError
		}

		return []byte(rendered), true, 0
	}

	if m.PassthroughBehavior == passthroughNever ||
		m.PassthroughBehavior == passthroughNoTemplates && len(m.RequestTemplates) > 0 {
		return nil, false, http.StatusUnsupportedMediaType
	}

	return body, false, 0
}

// mediaType returns the type of a Content-Type or Accept value without its
// parameters.
func mediaType(value string) string {
	first, _, _ := strings.Cut(value, ",")

	parsed, _, err := mime.ParseMediaType(first)
	if err != nil {
		return ""
	}

	return parsed
}

// mockAnswer answers a MOCK integration with the status code payload asks for.
// Without a request template the default response is the answer.
func mockAnswer(payload []byte, templated bool) (answer, error) {
	found := mockStatusCode.FindSubmatch(payload)
	if found == nil {
		if templated {
			return answer{}, errors.New("execapi: the request template of the MOCK integration gives no statusCode")
		}

		return answer{}, nil
	}

	return answer{match: string(found[1])}, nil
}

// httpAnswer calls the backend of an HTTP integration, which receives what is
// mapped to it.
func httpAnswer(t *Target, r *http.Request, req *Request, payload []byte) (answer, error) {
	out, uri, err := backendRequest(t, r, req)
	if err != nil {
		return answer{}, err
	}

	out.Body = io.NopCloser(bytes.NewReader(payload))
	out.Header = http.Header{}

	for _, name := range []string{"Content-Type", "Accept"} {
		if value := r.Header.Get(name); value != "" {
			out.Header.Set(name, value)
		}
	}

	for _, p := range mappedParameters(t, r, req, toHeader) {
		out.Header.Set(p.name, p.values[0])
	}

	for _, p := range mappedParameters(t, r, req, toMultiValue) {
		out.Header[http.CanonicalHeaderKey(p.name)] = p.values
	}

	status, header, body, err := callBackend(out, uri)
	if err != nil {
		return answer{}, err
	}

	return answer{match: strconv.Itoa(status), header: header, body: body}, nil
}

// lambdaAnswer invokes the function of an AWS integration. The selection
// patterns are matched with the errorMessage of a function that failed.
func lambdaAnswer(t *Target, r *http.Request, req *Request, payload []byte) (answer, error) {
	name := LambdaFunctionNameFromURI(t.URI)
	if name == "" || !strings.Contains(t.URI, ":lambda:path/") {
		return answer{}, errUnsupportedBackend
	}

	if len(payload) == 0 {
		payload = []byte("{}")
	}

	result, err := InvokeFunctionSync(r.Context(), req.BaseURL, name, payload, WithTraceOf(r))
	if err != nil {
		return answer{}, err
	}

	got := answer{header: http.Header{"Content-Type": {contentTypeJSON}}, body: result.Payload}

	if result.FunctionError != "" {
		var failure struct {
			ErrorMessage string `json:"errorMessage"`
		}

		if err := json.Unmarshal(result.Payload, &failure); err == nil {
			got.match = failure.ErrorMessage
		}
	}

	return got, nil
}

// selectResponse returns the response whose selection pattern matches all of
// match, or else the default one.
func selectResponse(responses []IntegrationResponse, match string) (IntegrationResponse, bool) {
	sorted := slices.SortedFunc(slices.Values(responses), func(a, b IntegrationResponse) int {
		return cmp.Compare(a.StatusCode, b.StatusCode)
	})

	if match != "" {
		for i := range sorted {
			if matchesPattern(sorted[i].SelectionPattern, match) {
				return sorted[i], true
			}
		}
	}

	for i := range sorted {
		if sorted[i].SelectionPattern == "" {
			return sorted[i], true
		}
	}

	return IntegrationResponse{}, false
}

// matchesPattern reports whether pattern, if there is one, matches all of text.
func matchesPattern(pattern, text string) bool {
	if pattern == "" {
		return false
	}

	compiled, err := regexp.Compile(`\A(?:` + pattern + `)\z`)
	if err != nil {
		slog.Warn("execute-api: selection pattern kumo cannot evaluate", "pattern", pattern, "error", err)

		return false
	}

	return compiled.MatchString(text)
}

// writeMapped writes response, made of what the backend answered.
func writeMapped(w http.ResponseWriter, r *http.Request, req *Request, response *IntegrationResponse, got *answer) {
	body := got.body
	contentType := got.header.Get("Content-Type")

	if templateType, ok := responseTemplate(response.Templates, r); ok {
		rendered, ok := renderTemplate(response.Templates[templateType], got.body, r, req)
		if !ok {
			writeMappingError(w, http.StatusInternalServerError, req)

			return
		}

		body, contentType = []byte(rendered), templateType
	}

	w.Header().Set("Content-Type", cmp.Or(contentType, contentTypeJSON))
	w.Header().Set("x-amzn-RequestId", uuid.New().String())

	for _, target := range slices.Sorted(maps.Keys(response.Parameters)) {
		name, ok := strings.CutPrefix(target, responseHeader)
		if !ok {
			continue
		}

		for i, value := range responseValues(response.Parameters[target], r, req, got) {
			if i == 0 {
				w.Header().Set(name, value)
			} else {
				w.Header().Add(name, value)
			}
		}
	}

	w.WriteHeader(response.StatusCode)
	// The templates of an API may return what the caller sent, with the content
	// type the API gives it, as API Gateway serves it.
	_, _ = io.Copy(w, bytes.NewReader(body))
}

// responseTemplate returns the content type of the template for the request:
// the one it accepts, else JSON, else the first.
func responseTemplate(templates map[string]string, r *http.Request) (string, bool) {
	for _, contentType := range []string{mediaType(r.Header.Get("Accept")), contentTypeJSON} {
		if _, ok := templates[contentType]; ok {
			return contentType, true
		}
	}

	if len(templates) == 0 {
		return "", false
	}

	return slices.Sorted(maps.Keys(templates))[0], true
}

// responseValues returns the values of the source of a response parameter: a
// part of the answer of the backend, or what a request parameter can map too.
func responseValues(source string, r *http.Request, req *Request, got *answer) []string {
	rest, ok := strings.CutPrefix(source, "integration.response.")
	if !ok {
		return sourceValues(source, r, req)
	}

	location, name, _ := strings.Cut(rest, ".")

	switch location {
	case "header":
		return present(got.header.Get(name))
	case "multivalueheader":
		return got.header.Values(name)
	case "body":
		if name == "" {
			return present(string(got.body))
		}

		value, ok := selectJSON(got.body, name)
		if !ok {
			return nil
		}

		return present(jsonText(value))
	default:
		return nil
	}
}
