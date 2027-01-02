package lambda

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
)

// functionErrorUnhandled is what Lambda reports of a function that failed.
const functionErrorUnhandled = "Unhandled"

// maxSyncResponseSize is the largest response of a synchronous invocation.
const maxSyncResponseSize = 6*1024*1024 + 100

// errNoBackend reports a function that kumo has nothing to run for.
var errNoBackend = errors.New("lambda: function has neither a runtime handler nor an InvokeEndpoint")

// invocation is the answer of a function that was invoked and waited for.
type invocation struct {
	requestID       string
	executedVersion string
	// functionError is set when the function ran and failed.
	functionError string
	response      []byte
}

// InvokeSync invokes the function as Invoke with the invocation type
// RequestResponse does, for a service of kumo that needs the answer.
// functionError is set when the function ran and failed, and err when it did
// not run.
func (s *Service) InvokeSync(ctx context.Context, functionName string, payload []byte) (result []byte, functionError string, err error) {
	answer, err := s.invokeAndWait(ctx, functionName, payload)
	if err != nil {
		return nil, "", err
	}

	return answer.response, answer.functionError, nil
}

// invokeAndWait invokes the function that functionName names, as a name or an
// ARN, and waits for its answer. It fails if the function did not run.
func (s *Service) invokeAndWait(ctx context.Context, functionName string, payload []byte) (*invocation, error) {
	fn, err := s.storage.ResolveFunction(ctx, functionName, s.draw())
	if err != nil {
		return nil, fmt.Errorf("failed to invoke %s: %w", functionName, err)
	}

	var answer *invocation

	// A handler of the Runtime API goes before an InvokeEndpoint, as for
	// Invoke.
	switch {
	case s.broker.registered(fn.FunctionName):
		answer, err = s.syncViaRuntime(ctx, fn, payload)
	case fn.InvokeEndpoint != "":
		answer, err = s.syncViaEndpoint(ctx, fn, payload)
	default:
		err = errNoBackend
	}

	if err != nil {
		return nil, fmt.Errorf("failed to invoke %s: %w", functionName, err)
	}

	answer.executedVersion = fn.Version

	if len(answer.response) > maxSyncResponseSize {
		answer.functionError, answer.response = functionErrorUnhandled, oversizedPayload()
	}

	return answer, nil
}

func (s *Service) syncViaRuntime(ctx context.Context, fn *Function, payload []byte) (*invocation, error) {
	timeout := functionTimeout(fn)
	handed := &runtimeInvocation{payload: payload, timeout: timeout, functionARN: fn.FunctionArn}

	res, err := s.broker.handOver(ctx, fn.FunctionName, handed, runtimePickupTimeout)

	switch {
	case errors.Is(err, errRuntimeResponseTimeout):
		return &invocation{requestID: handed.id, functionError: functionErrorUnhandled, response: timedOutPayload(timeout)}, nil
	case err != nil:
		return nil, err
	}

	answer := &invocation{requestID: handed.id, response: res.payload}
	if res.errored {
		answer.functionError = functionErrorUnhandled
	}

	return answer, nil
}

func (s *Service) syncViaEndpoint(ctx context.Context, fn *Function, payload []byte) (*invocation, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fn.InvokeEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("failed to create the request to the invoke endpoint: %w", err)
	}

	setEndpointHeaders(req, newTraceHeader())

	gate := s.async.gate(fn.FunctionName)
	if !gate.acquire(ctx) {
		return nil, fmt.Errorf("invocation canceled: %w", ctx.Err())
	}

	defer gate.release()

	resp, err := s.async.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to call the invoke endpoint: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	// One byte past the limit is enough to tell that it was passed.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSyncResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the response of the invoke endpoint: %w", err)
	}

	// As for asynchronous invocations, a status of error is a function error,
	// with or without the header.
	functionError := resp.Header.Get(headerFunctionError)
	if functionError == "" && resp.StatusCode >= http.StatusBadRequest {
		functionError = functionErrorUnhandled
	}

	return &invocation{requestID: uuid.NewString(), functionError: functionError, response: body}, nil
}

// oversizedPayload is the error payload of a synchronous invocation whose
// response was too large, in the shape Lambda returns.
func oversizedPayload() []byte {
	body, _ := json.Marshal(map[string]string{
		"errorType": "Function.ResponseSizeTooLarge",
		"errorMessage": "Response payload size exceeded maximum allowed payload size (" +
			strconv.Itoa(maxSyncResponseSize) + " bytes).",
	})

	return body
}
