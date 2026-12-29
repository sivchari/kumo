package secretsmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// lambdaARN is a function in the Region of the secrets the tests create.
var lambdaARN = "arn:aws:lambda:" + primaryRegion() + ":000000000000:function:rotator"

// recordingInvoker records every rotation event and fails the steps listed in
// failSteps. onStep, when set, runs before each step is recorded.
type recordingInvoker struct {
	mu        sync.Mutex
	events    []RotationEvent
	failSteps []string
	onStep    func(step string)
}

func (r *recordingInvoker) Invoke(_ context.Context, _ string, payload []byte) error {
	var event RotationEvent
	if err := json.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("decode rotation event: %w", err)
	}

	if r.onStep != nil {
		r.onStep(event.Step)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.events = append(r.events, event)

	if slices.Contains(r.failSteps, event.Step) {
		return errors.New("step failed")
	}

	return nil
}

func (r *recordingInvoker) steps() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	steps := make([]string, 0, len(r.events))
	for _, e := range r.events {
		steps = append(steps, e.Step)
	}

	return steps
}

// callRotate sends RotateSecret to the service and returns the response.
func callRotate(t *testing.T, svc *Service, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("X-Amz-Target", "secretsmanager.RotateSecret")

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	return w
}

// newRotationService returns a service over a store holding one secret.
func newRotationService(t *testing.T, invoker LambdaInvoker) (*Service, *MemoryStorage) {
	t.Helper()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	svc := New(store, "")
	svc.SetLambdaInvoker(invoker)

	return svc, store
}

// rotateOK sends RotateSecret and decodes the successful response.
func rotateOK(t *testing.T, svc *Service, body string) RotateSecretResponse {
	t.Helper()

	w := callRotate(t, svc, body)
	if w.Code != http.StatusOK {
		t.Fatalf("RotateSecret status = %d, body = %s", w.Code, w.Body.String())
	}

	var resp RotateSecretResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}

	return resp
}

func TestRotateSecret_FailedStepStopsAndBlocksNextRotation(t *testing.T) {
	t.Parallel()

	invoker := &recordingInvoker{failSteps: []string{stepSetSecret}}
	svc, store := newRotationService(t, invoker)

	first := rotateOK(t, svc, `{"SecretId":"`+testName+`","RotationLambdaARN":"`+lambdaARN+`","RotationRules":{"AutomaticallyAfterDays":7}}`)

	// Closing waits for the rotation; start a second service run afterwards.
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	if want, got := []string{stepCreateSecret, stepSetSecret}, invoker.steps(); !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if got.LastRotationDate != nil {
		t.Errorf("LastRotationDate = %v after a failed rotation, want nil", got.LastRotationDate)
	}

	// The outstanding AWSPENDING version blocks a different rotation.
	retry := New(store, "")
	retry.SetLambdaInvoker(&recordingInvoker{})

	assertErrorCode(t, callRotate(t, retry, `{"SecretId":"unit","ClientRequestToken":"`+tokenV3+`"}`), errInvalidRequest)

	// Retrying with the outstanding token is allowed.
	rotateOK(t, retry, `{"SecretId":"unit","ClientRequestToken":"`+first.VersionID+`"}`)

	if err := retry.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRotateSecret_ConfigurationTestRunsTestStepOnly(t *testing.T) {
	t.Parallel()

	invoker := &recordingInvoker{}
	svc, store := newRotationService(t, invoker)

	var duringTest map[string][]string

	invoker.onStep = func(string) {
		secret, err := store.DescribeSecret(context.Background(), testName)
		if err == nil {
			duringTest = stagesByVersion(secret)
		}
	}

	rotateOK(t, svc, `{"SecretId":"unit","RotationLambdaARN":"`+lambdaARN+`","RotateImmediately":false}`)

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	if want, got := []string{stepTestSecret}, invoker.steps(); !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}

	if len(duringTest) != 2 {
		t.Errorf("versions during the test = %v, want the current version and a temporary AWSPENDING one", duringTest)
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if want := map[string][]string{tokenV1: {stageCurrent}}; len(got.VersionIDs) != 1 || !slices.Equal(stagesByVersion(got)[tokenV1], want[tokenV1]) {
		t.Errorf("versions after the test = %v, want only the current version", stagesByVersion(got))
	}

	if got.LastRotationDate != nil {
		t.Errorf("LastRotationDate = %v after a configuration test, want nil", got.LastRotationDate)
	}
}

func TestCancelRotateSecret_StopsRotation(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	reached := make(chan struct{})
	cancelledStep := make(chan struct{})
	invoker := &blockingInvoker{reached: reached, release: release, cancelled: cancelledStep}
	svc, store := newRotationService(t, invoker)

	rotateOK(t, svc, `{"SecretId":"unit","RotationLambdaARN":"`+lambdaARN+`"}`)

	<-reached

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"SecretId":"unit"}`))
	req.Header.Set("X-Amz-Target", "secretsmanager.CancelRotateSecret")

	cancelResp := httptest.NewRecorder()
	svc.DispatchAction(cancelResp, req)

	if cancelResp.Code != http.StatusOK {
		t.Fatalf("CancelRotateSecret status = %d, body = %s", cancelResp.Code, cancelResp.Body.String())
	}

	var cancelled CancelRotateSecretResponse
	if err := json.Unmarshal(cancelResp.Body.Bytes(), &cancelled); err != nil {
		t.Fatal(err)
	}

	if cancelled.VersionID == "" {
		t.Error("CancelRotateSecret returned no VersionId for the in-progress rotation")
	}

	select {
	case <-cancelledStep:
	case <-time.After(10 * time.Second):
		t.Fatal("CancelRotateSecret left the running rotation step alone")
	}

	// The cancelled rotation must wind down without recording a rotation.
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if got.RotationEnabled || got.NextRotationDate != nil || got.LastRotationDate != nil {
		t.Errorf("after cancel: enabled %v next %v last %v, want disabled with no dates", got.RotationEnabled, got.NextRotationDate, got.LastRotationDate)
	}

	if got.RotationLambdaARN != lambdaARN {
		t.Errorf("RotationLambdaARN = %q, want it retained", got.RotationLambdaARN)
	}
}

// blockingInvoker signals when it is first called, then blocks until its
// context is cancelled, which closes cancelled when that is set.
type blockingInvoker struct {
	reached   chan struct{}
	release   chan struct{}
	cancelled chan struct{}
	once      sync.Once
}

func (b *blockingInvoker) Invoke(ctx context.Context, _ string, _ []byte) error {
	b.once.Do(func() { close(b.reached) })

	select {
	case <-ctx.Done():
		if b.cancelled != nil {
			close(b.cancelled)
		}

		return fmt.Errorf("rotation cancelled: %w", ctx.Err())
	case <-b.release:
		return nil
	case <-time.After(time.Minute):
		return errors.New("rotation was never cancelled")
	}
}

// roundTripFunc answers the requests of an HTTP client.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Lambda answers 200 when the function ran and failed, so only the header tells.
func TestHTTPLambdaInvoker_FunctionError(t *testing.T) {
	t.Parallel()

	for name, respond := range map[string]func(*httptest.ResponseRecorder){
		"function error": func(w *httptest.ResponseRecorder) { w.Header().Set(headerFunctionError, "Unhandled") },
		"refused call":   func(w *httptest.ResponseRecorder) { w.WriteHeader(http.StatusNotFound) },
	} {
		answer := func(*http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			respond(w)

			return w.Result(), nil
		}
		invoker := &httpLambdaInvoker{client: &http.Client{Transport: roundTripFunc(answer)}}

		if err := invoker.Invoke(t.Context(), lambdaARN, []byte("{}")); err == nil {
			t.Errorf("%s: Invoke() = nil", name)
		}
	}
}

// assertErrorCode checks that w is a 400 response carrying the error code.
func assertErrorCode(t *testing.T, w *httptest.ResponseRecorder, code string) {
	t.Helper()

	var resp ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response %q is not an error: %v", w.Body.String(), err)
	}

	if w.Code != http.StatusBadRequest || resp.Type != code {
		t.Errorf("response = %d %s (%s), want 400 %s", w.Code, resp.Type, resp.Message, code)
	}
}
