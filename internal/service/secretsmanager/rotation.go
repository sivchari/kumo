package secretsmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/awsauth"
	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
)

// The four steps Secrets Manager asks a rotation function to perform, in order.
const (
	stepCreateSecret = "createSecret"
	stepSetSecret    = "setSecret"
	stepTestSecret   = "testSecret"
	stepFinishSecret = "finishSecret"
)

const (
	// rotationStepTimeout bounds one Lambda invocation; 15 minutes is the
	// longest a Lambda function can run.
	rotationStepTimeout = 15 * time.Minute

	headerFunctionError = "X-Amz-Function-Error"
	// errorBodyLimit caps how much of a failed invocation's body is logged.
	errorBodyLimit = 1024

	lambdaFunctionPartCount = 7
	lambdaFunctionKeyword   = "function"
)

// rotationJob is a running background rotation.
type rotationJob struct {
	cancel context.CancelFunc
}

// LambdaInvoker runs a rotation function synchronously.
type LambdaInvoker interface {
	// Invoke calls the function and returns an error if the invocation fails or
	// the function reports an error.
	Invoke(ctx context.Context, functionARN string, payload []byte) error
}

// httpLambdaInvoker invokes a function through kumo's own Lambda endpoint, the
// same way EventBridge and SNS deliver to Lambda.
type httpLambdaInvoker struct {
	client *http.Client
}

func newHTTPLambdaInvoker() *httpLambdaInvoker {
	return &httpLambdaInvoker{client: &http.Client{Timeout: rotationStepTimeout}}
}

// Invoke posts the payload to the function's invocations endpoint and waits
// for the result.
func (inv *httpLambdaInvoker) Invoke(ctx context.Context, functionARN string, payload []byte) error {
	name := lambdaFunctionName(functionARN)
	endpoint := fmt.Sprintf("%s/2015-03-31/functions/%s/invocations", service.BaseURL(), name)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("failed to create Lambda invoke request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Amz-Invocation-Type", "RequestResponse")
	req.Header.Set("Authorization", awsauth.ScopeHeader("lambda"))

	resp, err := inv.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to invoke Lambda function %s: %w", name, err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyLimit))

	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("invoke lambda %s returned %d: %s", name, resp.StatusCode, body)
	}

	if fnErr := resp.Header.Get(headerFunctionError); fnErr != "" {
		return fmt.Errorf("lambda %s failed (%s): %s", name, fnErr, body)
	}

	return nil
}

// lambdaFunctionName extracts the function name from a Lambda function ARN
// (arn:aws:lambda:region:account:function:name[:qualifier]); anything else is
// taken to be a name already.
func lambdaFunctionName(arn string) string {
	parts := strings.Split(arn, ":")
	if len(parts) >= lambdaFunctionPartCount && parts[5] == lambdaFunctionKeyword {
		return parts[6]
	}

	return arn
}

// SetLambdaInvoker replaces the invoker used to run rotation functions.
func (s *Service) SetLambdaInvoker(invoker LambdaInvoker) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.invoker = invoker
}

// startRotation runs a configured rotation in the background, as AWS does:
// RotateSecret returns as soon as rotation is scheduled and the function runs
// afterwards. A second start for the same secret supersedes the first.
func (s *Service) startRotation(run *RotationRun) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.closed {
		s.launchRotationLocked(run)
	}
}

// launchRotationLocked starts the goroutine of a rotation while the caller
// holds s.mu.
func (s *Service) launchRotationLocked(run *RotationRun) {
	if prev, running := s.jobs[run.SecretARN]; running {
		prev.cancel()
	}

	ctx, cancel := context.WithCancel(s.ctx)
	job := &rotationJob{cancel: cancel}
	s.jobs[run.SecretARN] = job
	invoker := s.invoker

	s.wg.Add(1)

	go func() {
		defer s.wg.Done()
		defer s.finishJob(run.SecretARN, job)
		defer panics.Recover("secretsmanager: recording a failed rotation panicked", "secret", run.SecretARN)

		// A cancelled run was interrupted rather than failed: it stays due.
		if !s.rotate(ctx, run, invoker) && run.Scheduled && ctx.Err() == nil {
			s.storage.FailScheduledRotation(context.WithoutCancel(ctx), run.SecretARN)
		}
	}()
}

// rotate runs the rotation and reports whether it succeeded. One that panics
// has failed: a scheduled one is put off like any other failure, instead of
// staying due and being started again at once.
func (s *Service) rotate(ctx context.Context, run *RotationRun, invoker LambdaInvoker) (succeeded bool) {
	defer panics.Recover("secretsmanager: rotation panicked", "secret", run.SecretARN, "function", run.LambdaARN)

	return s.runRotation(ctx, run, invoker)
}

// finishJob releases a rotation's resources and forgets it unless a newer
// rotation of the same secret has replaced it.
func (s *Service) finishJob(secretARN string, job *rotationJob) {
	job.cancel()

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.jobs[secretARN] == job {
		delete(s.jobs, secretARN)
	}

	select {
	case s.finished <- struct{}{}:
	default:
	}
}

// cancelRotation stops the in-flight rotation of a secret, if any.
func (s *Service) cancelRotation(secretARN string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if job, running := s.jobs[secretARN]; running {
		job.cancel()
		delete(s.jobs, secretARN)
	}
}

// runRotation invokes the rotation function for each step. A real rotation
// runs createSecret, setSecret, testSecret and finishSecret and, when all of
// them succeed, records the rotation. A configuration test runs testSecret only
// and always removes its temporary AWSPENDING version.
//
// A step that fails ends the rotation and leaves the AWSPENDING version in
// place, which blocks the next rotation until it is cleaned up, as in AWS. It
// reports whether every step succeeded.
func (s *Service) runRotation(ctx context.Context, run *RotationRun, invoker LambdaInvoker) bool {
	// The cleanup must run even when the rotation was cancelled.
	bg := context.WithoutCancel(ctx)

	steps := []string{stepCreateSecret, stepSetSecret, stepTestSecret, stepFinishSecret}

	if !run.Immediate {
		steps = []string{stepTestSecret}

		defer func() { _ = s.storage.DiscardRotationVersion(bg, run.SecretARN, run.Token) }()
	}

	for _, step := range steps {
		payload, err := json.Marshal(RotationEvent{Step: step, SecretID: run.SecretARN, ClientRequestToken: run.Token})
		if err != nil {
			slog.Error("failed to encode rotation event", "secret", run.SecretARN, "step", step, "error", err)

			return false
		}

		stepCtx, cancel := context.WithTimeout(ctx, rotationStepTimeout)
		err = invoker.Invoke(stepCtx, run.LambdaARN, payload)

		cancel()

		if err != nil {
			logStepError(ctx, run, step, err)

			return false
		}
	}

	if run.Immediate {
		_ = s.storage.CompleteRotation(bg, run.SecretARN, run.Token)
	}

	return true
}

// logStepError logs why a rotation ended at a step. A cancelled rotation was
// interrupted; anything else, including a step timeout, is a failure.
func logStepError(ctx context.Context, run *RotationRun, step string, err error) {
	if ctx.Err() != nil {
		slog.Info("rotation interrupted", "secret", run.SecretARN, "step", step, "function", run.LambdaARN)

		return
	}

	slog.Warn("rotation step failed", "secret", run.SecretARN, "step", step, "function", run.LambdaARN, "error", err)
}

// RotateSecret handles the RotateSecret action.
//
// The rotation function runs asynchronously through kumo's Lambda service, so
// it only executes when a handler is attached to the function (through the
// Lambda Runtime API or an InvokeEndpoint). Otherwise the invocation fails and
// the AWSPENDING version stays behind, as after a failed rotation in AWS.
func (s *Service) RotateSecret(w http.ResponseWriter, r *http.Request) {
	var req RotateSecretRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) || !validToken(w, req.ClientRequestToken) {
		return
	}

	if len(req.ExternalSecretRotationMetadata) > 0 || req.ExternalSecretRotationRoleArn != "" {
		writeSecretsManagerError(w, errInvalidParameter,
			"Managed external secret rotation is not supported; rotate with a Lambda function.", http.StatusBadRequest)

		return
	}

	if req.RotationLambdaARN != "" && (!strings.HasPrefix(req.RotationLambdaARN, "arn:") || len(req.RotationLambdaARN) > maxSecretIDLength) {
		writeSecretsManagerError(w, errInvalidParameter, "RotationLambdaARN must be a Lambda function ARN.", http.StatusBadRequest)

		return
	}

	if err := validateRotationRules(req.RotationRules); err != nil {
		writeStorageError(w, err)

		return
	}

	run, err := s.storage.RotateSecret(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	s.startRotation(run)

	writeJSONResponse(w, RotateSecretResponse{ARN: run.Secret.ARN, Name: run.Secret.Name, VersionID: run.Token})
}

// CancelRotateSecret handles the CancelRotateSecret action.
func (s *Service) CancelRotateSecret(w http.ResponseWriter, r *http.Request) {
	var req CancelRotateSecretRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	secret, pendingID, err := s.storage.CancelRotateSecret(r.Context(), req.SecretID)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	s.cancelRotation(secret.ARN)

	writeJSONResponse(w, CancelRotateSecretResponse{ARN: secret.ARN, Name: secret.Name, VersionID: pendingID})
}
