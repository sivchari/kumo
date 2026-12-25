package cloudfront

import (
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sivchari/kumo/internal/service"
)

// maxFunctionCodeBytes is CloudFront's quota for the size of a function,
// 10 KB, which cannot be raised; larger code is rejected with
// FunctionSizeLimitExceeded. The API model alone would allow a FunctionBlob
// of 40960 bytes. maxFunctionCommentLength is in characters, and a longer
// comment is an InvalidArgument, like an EventObject of TestFunction over
// maxFunctionEventObjectBytes (FunctionEventObject in the API model).
// maxRequestBodyBytes caps the raw HTTP body before XML decode, defending
// against multi-GB streams.
const (
	maxFunctionCodeBytes        = 10 * 1024
	maxFunctionCommentLength    = 128
	maxFunctionEventObjectBytes = 40960
	maxRequestBodyBytes         = 1 * 1024 * 1024
)

// functionNamePattern matches the AWS-published format for function
// names: 1-64 alphanumeric or hyphen / underscore characters. Anything
// outside this set could escape into ARNs, Location headers, or storage
// map keys and should be rejected at the boundary.
var functionNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// registerFunctionRoutes registers the CloudFront Functions operations.
// CreateFunction / ListFunctions share the /function path with
// method-based dispatch; the rest are keyed by Name with optional
// /describe / /publish / /test suffixes.
func (s *Service) registerFunctionRoutes(r service.Router) {
	r.Handle("POST", "/2020-05-31/function", s.CreateFunction)
	r.Handle("GET", "/2020-05-31/function", s.ListFunctions)
	r.Handle("GET", "/2020-05-31/function/{Name}", s.GetFunction)
	r.Handle("GET", "/2020-05-31/function/{Name}/describe", s.DescribeFunction)
	r.Handle("PUT", "/2020-05-31/function/{Name}", s.UpdateFunction)
	r.Handle("POST", "/2020-05-31/function/{Name}/publish", s.PublishFunction)
	r.Handle("POST", "/2020-05-31/function/{Name}/test", s.TestFunction)
	r.Handle("DELETE", "/2020-05-31/function/{Name}", s.DeleteFunction)
}

// CreateFunction handles POST /2020-05-31/function. Body is XML wrapping
// Name + FunctionConfig + base64(FunctionCode) + optional Tags.
func (s *Service) CreateFunction(w http.ResponseWriter, r *http.Request) {
	var req xmlCreateFunctionRequest
	if !readFunctionRequest(w, r, &req) {
		return
	}

	if err := validateFunctionName(req.Name); err != nil {
		handleFunctionError(w, err)

		return
	}

	src, err := functionSourceFromXML(req.FunctionConfig, req.FunctionCode)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	var tags map[string]string
	if req.Tags != nil {
		tags = tagsFromXML(*req.Tags)
	}

	fn, err := s.storage.CreateFunction(r.Context(), req.Name, src, tags)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	w.Header().Set("ETag", fn.Stages[FunctionStageDevelopment].ETag)
	w.Header().Set("Location", "/2020-05-31/function/"+fn.Name)
	writeXMLResponse(w, http.StatusCreated, functionSummaryResponse(fn, FunctionStageDevelopment))
}

// GetFunction handles GET /2020-05-31/function/{Name}. The function code
// is streamed back as the body (Content-Type: application/octet-stream)
// and the stage's ETag rides on the response headers.
func (s *Service) GetFunction(w http.ResponseWriter, r *http.Request) {
	fn, stage, ok := s.describeFunction(w, r)
	if !ok {
		return
	}

	version := fn.Stages[stage]

	w.Header().Set("ETag", version.ETag)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(version.Code)
}

// DescribeFunction handles GET /2020-05-31/function/{Name}/describe. It
// returns just the metadata, not the code.
func (s *Service) DescribeFunction(w http.ResponseWriter, r *http.Request) {
	fn, stage, ok := s.describeFunction(w, r)
	if !ok {
		return
	}

	w.Header().Set("ETag", fn.Stages[stage].ETag)
	writeXMLResponse(w, http.StatusOK, functionSummaryResponse(fn, stage))
}

// ListFunctions handles GET /2020-05-31/function. Stage is a filter here:
// unlike in the other operations, leaving it out does not mean DEVELOPMENT.
func (s *Service) ListFunctions(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	stage := query.Get("Stage")
	if stage != "" {
		if _, err := functionStage(stage); err != nil {
			handleFunctionError(w, err)

			return
		}
	}

	maxItems := functionListMaxItems

	if raw := query.Get("MaxItems"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeCloudFrontError(w, errInvalidArgument, "MaxItems must be a positive integer.", http.StatusBadRequest)

			return
		}

		maxItems = n
	}

	fns, nextMarker, err := s.storage.ListFunctions(r.Context(), stage, query.Get("Marker"), maxItems)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	items := make([]xmlFunctionSummary, 0, len(fns))
	for _, fn := range fns {
		items = append(items, functionSummaryXML(fn.Function, fn.Stage))
	}

	writeXMLResponse(w, http.StatusOK, xmlListFunctionsResult{
		Xmlns:      cloudfrontXmlns,
		NextMarker: nextMarker,
		MaxItems:   maxItems,
		Quantity:   len(items),
		Items:      items,
	})
}

// UpdateFunction handles PUT /2020-05-31/function/{Name}. Requires
// If-Match.
func (s *Service) UpdateFunction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("Name")

	if err := validateFunctionName(name); err != nil {
		handleFunctionError(w, err)

		return
	}

	var req xmlUpdateFunctionRequest
	if !readFunctionRequest(w, r, &req) {
		return
	}

	src, err := functionSourceFromXML(req.FunctionConfig, req.FunctionCode)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	fn, err := s.storage.UpdateFunction(r.Context(), name, src, r.Header.Get("If-Match"))
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	// The API model names UpdateFunction's ETag response header "ETtag",
	// and the AWS SDKs read it from there; ETag is sent as well for
	// clients that follow the other Function operations.
	etag := fn.Stages[FunctionStageDevelopment].ETag
	w.Header().Set("ETag", etag)
	w.Header()["ETtag"] = []string{etag}
	writeXMLResponse(w, http.StatusOK, functionSummaryResponse(fn, FunctionStageDevelopment))
}

// PublishFunction handles POST /2020-05-31/function/{Name}/publish.
// Requires If-Match.
func (s *Service) PublishFunction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("Name")

	if err := validateFunctionName(name); err != nil {
		handleFunctionError(w, err)

		return
	}

	fn, err := s.storage.PublishFunction(r.Context(), name, r.Header.Get("If-Match"))
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeXMLResponse(w, http.StatusOK, functionSummaryResponse(fn, FunctionStageLive))
}

// DeleteFunction handles DELETE /2020-05-31/function/{Name}. Requires
// If-Match.
func (s *Service) DeleteFunction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("Name")

	if err := validateFunctionName(name); err != nil {
		handleFunctionError(w, err)

		return
	}

	if err := s.storage.DeleteFunction(r.Context(), name, r.Header.Get("If-Match")); err != nil {
		handleFunctionError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// TestFunction handles POST /2020-05-31/function/{Name}/test. Runs the
// code of the requested stage against a base64-encoded JSON event and
// returns the captured output. If-Match must carry that stage's ETag: as in
// the other operations, a missing one is InvalidIfMatchVersion and a stale
// one PreconditionFailed. The API reference documents the latter for
// TestFunction, although the API model does not list it.
func (s *Service) TestFunction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("Name")

	if err := validateFunctionName(name); err != nil {
		handleFunctionError(w, err)

		return
	}

	var req xmlTestFunctionRequest
	if !readFunctionRequest(w, r, &req) {
		return
	}

	stage, err := functionStage(req.Stage)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	fn, err := s.functionToTest(r, name, stage)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	eventJSON, err := decodeEventObject(req.EventObject)
	if err != nil {
		handleFunctionError(w, invalidArgument(err.Error()))

		return
	}

	result := runFunction(r.Context(), fn.Stages[stage].Code, eventJSON)
	if result.Error == "" {
		result.Output, err = functionOutput(eventJSON, result.Output)
		if err != nil {
			result.Error = err.Error()
		}
	}

	writeXMLResponse(w, http.StatusOK, xmlTestResult{
		Xmlns:                 cloudfrontXmlns,
		FunctionSummary:       functionSummaryXML(fn, stage),
		ComputeUtilization:    "0",
		FunctionExecutionLogs: xmlFunctionLogList{Items: result.LogLines},
		FunctionErrorMessage:  result.Error,
		FunctionOutput:        result.Output,
	})
}

// functionToTest reads the function at the stage under test and checks
// If-Match against that stage's ETag.
func (s *Service) functionToTest(r *http.Request, name, stage string) (*Function, error) {
	ifMatch := r.Header.Get("If-Match")
	if err := requireIfMatch(ifMatch); err != nil {
		return nil, err
	}

	fn, err := s.storage.DescribeFunction(r.Context(), name, stage)
	if err != nil {
		return nil, fmt.Errorf("describe function: %w", err)
	}

	if err := checkIfMatch(fn.Stages[stage].ETag, ifMatch); err != nil {
		return nil, err
	}

	return fn, nil
}

// describeFunction reads the function named in the path at the stage the
// Stage query parameter names; on failure the error response has been
// written.
func (s *Service) describeFunction(w http.ResponseWriter, r *http.Request) (*Function, string, bool) {
	name := r.PathValue("Name")

	if err := validateFunctionName(name); err != nil {
		handleFunctionError(w, err)

		return nil, "", false
	}

	stage, err := functionStage(r.URL.Query().Get("Stage"))
	if err != nil {
		handleFunctionError(w, err)

		return nil, "", false
	}

	fn, err := s.storage.DescribeFunction(r.Context(), name, stage)
	if err != nil {
		handleFunctionError(w, err)

		return nil, "", false
	}

	return fn, stage, true
}

func functionSummaryResponse(fn *Function, stage string) xmlFunctionSummary {
	summary := functionSummaryXML(fn, stage)
	summary.Xmlns = cloudfrontXmlns

	return summary
}

// functionSummaryXML translates a Function at one stage into the wire
// shape AWS returns from every Function endpoint.
func functionSummaryXML(fn *Function, stage string) xmlFunctionSummary {
	version := fn.Stages[stage]

	return xmlFunctionSummary{
		Name:   fn.Name,
		Status: fn.Status,
		FunctionConfig: xmlFunctionConfig{
			Comment: version.Comment,
			Runtime: version.Runtime,
		},
		FunctionMetadata: xmlFunctionMetadata{
			FunctionARN:      fn.ARN,
			Stage:            stage,
			CreatedTime:      fn.CreatedTime.UTC().Format("2006-01-02T15:04:05.000Z"),
			LastModifiedTime: version.LastModifiedTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		},
	}
}

// functionStage validates a Stage parameter; an empty one means
// DEVELOPMENT.
func functionStage(stage string) (string, error) {
	switch stage {
	case "", FunctionStageDevelopment:
		return FunctionStageDevelopment, nil
	case FunctionStageLive:
		return FunctionStageLive, nil
	default:
		return "", invalidArgument(fmt.Sprintf("Stage must be %s or %s.", FunctionStageDevelopment, FunctionStageLive))
	}
}

func functionSourceFromXML(cfg *xmlFunctionConfigInput, encodedCode string) (*FunctionSource, error) {
	switch {
	case cfg == nil:
		return nil, invalidArgument("FunctionConfig is required.")
	case cfg.Comment == nil:
		return nil, invalidArgument("FunctionConfig.Comment is required.")
	case cfg.Runtime == nil:
		return nil, invalidArgument("FunctionConfig.Runtime is required.")
	case utf8.RuneCountInString(*cfg.Comment) > maxFunctionCommentLength:
		return nil, invalidArgument(fmt.Sprintf("FunctionConfig.Comment is longer than %d characters.", maxFunctionCommentLength))
	case len(cfg.KeyValueStoreARNs) > 0:
		return nil, invalidArgument("FunctionConfig.KeyValueStoreAssociations is not supported by kumo.")
	}

	code, err := decodeFunctionCode(encodedCode)
	if err != nil {
		return nil, err
	}

	return &FunctionSource{Runtime: *cfg.Runtime, Comment: *cfg.Comment, Code: code}, nil
}

// decodeFunctionCode handles the base64 wrapping AWS uses for
// FunctionCode. Empty payloads are rejected, and so is code larger than
// maxFunctionCodeBytes, which also keeps oversized sources away from the
// QuickJS (wazero) parser when TestFunction runs them.
func decodeFunctionCode(encoded string) ([]byte, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, invalidArgument("FunctionCode is required.")
	}

	out, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, invalidArgument(fmt.Sprintf("FunctionCode is not valid base64: %v", err))
	}

	if len(out) > maxFunctionCodeBytes {
		return nil, &Error{Code: errFunctionSizeLimitExceeded, Message: fmt.Sprintf("The function code is larger than %d bytes.", maxFunctionCodeBytes)}
	}

	return out, nil
}

// validateFunctionName enforces the AWS-published shape (1-64
// alphanumeric / hyphen / underscore). Anything outside that set could
// land in headers, ARNs, or storage map keys with surprising effects.
func validateFunctionName(name string) error {
	if !functionNamePattern.MatchString(name) {
		return invalidArgument("Name must match [a-zA-Z0-9-_]{1,64}.")
	}

	return nil
}

// readFunctionRequest decodes at most maxRequestBodyBytes of XML from
// r.Body into v; on failure the error response has been written. Without
// the cap, a multi-GB request body would be buffered in memory before XML
// decode rejects it.
func readFunctionRequest(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil {
		writeCloudFrontError(w, errMissingBody, "Request body is missing", http.StatusBadRequest)

		return false
	}

	if len(body) > maxRequestBodyBytes {
		writeCloudFrontError(w, errInvalidArgument, fmt.Sprintf("The request body is larger than %d bytes.", maxRequestBodyBytes), http.StatusBadRequest)

		return false
	}

	if err := xml.Unmarshal(body, v); err != nil {
		writeCloudFrontError(w, errInvalidArgument, "Invalid request body", http.StatusBadRequest)

		return false
	}

	return true
}

// decodeEventObject normalises TestFunction's EventObject field, which
// the API model requires. It is base64-encoded JSON of at most
// maxFunctionEventObjectBytes; an empty value is treated as a null event.
func decodeEventObject(encoded *string) (string, error) {
	if encoded == nil {
		return "", errors.New("EventObject is required")
	}

	trimmed := strings.TrimSpace(*encoded)
	if trimmed == "" {
		return "", nil
	}

	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return "", fmt.Errorf("EventObject is not valid base64: %w", err)
	}

	if len(raw) > maxFunctionEventObjectBytes {
		return "", fmt.Errorf("EventObject is larger than %d bytes", maxFunctionEventObjectBytes)
	}

	return string(raw), nil
}

var errFunctionReturn = errors.New("the handler must return a request or a response object")

// functionOutput wraps what the handler returned, as JSON, the way
// CloudFront reports it in FunctionOutput: {"request": ...} or
// {"response": ...}. A viewer-response function returns a response; a
// viewer-request function returns either, and only a response has a
// statusCode. A handler that returned nothing has no output.
func functionOutput(eventJSON, returned string) (string, error) {
	if returned == "" {
		return "", nil
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(returned), &object); err != nil || object == nil {
		return "", errFunctionReturn
	}

	var event struct {
		Context struct {
			EventType string `json:"eventType"`
		} `json:"context"`
	}

	// An event of another shape names no event type.
	_ = json.Unmarshal([]byte(eventJSON), &event)

	kind := "request"
	if _, ok := object["statusCode"]; ok || event.Context.EventType == eventTypeViewerResponse {
		kind = "response"
	}

	return `{"` + kind + `":` + returned + `}`, nil
}

// handleFunctionError maps CloudFront Functions errors to the statuses the
// API reference documents: 404 for a missing function, 409 for a duplicate
// name or a function still in use, 412 for a stale ETag, 413 for oversized
// code and 400 for a missing If-Match header or an invalid argument.
func handleFunctionError(w http.ResponseWriter, err error) {
	var cfErr *Error
	if !errors.As(err, &cfErr) {
		writeCloudFrontError(w, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	status := http.StatusBadRequest

	switch cfErr.Code {
	case errNoSuchFunctionExists:
		status = http.StatusNotFound
	case errFunctionAlreadyExists, errFunctionInUse:
		status = http.StatusConflict
	case errPreconditionFailed:
		status = http.StatusPreconditionFailed
	case errFunctionSizeLimitExceeded:
		status = http.StatusRequestEntityTooLarge
	}

	writeCloudFrontError(w, cfErr.Code, cfErr.Message, status)
}
