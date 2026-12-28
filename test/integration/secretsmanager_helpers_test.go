//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/smithy-go"
)

// smErrorOutcome is the code and message of a failed Secrets Manager call,
// recorded in goldens.
type smErrorOutcome struct {
	Code    string
	Message string
}

var (
	// smSecretARNPattern matches secret ARNs, whose random suffix differs
	// between runs.
	smSecretARNPattern = regexp.MustCompile(`arn:aws:secretsmanager:[^:]+:[^:]+:secret:[A-Za-z0-9/_+=.@-]+-[A-Za-z0-9]{6}`)
	// smUUIDPattern matches version IDs.
	smUUIDPattern = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
)

// smErrorOf returns the code and normalized message of err, which must be a
// Secrets Manager API error sent with status 400.
func smErrorOf(t *testing.T, err error) *smErrorOutcome {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	// The SDK retries a 5xx, so a refusal has to be a 400.
	var response interface{ HTTPStatusCode() int }
	if !errors.As(err, &response) || response.HTTPStatusCode() != http.StatusBadRequest {
		t.Errorf("%s was not answered with status 400: %v", apiErr.ErrorCode(), err)
	}

	message := smSecretARNPattern.ReplaceAllString(apiErr.ErrorMessage(), "<SECRET_ARN>")
	message = smUUIDPattern.ReplaceAllString(message, "<VERSION_ID>")

	return &smErrorOutcome{Code: apiErr.ErrorCode(), Message: message}
}

// smCreateSecret creates a secret holding value and force-deletes it when the
// test ends. It returns the ID of the first version.
func smCreateSecret(t *testing.T, client *secretsmanager.Client, name, value string) string {
	t.Helper()

	out, err := client.CreateSecret(t.Context(), &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		SecretString: aws.String(value),
	})
	if err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, name)

	return aws.ToString(out.VersionId)
}

// smCleanup force-deletes the secret when the test ends.
func smCleanup(t *testing.T, client *secretsmanager.Client, name string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteSecret(context.Background(), &secretsmanager.DeleteSecretInput{
			SecretId:                   aws.String(name),
			ForceDeleteWithoutRecovery: aws.Bool(true),
		})
	})
}

// smPutValue stores value as a new version and returns its ID.
func smPutValue(t *testing.T, client *secretsmanager.Client, name, value string, stages ...string) string {
	t.Helper()

	out, err := client.PutSecretValue(t.Context(), &secretsmanager.PutSecretValueInput{
		SecretId:      aws.String(name),
		SecretString:  aws.String(value),
		VersionStages: stages,
	})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.VersionId)
}

// smStages returns the staging labels of every labelled version of a secret,
// keyed by the alias given for its version ID so goldens do not depend on
// random IDs. A version missing from aliases fails the test.
func smStages(t *testing.T, client *secretsmanager.Client, name string, aliases map[string]string) map[string][]string {
	t.Helper()

	out, err := client.DescribeSecret(t.Context(), &secretsmanager.DescribeSecretInput{SecretId: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	stages := make(map[string][]string, len(out.VersionIdsToStages))

	for id, labels := range out.VersionIdsToStages {
		alias, ok := aliases[id]
		if !ok {
			t.Fatalf("version %s of %s has no alias", id, name)
		}

		stages[alias] = slices.Sorted(slices.Values(labels))
	}

	return stages
}

// smEventually polls cond until it holds or the deadline passes.
func smEventually(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for !cond() {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		case <-ticker.C:
		}
	}
}
