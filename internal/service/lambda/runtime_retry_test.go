package lambda

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	runtimeRequestIDHeader    = "Lambda-Runtime-Aws-Request-Id"
	runtimeInvocationIDHeader = "Lambda-Runtime-Invocation-Id"
	runtimeTraceHeader        = "Lambda-Runtime-Trace-Id"

	callerTrace = "Root=1-5bef4de7-ad49b0e87f6ef6c87fc2e700;Parent=9a9197af755a6419;Sampled=1"
)

// answerRuntime posts a result of the invocation as a handler does, naming
// attemptID unless it is empty.
func answerRuntime(t *testing.T, svc *Service, kind, requestID, attemptID string) int {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/_runtime/"+testFunctionName+"/2018-06-01/runtime/invocation/"+requestID+"/"+kind,
		strings.NewReader(`{}`))
	if attemptID != "" {
		req.Header.Set(runtimeInvocationIDHeader, attemptID)
	}

	rec := httptest.NewRecorder()

	if kind == "error" {
		svc.RuntimeError(rec, req)
	} else {
		svc.RuntimeResponse(rec, req)
	}

	return rec.Code
}

// failAttempts answers every attempt to deliver an event with a function error,
// and returns the headers the handler was given.
func failAttempts(t *testing.T, svc *Service, next <-chan *httptest.ResponseRecorder) []http.Header {
	t.Helper()

	headers := make([]http.Header, 0, asyncMaxFunctionErrorRetries+1)

	// A function error is retried twice.
	for attempt := range asyncMaxFunctionErrorRetries + 1 {
		var header http.Header

		select {
		case rec := <-next:
			header = rec.Header()
		case <-time.After(5 * time.Second):
			t.Fatalf("attempt %d never reached the handler", attempt)
		}

		headers = append(headers, header)

		if attempt < asyncMaxFunctionErrorRetries {
			next = pollNext(t, svc, testFunctionName)
		}

		answerRuntime(t, svc, "error", header.Get(runtimeRequestIDHeader), header.Get(runtimeInvocationIDHeader))
	}

	return headers
}

func TestInvoke_AsyncRetriesKeepRequestIDAndTrace(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, sent string
		want       *regexp.Regexp
	}{
		{"the caller's trace", callerTrace, regexp.MustCompile("^" + regexp.QuoteMeta(callerTrace) + "$")},
		{"a trace of kumo's", "", regexp.MustCompile(`^Root=1-[\da-f]{8}-[\da-f]{24};Parent=[\da-f]{16};Sampled=0$`)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newRuntimeTestService(t, testFunctionName, 900)
			svc.async.initialBackoff = time.Millisecond
			next := pollNext(t, svc, testFunctionName)

			req := invokeRequest(t, testFunctionName, invocationEvent)
			if tt.sent != "" {
				req.Header.Set(headerTraceID, tt.sent)
			}

			accepted := httptest.NewRecorder()
			svc.Invoke(accepted, req)
			expect(t, "invoke", accepted, http.StatusAccepted)

			requestID := accepted.Header().Get(headerRequestID)
			headers := failAttempts(t, svc, next)
			trace := headers[0].Get(runtimeTraceHeader)
			attempts := map[string]bool{}

			for attempt, header := range headers {
				if got := header.Get(runtimeRequestIDHeader); got != requestID {
					t.Errorf("attempt %d: request ID = %q, want that of the invoke, %q", attempt, got, requestID)
				}

				if got := header.Get(runtimeTraceHeader); got != trace || !tt.want.MatchString(got) {
					t.Errorf("attempt %d: trace = %q, want %v on every attempt", attempt, got, tt.want)
				}

				attempts[header.Get(runtimeInvocationIDHeader)] = true
			}

			if len(attempts) != asyncMaxFunctionErrorRetries+1 {
				t.Errorf("invocation IDs = %v, want one for each attempt", attempts)
			}
		})
	}
}

func TestInvoke_SyncPassesTraceToRuntime(t *testing.T) {
	t.Parallel()

	req := invokeRequest(t, testFunctionName, "")
	req.Header.Set(headerTraceID, callerTrace)

	header := deliverNext(t, newRuntimeTestService(t, testFunctionName, 900), req)
	if got := header.Get(runtimeTraceHeader); got != callerTrace {
		t.Errorf("%s = %q, want %q", runtimeTraceHeader, got, callerTrace)
	}
}

func TestInvoke_SyncResponseHasTheRequestID(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		// answer says whether the handler answers before the function times out.
		answer bool
	}{
		{"answered", true},
		{"timed out", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				svc := newRuntimeTestService(t, testFunctionName, 1)
				next := pollNext(t, svc, testFunctionName)
				response := httptest.NewRecorder()
				invoked := make(chan struct{})

				go func() {
					defer close(invoked)

					svc.Invoke(response, invokeRequest(t, testFunctionName, ""))
				}()

				header := (<-next).Header()
				requestID := header.Get(runtimeRequestIDHeader)

				if tt.answer {
					answerRuntime(t, svc, "response", requestID, header.Get(runtimeInvocationIDHeader))
				}

				<-invoked

				if got := response.Header().Get(headerRequestID); got != requestID {
					t.Errorf("%s = %q, want that of the function, %q", headerRequestID, got, requestID)
				}
			})
		})
	}
}

func TestInvoke_PassesTraceToEndpoint(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, invocationType, sent string }{
		{"sync invoke", "", callerTrace},
		{"event invoke", invocationEvent, callerTrace},
		{"none sent", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := make(chan string, 1)
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				got <- r.Header.Get(headerTraceID)

				_, _ = w.Write([]byte(`{}`))
			}))
			t.Cleanup(endpoint.Close)

			req := invokeRequest(t, testFunctionName, tt.invocationType)
			if tt.sent != "" {
				req.Header.Set(headerTraceID, tt.sent)
			}

			newInvokeTestService(t, testFunctionName, endpoint.URL).Invoke(httptest.NewRecorder(), req)

			select {
			case trace := <-got:
				if trace != tt.sent {
					t.Errorf("%s = %q, want %q", headerTraceID, trace, tt.sent)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the endpoint was never called")
			}
		})
	}
}

// lateAnswer is the answer to an attempt that arrives during its retry.
type lateAnswer struct {
	// kind is where it is posted: response or error.
	kind string
	// names is the invocation ID it names, and taken says whether a handler holds
	// the retry when it arrives.
	names answeredID
	taken bool
	// status is what the Runtime API answers it with, and counts says whether it
	// ends the retry.
	status int
	counts bool
}

// answeredID is what the invocation ID of a late answer is.
type answeredID int

const (
	noID answeredID = iota
	timedOutID
	neverIssuedID
)

// takeInvocation takes the invocation a handler of testFunctionName is handed
// next.
func takeInvocation(t *testing.T, svc *Service) *runtimeInvocation {
	t.Helper()

	inv, err := svc.broker.next(t.Context(), testFunctionName)
	if err != nil {
		t.Fatalf("next: %v", err)
	}

	return inv
}

// answerDuringRetry lets an attempt to deliver an event time out, retries it and
// posts a late answer of the first attempt. It must run in a synctest bubble.
func answerDuringRetry(t *testing.T, late lateAnswer) {
	t.Helper()

	const requestID = "request"

	svc := newRuntimeTestService(t, testFunctionName, 900)
	event := &runtimeDeliverer{
		broker: svc.broker, fn: testFunctionName, requestID: requestID,
		timeout: time.Second, pickupTimeout: time.Minute,
	}
	results := make(chan deliveryResult, 1)
	attempt := func(ctx context.Context) { results <- event.deliver(ctx, testFunctionName, []byte(`{}`)) }

	go attempt(t.Context())

	first := takeInvocation(t, svc)

	// The function times out.
	<-results

	go attempt(t.Context())

	synctest.Wait()

	var second *runtimeInvocation

	if late.taken {
		second = takeInvocation(t, svc)
	}

	named := map[answeredID]string{timedOutID: first.attemptID, neverIssuedID: "never-issued"}[late.names]

	if got := answerRuntime(t, svc, late.kind, requestID, named); got != late.status {
		t.Errorf("late answer: status = %d, want %d", got, late.status)
	}

	synctest.Wait()

	if ended := len(results) != 0; ended != late.counts {
		t.Fatalf("the late answer ended the retry: %t, want %t", ended, late.counts)
	}

	if late.counts {
		return
	}

	if !late.taken {
		second = takeInvocation(t, svc)
	}

	if got := answerRuntime(t, svc, "response", requestID, second.attemptID); got != http.StatusAccepted {
		t.Errorf("answer: status = %d, want %d", got, http.StatusAccepted)
	}

	if result := <-results; result != asyncDelivered {
		t.Errorf("retry: result = %d, want delivered", result)
	}
}

// A retry has the request ID of the attempt before it, whose late answer must
// be accepted, and must not count as the retry's.
func TestRuntimeResponse_EarlierAttempt(t *testing.T) {
	t.Parallel()

	const (
		response = "response"
		failure  = "error"
		accepted = http.StatusAccepted
		refused  = http.StatusBadRequest
	)

	for _, tt := range []struct {
		name string
		late lateAnswer
	}{
		{"before the retry is taken, no ID", lateAnswer{response, noID, false, accepted, false}},
		{"before the retry is taken", lateAnswer{response, timedOutID, false, accepted, false}},
		{"before the retry is taken, unknown ID", lateAnswer{response, neverIssuedID, false, refused, false}},
		{"after the retry is taken", lateAnswer{response, timedOutID, true, accepted, false}},
		{"after the retry is taken, error", lateAnswer{failure, timedOutID, true, accepted, false}},
		{"after the retry is taken, unknown ID", lateAnswer{response, neverIssuedID, true, refused, false}},
		// Nothing tells it from the answer of the retry.
		{"after the retry is taken, no ID", lateAnswer{response, noID, true, accepted, true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) { answerDuringRetry(t, tt.late) })
		})
	}
}
