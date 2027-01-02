package lambda

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// functionErrorUnhandled is what Lambda reports of a function that failed.
const functionErrorUnhandled = "Unhandled"

var errNoBackend = errors.New("lambda: function has no runtime handler")

// InvokeSync invokes the function as Invoke with the invocation type
// RequestResponse does, for a service of kumo that needs the answer.
// functionError is set when the function ran and failed, and err when it did
// not run.
func (s *Service) InvokeSync(ctx context.Context, functionName string, payload []byte) (result []byte, functionError string, err error) {
	fn, err := s.storage.ResolveFunction(ctx, functionName, s.draw())
	if err != nil {
		return nil, "", fmt.Errorf("failed to invoke %s: %w", functionName, err)
	}

	// A handler of the Runtime API goes before an InvokeEndpoint, as for
	// Invoke.
	switch {
	case s.broker.registered(fn.FunctionName):
		return s.syncViaRuntime(ctx, fn, payload)
	case fn.InvokeEndpoint != "":
		return s.syncViaEndpoint(ctx, fn, payload)
	default:
		return nil, "", fmt.Errorf("failed to invoke %s: %w", functionName, errNoBackend)
	}
}

func (s *Service) syncViaRuntime(ctx context.Context, fn *Function, payload []byte) ([]byte, string, error) {
	timeout := functionTimeout(fn)
	invocation := &runtimeInvocation{payload: payload, timeout: timeout, functionARN: fn.FunctionArn}

	res, err := s.broker.handOver(ctx, fn.FunctionName, invocation, runtimePickupTimeout)

	switch {
	case errors.Is(err, errRuntimeResponseTimeout):
		return timedOutPayload(timeout), functionErrorUnhandled, nil
	case err != nil:
		return nil, "", fmt.Errorf("failed to invoke %s: %w", fn.FunctionName, err)
	case res.errored:
		return res.payload, functionErrorUnhandled, nil
	default:
		return res.payload, "", nil
	}
}

func (s *Service) syncViaEndpoint(ctx context.Context, fn *Function, payload []byte) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fn.InvokeEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, "", fmt.Errorf("failed to invoke %s: %w", fn.FunctionName, err)
	}

	setEndpointHeaders(req, newTraceHeader())

	gate := s.async.gate(fn.FunctionName)
	if !gate.acquire(ctx) {
		return nil, "", fmt.Errorf("failed to invoke %s: %w", fn.FunctionName, ctx.Err())
	}

	defer gate.release()

	resp, err := s.async.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("failed to invoke %s: %w", fn.FunctionName, err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to invoke %s: %w", fn.FunctionName, err)
	}

	return body, resp.Header.Get(headerFunctionError), nil
}
