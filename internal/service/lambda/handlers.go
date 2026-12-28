package lambda

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// headerFunctionError marks a synchronous invocation whose function failed.
const headerFunctionError = "X-Amz-Function-Error"

// headerTraceID carries the X-Ray tracing header of a caller, which Lambda
// passes on to the function.
const headerTraceID = "X-Amzn-Trace-Id"

// The request ID of a response is in headerRequestID, where Lambda puts it and
// SDKs look first. kumo's router sets headerAmzRequestID as well, so a handler
// that names the request sets both.
const (
	headerRequestID    = "X-Amzn-Requestid"
	headerAmzRequestID = "X-Amz-Request-Id"
)

const pathSegmentFunctions = "functions"

// CreateFunction handles the CreateFunction API.
func (s *Service) CreateFunction(w http.ResponseWriter, r *http.Request) {
	var req CreateFunctionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.FunctionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	if req.Role == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "Role is required", http.StatusBadRequest)

		return
	}

	fn, err := s.storage.CreateFunction(r.Context(), &req)
	if err != nil {
		var lambdaErr *FunctionError
		if errors.As(err, &lambdaErr) {
			status := http.StatusBadRequest
			if lambdaErr.Type == ErrResourceConflict {
				status = http.StatusConflict
			}

			writeFunctionError(w, lambdaErr.Type, lambdaErr.Message, status)

			return
		}

		writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)

		return
	}

	resp := functionToCreateResponse(fn)
	writeJSONResponse(w, http.StatusCreated, resp)
}

// GetFunction handles the GetFunction API.
func (s *Service) GetFunction(w http.ResponseWriter, r *http.Request) {
	functionName := extractFunctionName(r.URL.Path)
	if functionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	functionName, ok := qualifiedName(w, r, functionName)
	if !ok {
		return
	}

	fn, err := s.storage.GetFunction(r.Context(), functionName)
	if err != nil {
		var lambdaErr *FunctionError
		if errors.As(err, &lambdaErr) {
			status := http.StatusBadRequest
			if lambdaErr.Type == ErrResourceNotFound {
				status = http.StatusNotFound
			}

			writeFunctionError(w, lambdaErr.Type, lambdaErr.Message, status)

			return
		}

		writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)

		return
	}

	resp := &GetFunctionResponse{
		Configuration: functionToConfiguration(fn),
		Code: &FunctionCodeLocation{
			RepositoryType: "S3",
			Location:       s.codeLocation(fn),
		},
		Tags: fn.Tags,
	}

	writeJSONResponse(w, http.StatusOK, resp)
}

// codeLocation returns the URL that serves the deployment package of the
// version of a function that fn holds.
func (s *Service) codeLocation(fn *Function) string {
	return s.BaseURL() + "/kumo/lambda/functions/" + url.PathEscape(fn.FunctionName) +
		"/versions/" + url.PathEscape(fn.Version) + "/code"
}

// DownloadFunctionCode serves the deployment package GetFunction gives as
// Code.Location. It is kumo's own endpoint and takes unsigned requests, like
// the presigned URL it stands for.
//
// Only a package uploaded with the request is kept, so there is nothing to
// serve for code from S3 or a container image.
func (s *Service) DownloadFunctionCode(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("functionName") + ":" + r.PathValue("version")

	fn, err := s.storage.GetFunction(r.Context(), name)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	if fn.Code == nil || len(fn.Code.ZipFile) == 0 {
		writeFunctionError(w, ErrResourceNotFound, "kumo holds no deployment package for "+name, http.StatusNotFound)

		return
	}

	// As S3 does for a presigned URL, ServeContent answers range requests.
	w.Header().Set("Content-Type", "application/zip")
	http.ServeContent(w, r, "", fn.LastModified, bytes.NewReader(fn.Code.ZipFile))
}

// GetFunctionConfiguration handles GET /functions/{name}/configuration.
// Returns only the configuration portion of GetFunction.
func (s *Service) GetFunctionConfiguration(w http.ResponseWriter, r *http.Request) {
	functionName := extractFunctionName(r.URL.Path)
	if functionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	functionName, ok := qualifiedName(w, r, functionName)
	if !ok {
		return
	}

	fn, err := s.storage.GetFunction(r.Context(), functionName)
	if err != nil {
		handleGetFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, functionToConfiguration(fn))
}

// DeleteFunction handles the DeleteFunction API.
func (s *Service) DeleteFunction(w http.ResponseWriter, r *http.Request) {
	functionName := extractFunctionName(r.URL.Path)
	if functionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	if !s.removesFunction(w, r, functionName) {
		return
	}

	// FunctionName may be an ARN; what runs for the function is kept by name.
	fn, err := s.storage.GetFunction(r.Context(), functionName)
	if err != nil {
		handleGetFunctionError(w, err)

		return
	}

	if err := s.storage.DeleteFunction(r.Context(), fn.FunctionName); err != nil {
		handleFunctionError(w, err)

		return
	}

	// The queued events go first, so that none of them starts another wait for
	// a handler.
	s.async.forget(fn.FunctionName)
	s.broker.forget(fn.FunctionName)

	w.WriteHeader(http.StatusNoContent)
}

// maxListItems is the documented maximum MaxItems of ListFunctions,
// ListVersionsByFunction, ListAliases and ListEventSourceMappings.
const maxListItems = 10000

// parseListMaxItems returns the MaxItems query value, or 0, which selects the
// largest page, when there is none. A value that is not a number from 1 to
// highest is refused and reported as false.
func parseListMaxItems(w http.ResponseWriter, r *http.Request, highest int) (int, bool) {
	value := r.URL.Query().Get("MaxItems")
	if value == "" {
		return 0, true
	}

	maxItems, err := strconv.Atoi(value)

	bound := "greater than or equal to 1"

	switch {
	case err != nil || maxItems < 1:
	case maxItems > highest:
		bound = fmt.Sprintf("less than or equal to %d", highest)
	default:
		return maxItems, true
	}

	writeFunctionError(w, ErrInvalidParameterValue, fmt.Sprintf(
		"1 validation error detected: Value '%s' at 'maxItems' failed to satisfy constraint: "+
			"Member must have value %s", value, bound), http.StatusBadRequest)

	return 0, false
}

// ListFunctions handles the ListFunctions API.
func (s *Service) ListFunctions(w http.ResponseWriter, r *http.Request) {
	marker := r.URL.Query().Get("Marker")

	maxItems, ok := parseListMaxItems(w, r, maxListItems)
	if !ok {
		return
	}

	list := s.storage.ListFunctions

	switch version := r.URL.Query().Get("FunctionVersion"); version {
	case "":
	case "ALL":
		list = s.storage.ListFunctionVersions
	default:
		writeFunctionError(w, ErrInvalidParameterValue, fmt.Sprintf(
			"1 validation error detected: Value '%s' at 'functionVersion' failed to satisfy constraint: "+
				"Member must satisfy enum value set: [ALL]", version), http.StatusBadRequest)

		return
	}

	functions, nextMarker, err := list(r.Context(), marker, maxItems)
	if err != nil {
		writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)

		return
	}

	configs := make([]*FunctionConfiguration, 0, len(functions))
	for _, fn := range functions {
		configs = append(configs, functionToConfiguration(fn))
	}

	resp := &ListFunctionsResponse{
		Functions:  configs,
		NextMarker: nextMarker,
	}

	writeJSONResponse(w, http.StatusOK, resp)
}

// UpdateFunctionCode handles the UpdateFunctionCode API.
func (s *Service) UpdateFunctionCode(w http.ResponseWriter, r *http.Request) {
	functionName := extractFunctionNameFromCodePath(r.URL.Path)
	if functionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	var req UpdateFunctionCodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	fn, err := s.storage.UpdateFunctionCode(r.Context(), functionName, &req)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	resp := functionToCreateResponse(fn)
	writeJSONResponse(w, http.StatusOK, resp)
}

// UpdateFunctionConfiguration handles the UpdateFunctionConfiguration API.
func (s *Service) UpdateFunctionConfiguration(w http.ResponseWriter, r *http.Request) {
	functionName := extractFunctionNameFromConfigPath(r.URL.Path)
	if functionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	var req UpdateFunctionConfigurationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	fn, err := s.storage.UpdateFunctionConfiguration(r.Context(), functionName, &req)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	resp := functionToCreateResponse(fn)
	writeJSONResponse(w, http.StatusOK, resp)
}

// The values of X-Amz-Invocation-Type.
const (
	invocationRequestResponse = "RequestResponse"
	invocationEvent           = "Event"
	invocationDryRun          = "DryRun"
)

// invocationTypeOf returns the X-Amz-Invocation-Type of r, RequestResponse if
// it has none. It answers the request itself if the type is unknown.
func invocationTypeOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	invocationType := cmp.Or(r.Header.Get("X-Amz-Invocation-Type"), invocationRequestResponse)

	switch invocationType {
	case invocationRequestResponse, invocationEvent, invocationDryRun:
		return invocationType, true
	}

	writeFunctionError(w, ErrInvalidParameterValue, fmt.Sprintf(
		"1 validation error detected: Value '%s' at 'invocationType' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [Event, RequestResponse, DryRun]", invocationType), http.StatusBadRequest)

	return "", false
}

// Invoke handles the Invoke API.
func (s *Service) Invoke(w http.ResponseWriter, r *http.Request) {
	functionName := extractFunctionNameFromInvokePath(r.URL.Path)
	if functionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	invocationType, ok := invocationTypeOf(w, r)
	if !ok || !checkLogType(w, r) {
		return
	}

	// The body comes first: the function may be deleted or recreated while it
	// is still arriving.
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Failed to read request body", http.StatusBadRequest)

		return
	}

	functionName, ok = qualifiedName(w, r, functionName)
	if !ok {
		return
	}

	fn, err := s.storage.ResolveFunction(r.Context(), functionName, s.draw())
	if err != nil {
		handleGetFunctionError(w, err)

		return
	}

	// DryRun validates access without executing the function.
	if invocationType == invocationDryRun {
		writeInvokeHeaders(w, fn.Version, uuid.New().String())
		w.WriteHeader(http.StatusNoContent)

		return
	}

	if invocationType == invocationEvent {
		requestID := uuid.New().String()
		if errors.Is(s.enqueueAsync(fn, payload, requestID, r.Header.Get(headerTraceID)), ErrAsyncQueueFull) {
			writeFunctionError(w, ErrTooManyRequests, MessageRateExceeded, http.StatusTooManyRequests)

			return
		}

		writeInvokeAccepted(w, fn.Version, requestID)

		return
	}

	// Resolution order: a handler polling the Runtime API wins, then a
	// configured InvokeEndpoint, otherwise there is nothing to execute. Both
	// belong to the function and serve all of its versions.
	switch {
	case s.broker.registered(fn.FunctionName):
		s.invokeViaRuntime(w, r, fn, payload)
	case fn.InvokeEndpoint != "":
		s.invokeSync(r.Context(), w, fn, payload, r.Header.Get(headerTraceID), r.Header.Get(headerLogType) == logTypeTail,
			s.async.gate(fn.FunctionName))
	default:
		s.invokeNoBackend(w, fn.FunctionName)
	}
}

// InvokeAsync queues an asynchronous invocation of the function, version or
// alias functionName names, as Invoke with the invocation type Event does. The
// other services of kumo invoke functions through it, without the server's
// listener. It returns ErrAsyncQueueFull if the function has no room for
// another event.
func (s *Service) InvokeAsync(ctx context.Context, functionName string, payload []byte) error {
	fn, err := s.storage.ResolveFunction(ctx, functionName, s.draw())
	if err != nil {
		return fmt.Errorf("failed to invoke %s: %w", functionName, err)
	}

	if err := s.enqueueAsync(fn, payload, uuid.New().String(), ""); err != nil {
		return fmt.Errorf("failed to invoke %s: %w", functionName, err)
	}

	return nil
}

// enqueueAsync queues payload for fn, so that accepting an event means "to be
// delivered": failed deliveries are retried. A function with neither a Runtime
// API handler nor an InvokeEndpoint has nothing to run, and the event is
// dropped.
//
// An InvokeEndpoint is delivered to under the same per-function gate
// (asyncDispatcher.gate) as synchronous calls, so that a single-concurrency
// endpoint, such as the Lambda RIE, never sees two overlapping requests (issue
// #859).
//
// Every attempt to deliver the event has requestID and traceHeader, the
// X-Amzn-Trace-Id of the caller, which may be empty.
//
// It returns the error of the dispatcher if it does not take the event.
func (s *Service) enqueueAsync(fn *Function, payload []byte, requestID, traceHeader string) error {
	name := fn.FunctionName

	// The ARN of a resolved function ends in what the caller named, whose
	// settings apply. A function without any has the defaults.
	var settings FunctionEventInvokeSettings
	if config, err := s.storage.GetFunctionEventInvokeConfig(context.Background(), fn.FunctionArn); err == nil {
		settings = config.FunctionEventInvokeSettings
	}

	switch {
	case s.broker.registered(name):
		return s.async.enqueue(name, &runtimeDeliverer{
			broker: s.broker,
			fn:     name,
			// The ARN of a resolved function ends in what the caller named.
			functionARN: fn.FunctionArn,
			requestID:   requestID,
			traceHeader: cmp.Or(traceHeader, newTraceHeader()),
			timeout:     functionTimeout(fn),
		}, payload, withSettings(settings)).err()
	case fn.InvokeEndpoint != "":
		return s.async.enqueue(name, &endpointDeliverer{
			client:      s.async.client,
			endpoint:    fn.InvokeEndpoint,
			traceHeader: traceHeader,
			gate:        s.async.gate(name),
		}, payload, withSettings(settings)).err()
	}

	return nil
}

// invokeViaRuntime invokes target on a handler connected through the Runtime
// API.
func (s *Service) invokeViaRuntime(w http.ResponseWriter, r *http.Request, target *Function, payload []byte) {
	// FunctionName may be an ARN; handlers poll the Runtime API under the
	// function's name, so route by the name the lookup resolved to.
	fn, timeout := target.FunctionName, functionTimeout(target)

	// Lambda passes the client context of synchronous invocations only.
	clientContext, ok := decodeClientContext(r.Header.Get("X-Amz-Client-Context"))
	if !ok {
		writeFunctionError(w, ErrInvalidRequestContent,
			"Client context must be a valid Base64-encoded JSON object.", http.StatusBadRequest)

		return
	}

	inv := &runtimeInvocation{
		// The ARN of a resolved target ends in what the caller named.
		payload: payload, timeout: timeout, functionARN: target.FunctionArn,
		clientContext: clientContext, traceHeader: r.Header.Get(headerTraceID),
	}

	logTail := r.Header.Get(headerLogType) == logTypeTail

	res, err := s.broker.handOver(r.Context(), fn, inv, runtimePickupTimeout)
	if errors.Is(err, errRuntimeResponseTimeout) {
		// As on AWS, a function timeout is a function error, not a service
		// failure.
		writeInvokeHeaders(w, target.Version, inv.id)

		if logTail {
			setLogTail(w, target, inv.id, timeout)
		}

		w.Header().Set(headerFunctionError, "Unhandled")
		w.WriteHeader(http.StatusOK)
		writeInvokePayload(w, timedOutPayload(timeout))

		return
	}

	if err != nil {
		writeFunctionError(w, ErrServiceException, "runtime invocation failed: "+err.Error(), http.StatusBadGateway)

		return
	}

	writeInvokeHeaders(w, target.Version, inv.id)

	if logTail {
		setLogTail(w, target, inv.id, res.duration)
	}

	if res.errored {
		w.Header().Set(headerFunctionError, "Unhandled")
	}

	w.WriteHeader(http.StatusOK)
	writeInvokePayload(w, res.payload)
}

// invokeNoBackend fails a RequestResponse invocation of a function with neither
// a Runtime API handler nor an InvokeEndpoint: there is nothing to execute, and
// kumo does not fabricate an echo response.
func (s *Service) invokeNoBackend(w http.ResponseWriter, fn string) {
	writeFunctionError(w, ErrServiceException,
		"function "+fn+" has no runtime handler; run it with AWS_LAMBDA_RUNTIME_API=<kumo>/_runtime/"+fn+" or set InvokeEndpoint",
		http.StatusBadGateway)
}

// timedOutPayload is the error payload of a synchronous invocation whose
// function ran past its timeout, in the shape Lambda returns.
func timedOutPayload(timeout time.Duration) []byte {
	body, _ := json.Marshal(map[string]string{
		"errorType":    "Sandbox.Timedout",
		"errorMessage": fmt.Sprintf("Task timed out after %.2f seconds", timeout.Seconds()),
	})

	return body
}

// writeInvokeAccepted writes the 202 response for an async invocation.
func writeInvokeAccepted(w http.ResponseWriter, executedVersion, requestID string) {
	writeInvokeHeaders(w, executedVersion, requestID)
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte("{}"))
}

// writeInvokePayload writes a sync invocation payload, defaulting to "null".
func writeInvokePayload(w http.ResponseWriter, payload []byte) {
	if len(payload) == 0 {
		_, _ = w.Write([]byte("null"))

		return
	}

	_, _ = w.Write(payload)
}

// handleGetFunctionError writes error response for GetFunction errors.
func handleGetFunctionError(w http.ResponseWriter, err error) {
	var lambdaErr *FunctionError
	if errors.As(err, &lambdaErr) {
		status := http.StatusBadRequest
		if lambdaErr.Type == ErrResourceNotFound {
			status = http.StatusNotFound
		}

		writeFunctionError(w, lambdaErr.Type, lambdaErr.Message, status)

		return
	}

	writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)
}

// writeInvokeHeaders writes common invoke response headers. requestID is the one
// the function is given, where kumo gives it one.
func writeInvokeHeaders(w http.ResponseWriter, executedVersion, requestID string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Amz-Executed-Version", executedVersion)
	w.Header().Set(headerRequestID, requestID)
	w.Header().Set(headerAmzRequestID, requestID)
}

// invokeSync invokes the function synchronously and writes the response.
// gate is held only around the HTTP call so it never overlaps with an async
// delivery attempt for the same function (issue #859). Acquiring is bounded
// by ctx, so a client that disconnects while waiting for a peer to finish
// gives up instead of leaking this goroutine.
func (s *Service) invokeSync(
	ctx context.Context, w http.ResponseWriter, target *Function, payload []byte, traceHeader string, logTail bool,
	gate invokeGate,
) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.InvokeEndpoint, bytes.NewReader(payload))
	if err != nil {
		writeFunctionError(w, ErrServiceException,
			fmt.Sprintf("Failed to create request: %v", err), http.StatusInternalServerError)

		return
	}

	setEndpointHeaders(req, traceHeader)

	if !gate.acquire(ctx) {
		writeFunctionError(w, ErrServiceException,
			fmt.Sprintf("Failed to invoke endpoint: %v", ctx.Err()), http.StatusInternalServerError)

		return
	}

	// The wait for the gate is not part of the invocation.
	started := time.Now()

	// Deferred so that a panic in the call releases the gate too.
	resp, err := func() (*http.Response, error) {
		defer gate.release()

		return s.async.client.Do(req)
	}()
	if err != nil {
		writeFunctionError(w, ErrServiceException,
			fmt.Sprintf("Failed to invoke endpoint: %v", err), http.StatusInternalServerError)

		return
	}

	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		writeFunctionError(w, ErrServiceException,
			"Failed to read response from endpoint", http.StatusInternalServerError)

		return
	}

	// The endpoint names its own request, if at all.
	requestID := uuid.New().String()
	writeInvokeHeaders(w, target.Version, requestID)

	if logTail {
		setLogTail(w, target, requestID, time.Since(started))
	}

	// An endpoint that emulates a failing function reports it the way the
	// Runtime API path does, so callers (SDK FunctionError, execute-api,
	// function URLs) see the failure instead of a plain payload.
	if functionError := resp.Header.Get(headerFunctionError); functionError != "" {
		w.Header().Set(headerFunctionError, functionError)
	}

	w.WriteHeader(http.StatusOK)
	writeInvokePayload(w, respBody)
}

// extractFunctionName extracts function name from URL paths like:
//
//   - /lambda/2015-03-31/functions/{name}              (SDK BaseEndpoint = .../lambda)
//   - /2015-03-31/functions/{name}                     (terraform-provider-aws, single endpoint)
//   - /lambda/2015-03-31/functions/{name}/code         (sub-resources accepted as well)
//
// Routes are registered for both prefixes, so the helper finds the
// "functions" segment regardless of where it appears in the path. The
// trailing /code, /configuration, /invocations sub-resources are tolerated
// — the dedicated FromXPath helpers below assert which sub-resource was
// matched.
func extractFunctionName(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, p := range parts {
		if p == pathSegmentFunctions && i+1 < len(parts) {
			return parts[i+1]
		}
	}

	return ""
}

// extractFunctionNameFromCodePath returns the function name when the path
// ends in /functions/{name}/code; "" if the shape does not match.
func extractFunctionNameFromCodePath(path string) string {
	return extractFunctionNameFromSubresource(path, "code")
}

// extractFunctionNameFromConfigPath returns the function name when the path
// ends in /functions/{name}/configuration; "" if the shape does not match.
func extractFunctionNameFromConfigPath(path string) string {
	return extractFunctionNameFromSubresource(path, "configuration")
}

// extractFunctionNameFromInvokePath returns the function name when the path
// ends in /functions/{name}/invocations; "" if the shape does not match.
func extractFunctionNameFromInvokePath(path string) string {
	return extractFunctionNameFromSubresource(path, "invocations")
}

// extractFunctionNameFromSubresource returns the function name when the
// path matches /functions/{name}/<sub>, accepting any leading prefix.
func extractFunctionNameFromSubresource(path, sub string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, p := range parts {
		if p == pathSegmentFunctions && i+2 < len(parts) && parts[i+2] == sub {
			return parts[i+1]
		}
	}

	return ""
}

// functionToCreateResponse converts a Function to CreateFunctionResponse.
func functionToCreateResponse(fn *Function) *CreateFunctionResponse {
	return &CreateFunctionResponse{
		FunctionName:     fn.FunctionName,
		FunctionArn:      fn.FunctionArn,
		Runtime:          fn.Runtime,
		Role:             fn.Role,
		Handler:          fn.Handler,
		CodeSize:         fn.CodeSize,
		Description:      fn.Description,
		Timeout:          fn.Timeout,
		MemorySize:       fn.MemorySize,
		LastModified:     fn.LastModified.UTC().Format("2006-01-02T15:04:05.000+0000"),
		CodeSha256:       fn.CodeSha256,
		Version:          fn.Version,
		State:            fn.State,
		StateReason:      fn.StateReason,
		StateReasonCode:  fn.StateReasonCode,
		LastUpdateStatus: fn.LastUpdateStatus,
		PackageType:      fn.PackageType,
		Architectures:    fn.Architectures,
		Environment:      fn.Environment,
		RevisionID:       fn.RevisionID,

		CapacityProviderConfig:   fn.CapacityProviderConfig,
		FunctionSettingsResponse: settingsResponse(fn),
	}
}

// functionToConfiguration converts a Function to FunctionConfiguration.
func functionToConfiguration(fn *Function) *FunctionConfiguration {
	return &FunctionConfiguration{
		FunctionName:     fn.FunctionName,
		FunctionArn:      fn.FunctionArn,
		Runtime:          fn.Runtime,
		Role:             fn.Role,
		Handler:          fn.Handler,
		CodeSize:         fn.CodeSize,
		Description:      fn.Description,
		Timeout:          fn.Timeout,
		MemorySize:       fn.MemorySize,
		LastModified:     fn.LastModified.UTC().Format("2006-01-02T15:04:05.000+0000"),
		CodeSha256:       fn.CodeSha256,
		Version:          fn.Version,
		State:            fn.State,
		StateReason:      fn.StateReason,
		StateReasonCode:  fn.StateReasonCode,
		LastUpdateStatus: fn.LastUpdateStatus,
		PackageType:      fn.PackageType,
		Architectures:    fn.Architectures,
		Environment:      fn.Environment,
		RevisionID:       fn.RevisionID,

		CapacityProviderConfig:   fn.CapacityProviderConfig,
		FunctionSettingsResponse: settingsResponse(fn),
	}
}

// writeJSONResponse writes a JSON response.
func writeJSONResponse(w http.ResponseWriter, status int, v any) {
	service.WriteJSONResponseWithStatus(w, service.ContentTypeJSON, status, v)
}

// writeFunctionError writes a Lambda error response.
func writeFunctionError(w http.ResponseWriter, errType, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Amzn-Requestid", uuid.New().String())
	w.Header().Set("X-Amzn-Errortype", errType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"Type":    errType,
		"Message": message,
	})
}

// CreateEventSourceMapping handles the CreateEventSourceMapping API.
func (s *Service) CreateEventSourceMapping(w http.ResponseWriter, r *http.Request) {
	var req CreateEventSourceMappingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.FunctionName == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	// A self-managed Apache Kafka cluster has no ARN.
	if req.EventSourceArn == "" && req.SelfManagedEventSource == nil {
		writeFunctionError(w, ErrInvalidParameterValue,
			"EventSourceArn or SelfManagedEventSource is required", http.StatusBadRequest)

		return
	}

	mapping, err := s.storage.CreateEventSourceMapping(r.Context(), &req)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusCreated, mapping)
}

// GetEventSourceMapping handles the GetEventSourceMapping API.
func (s *Service) GetEventSourceMapping(w http.ResponseWriter, r *http.Request) {
	mappingUUID := extractEventSourceMappingUUID(r.URL.Path)
	if mappingUUID == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "UUID is required", http.StatusBadRequest)

		return
	}

	mapping, err := s.storage.GetEventSourceMapping(r.Context(), mappingUUID)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, mapping)
}

// DeleteEventSourceMapping handles the DeleteEventSourceMapping API.
func (s *Service) DeleteEventSourceMapping(w http.ResponseWriter, r *http.Request) {
	mappingUUID := extractEventSourceMappingUUID(r.URL.Path)
	if mappingUUID == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "UUID is required", http.StatusBadRequest)

		return
	}

	mapping, err := s.storage.GetEventSourceMapping(r.Context(), mappingUUID)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	if err := s.storage.DeleteEventSourceMapping(r.Context(), mappingUUID); err != nil {
		handleFunctionError(w, err)

		return
	}

	mapping.State = "Deleting"
	writeJSONResponse(w, http.StatusOK, mapping)
}

// ListEventSourceMappings handles the ListEventSourceMappings API.
func (s *Service) ListEventSourceMappings(w http.ResponseWriter, r *http.Request) {
	functionName := r.URL.Query().Get("FunctionName")
	eventSourceArn := r.URL.Query().Get("EventSourceArn")
	marker := r.URL.Query().Get("Marker")

	maxItems, ok := parseListMaxItems(w, r, maxListItems)
	if !ok {
		return
	}

	mappings, nextMarker, err := s.storage.ListEventSourceMappings(r.Context(), functionName, eventSourceArn, marker, maxItems)
	if err != nil {
		writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)

		return
	}

	resp := &ListEventSourceMappingsResponse{
		EventSourceMappings: mappings,
		NextMarker:          nextMarker,
	}

	writeJSONResponse(w, http.StatusOK, resp)
}

// UpdateEventSourceMapping handles the UpdateEventSourceMapping API.
func (s *Service) UpdateEventSourceMapping(w http.ResponseWriter, r *http.Request) {
	mappingUUID := extractEventSourceMappingUUID(r.URL.Path)
	if mappingUUID == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "UUID is required", http.StatusBadRequest)

		return
	}

	var req UpdateEventSourceMappingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	mapping, err := s.storage.UpdateEventSourceMapping(r.Context(), mappingUUID, &req)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, mapping)
}

// handleFunctionError handles FunctionError and writes appropriate response.
func handleFunctionError(w http.ResponseWriter, err error) {
	var lambdaErr *FunctionError
	if errors.As(err, &lambdaErr) {
		status := http.StatusBadRequest

		switch lambdaErr.Type {
		case ErrResourceNotFound:
			status = http.StatusNotFound
		case ErrResourceConflict:
			status = http.StatusConflict
		case ErrPreconditionFailed:
			status = http.StatusPreconditionFailed
		}

		writeFunctionError(w, lambdaErr.Type, lambdaErr.Message, status)

		return
	}

	writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)
}

// extractEventSourceMappingUUID extracts UUID from paths like:
//
//   - /lambda/2015-03-31/event-source-mappings/{UUID}  (SDK BaseEndpoint = .../lambda)
//   - /2015-03-31/event-source-mappings/{UUID}          (terraform-provider-aws, single endpoint)
//
// Routes are registered under both prefixes, so the helper finds the
// "event-source-mappings" segment regardless of where it appears in the path.
func extractEventSourceMappingUUID(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, p := range parts {
		if p == "event-source-mappings" && i+1 < len(parts) {
			return parts[i+1]
		}
	}

	return ""
}

// GetFunctionCodeSigningConfig reports no code-signing config for any
// function. terraform-provider-aws reads this on every refresh.
func (s *Service) GetFunctionCodeSigningConfig(w http.ResponseWriter, r *http.Request) {
	name := extractFunctionNameForListChild(r.URL.Path, "code-signing-config")
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	functionName, err := s.storage.GetFunctionCodeSigningConfig(r.Context(), name)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, getFunctionCodeSigningConfigResponse{FunctionName: functionName})
}

// GetPolicy returns the resource policy for a function. AWS returns 404
// when a function has no attached policy; terraform-provider-aws expects
// that and treats it as "no policy".
func (s *Service) GetPolicy(w http.ResponseWriter, r *http.Request) {
	name, ok := s.policyTarget(w, r)
	if !ok {
		return
	}

	policy, err := s.storage.GetPolicy(r.Context(), name)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	if policy == nil || len(policy.Statements) == 0 {
		writeFunctionError(w, "ResourceNotFoundException", "The resource you requested does not exist.", http.StatusNotFound)

		return
	}

	policyJSON, err := json.Marshal(policy)
	if err != nil {
		writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, http.StatusOK, getPolicyResponse{
		Policy:     string(policyJSON),
		RevisionID: policy.RevisionID,
	})
}

// AddPermission adds a permission to a Lambda function's resource policy.
func (s *Service) AddPermission(w http.ResponseWriter, r *http.Request) {
	name, ok := s.permissionTarget(w, r)
	if !ok {
		return
	}

	var req addPermissionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	// Validate required fields (first empty wins).
	for _, f := range []struct{ name, value string }{
		{"StatementId", req.StatementID},
		{"Action", req.Action},
		{"Principal", req.Principal},
	} {
		if f.value == "" {
			writeFunctionError(w, ErrInvalidParameterValue, f.name+" is required", http.StatusBadRequest)

			return
		}
	}

	if req.FunctionURLAuthType != "" {
		if err := validateAuthType("FunctionUrlAuthType", req.FunctionURLAuthType); err != nil {
			writeFunctionError(w, ErrInvalidParameterValue, err.Error(), http.StatusBadRequest)

			return
		}
	}

	fn, err := s.storage.GetFunction(r.Context(), name)
	if err != nil {
		handleGetFunctionError(w, err)

		return
	}

	stmt := buildPermissionStatement(&req, fn.FunctionArn)

	if err := s.storage.AddPermission(r.Context(), name, stmt, req.RevisionID); err != nil {
		handleFunctionError(w, err)

		return
	}

	stmtJSON, err := json.Marshal(stmt)
	if err != nil {
		writeFunctionError(w, ErrServiceException, "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, http.StatusCreated, addPermissionResponse{
		Statement: string(stmtJSON),
	})
}

// buildPermissionStatement builds the resource-policy statement for
// AddPermission.
func buildPermissionStatement(req *addPermissionRequest, resourceArn string) *PolicyStatement {
	return &PolicyStatement{
		Sid:       req.StatementID,
		Effect:    "Allow",
		Principal: policyPrincipal(req.Principal),
		Action:    req.Action,
		Resource:  resourceArn,
		Condition: permissionCondition(req),
	}
}

// accountIDPattern is the form of a principal that names an account.
var accountIDPattern = regexp.MustCompile(`^\d{12}$`)

// policyPrincipal returns the Principal element for the principal of a request:
// "*" as it is, an account ID as that account's root ARN, another ARN under
// "AWS" and anything else as a service.
func policyPrincipal(principal string) any {
	switch {
	case principal == "*":
		return principal
	case accountIDPattern.MatchString(principal):
		return map[string]string{"AWS": "arn:aws:iam::" + principal + ":root"}
	case strings.HasPrefix(principal, "arn:"):
		return map[string]string{"AWS": principal}
	default:
		return map[string]string{"Service": principal}
	}
}

// permissionCondition returns the conditions that narrow a grant, under the
// operators and keys aws_lambda_permission reads back.
func permissionCondition(req *addPermissionRequest) map[string]any {
	condition := make(map[string]any)

	if req.SourceArn != "" {
		condition["ArnLike"] = map[string]string{"AWS:SourceArn": req.SourceArn}
	}

	equals := map[string]string{
		"AWS:SourceAccount":          req.SourceAccount,
		"aws:PrincipalOrgID":         req.PrincipalOrgID,
		"lambda:EventSourceToken":    req.EventSourceToken,
		"lambda:FunctionUrlAuthType": req.FunctionURLAuthType,
	}
	maps.DeleteFunc(equals, func(_, value string) bool { return value == "" })

	if len(equals) > 0 {
		condition["StringEquals"] = equals
	}

	if req.InvokedViaFunctionURL != nil {
		condition["Bool"] = map[string]string{
			"lambda:InvokedViaFunctionUrl": strconv.FormatBool(*req.InvokedViaFunctionURL),
		}
	}

	return condition
}

// RemovePermission removes a permission from a Lambda function's resource policy.
func (s *Service) RemovePermission(w http.ResponseWriter, r *http.Request) {
	name, statementID := extractFunctionNameAndStatementID(r.URL.Path)
	if name == "" || statementID == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName and StatementId are required", http.StatusBadRequest)

		return
	}

	name, ok := qualifiedName(w, r, name)
	if !ok {
		return
	}

	revisionID := r.URL.Query().Get("RevisionId")
	if err := s.storage.RemovePermission(r.Context(), name, statementID, revisionID); err != nil {
		handleFunctionError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListTags returns the tags for a Lambda function identified by its ARN.
// The AWS API path is GET /2017-03-31/tags/{ARN}.
func (s *Service) ListTags(w http.ResponseWriter, r *http.Request) {
	arn := extractARNFromTagsPath(r.URL.Path)
	if arn == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "Resource ARN is required", http.StatusBadRequest)

		return
	}

	tags, err := s.storage.ListTags(r.Context(), arn)
	if err != nil {
		handleGetFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, listTagsResponse{Tags: tags})
}

// TagResource adds or overwrites tags on a Lambda function identified by its ARN.
// The AWS API path is POST /2017-03-31/tags/{ARN}.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	arn := extractARNFromTagsPath(r.URL.Path)
	if arn == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "Resource ARN is required", http.StatusBadRequest)

		return
	}

	var req tagResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := s.storage.TagResource(r.Context(), arn, req.Tags); err != nil {
		handleFunctionError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UntagResource removes tags from a Lambda function identified by its ARN.
// The AWS API path is DELETE /2017-03-31/tags/{ARN}?tagKeys=key1&tagKeys=key2.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	arn := extractARNFromTagsPath(r.URL.Path)
	if arn == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "Resource ARN is required", http.StatusBadRequest)

		return
	}

	tagKeys := r.URL.Query()["tagKeys"]
	if len(tagKeys) == 0 {
		writeFunctionError(w, ErrInvalidParameterValue, "tagKeys is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.UntagResource(r.Context(), arn, tagKeys); err != nil {
		handleFunctionError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// extractFunctionNameForListChild returns the function name from a path
// like /.../functions/{name}/<child>. Empty if the shape does not match.
func extractFunctionNameForListChild(path, child string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, p := range parts {
		if p == pathSegmentFunctions && i+2 < len(parts) && parts[i+2] == child {
			return parts[i+1]
		}
	}

	return ""
}

// extractFunctionNameAndStatementID extracts function name and statement ID
// from paths like /.../functions/{name}/policy/{statementId}.
func extractFunctionNameAndStatementID(path string) (string, string) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, p := range parts {
		if p == pathSegmentFunctions && i+3 < len(parts) && parts[i+2] == "policy" {
			return parts[i+1], parts[i+3]
		}
	}

	return "", ""
}

// extractARNFromTagsPath extracts the ARN from a path like
// /lambda/2017-03-31/tags/{arn} or /2017-03-31/tags/{arn}.
// The ARN is URL-encoded in the path and contains colons.
func extractARNFromTagsPath(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, p := range parts {
		if p == "tags" && i+1 < len(parts) {
			// The ARN may span multiple segments if it contains slashes,
			// but Lambda ARNs use colons. Join remaining parts.
			raw := strings.Join(parts[i+1:], "/")

			decoded, err := url.PathUnescape(raw)
			if err != nil {
				return raw
			}

			return decoded
		}
	}

	return ""
}

// policyID returns a deterministic policy ID for a function.
func policyID(functionName string) string {
	return fmt.Sprintf("%s-policy", functionName)
}
