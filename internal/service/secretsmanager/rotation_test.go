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

	"github.com/sivchari/kumo/internal/service"
)

// lambdaARN is a function in the Region of the secrets the tests create.
var lambdaARN = "arn:aws:lambda:" + primaryRegion() + ":000000000000:function:rotator"

// recordingInvoker records every rotation event and fails the steps listed in
// failSteps. onStep, when set, runs before each step is recorded.
type recordingInvoker struct {
	mu        sync.Mutex
	events    []RotationEvent
	arns      []string
	failSteps []string
	onStep    func(step string)
}

func (r *recordingInvoker) Invoke(_ context.Context, functionARN string, payload []byte) error {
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
	r.arns = append(r.arns, functionARN)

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

func TestRotateSecret_RunsAllFourSteps(t *testing.T) {
	t.Parallel()

	invoker := &recordingInvoker{}
	svc, store := newRotationService(t, invoker)

	resp := rotateOK(t, svc, `{"SecretId":"`+testName+`","RotationLambdaARN":"`+lambdaARN+`","RotationRules":{"AutomaticallyAfterDays":7}}`)

	// Close waits for the background rotation to finish.
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	want := []string{stepCreateSecret, stepSetSecret, stepTestSecret, stepFinishSecret}
	if got := invoker.steps(); !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}

	for _, e := range invoker.events {
		if e.ClientRequestToken != resp.VersionID || e.SecretID != resp.ARN || e.RotationToken != "" {
			t.Errorf("event = %+v, want token %s, secret %s and no RotationToken", e, resp.VersionID, resp.ARN)
		}
	}

	if invoker.arns[0] != lambdaARN {
		t.Errorf("invoked %s, want %s", invoker.arns[0], lambdaARN)
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	assertRotated(t, got)

	pending := got.VersionIDs[resp.VersionID]
	if pending == nil || !slices.Equal(pending.VersionStages, []string{stagePending}) {
		t.Errorf("rotation version = %+v, want only AWSPENDING (the function has not stored a value)", pending)
	}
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

// assertRotated checks the state a completed rotation leaves on the secret.
func assertRotated(t *testing.T, got *Secret) {
	t.Helper()

	if !got.RotationEnabled || got.RotationLambdaARN != lambdaARN {
		t.Errorf("rotation = enabled %v lambda %q, want enabled with %s", got.RotationEnabled, got.RotationLambdaARN, lambdaARN)
	}

	if got.LastRotationDate == nil || got.NextRotationDate == nil || !got.NextRotationDate.After(*got.LastRotationDate) {
		t.Errorf("LastRotationDate = %v, NextRotationDate = %v, want both set in order", got.LastRotationDate, got.NextRotationDate)
	}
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

func TestRotateSecret_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		code string
	}{
		{name: "missing secret", body: `{"SecretId":"missing","RotationLambdaARN":"` + lambdaARN + `"}`, code: errResourceNotFound},
		{name: "no lambda anywhere", body: `{"SecretId":"unit"}`, code: errInvalidRequest},
		{name: "days and schedule", body: `{"SecretId":"unit","RotationLambdaARN":"` + lambdaARN + `","RotationRules":{"AutomaticallyAfterDays":3,"ScheduleExpression":"` + rateDaily + `"}}`, code: errInvalidParameter},
		{name: "short token", body: `{"SecretId":"unit","RotationLambdaARN":"` + lambdaARN + `","ClientRequestToken":"short"}`, code: errInvalidParameter},
		{name: "external rotation", body: `{"SecretId":"unit","ExternalSecretRotationRoleArn":"arn:aws:iam::123456789012:role/r"}`, code: errInvalidParameter},
		{name: "not an arn", body: `{"SecretId":"unit","RotationLambdaARN":"rotator"}`, code: errInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _ := newRotationService(t, &recordingInvoker{})

			assertErrorCode(t, callRotate(t, svc, tt.body), tt.code)

			if err := svc.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The message is the one AWS answers with.
func TestRotateSecret_FunctionInAnotherRegion(t *testing.T) {
	t.Parallel()

	svc, _ := newRotationService(t, &recordingInvoker{})

	w := callRotate(t, svc, `{"SecretId":"unit","RotationLambdaARN":"arn:aws:lambda:ap-south-2:000000000000:function:rotator"}`)

	want := "Invalid rotation Lambda ARN. Ensure the ARN matches format arn:aws:lambda:" +
		primaryRegion() + ":" + service.AccountID() + ":function:<functionName>."

	var resp ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Type != errInvalidRequest || resp.Message != want {
		t.Errorf("response = %s (%v), want %s: %s", w.Body, err, errInvalidRequest, want)
	}

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCancelRotateSecret_StopsRotation(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	reached := make(chan struct{})
	invoker := &blockingInvoker{reached: reached, release: release}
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
// context is cancelled.
type blockingInvoker struct {
	reached chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingInvoker) Invoke(ctx context.Context, _ string, _ []byte) error {
	b.once.Do(func() { close(b.reached) })

	select {
	case <-ctx.Done():
		return fmt.Errorf("rotation cancelled: %w", ctx.Err())
	case <-b.release:
		return nil
	case <-time.After(time.Minute):
		return errors.New("rotation was never cancelled")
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
