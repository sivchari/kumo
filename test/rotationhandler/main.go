// Command rotationhandler is a Secrets Manager rotation function written the
// way the AWS rotation templates are: createSecret, setSecret, testSecret and
// finishSecret over the Secrets Manager API. The integration tests run it as a
// real lambda.Start handler against kumo's Runtime API, so a rotation exercises
// kumo's Lambda invocation and the secret APIs the function calls back into.
//
// There is no external resource behind the secret, so setSecret has nothing to
// change.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

const (
	stageCurrent = "AWSCURRENT"
	stagePending = "AWSPENDING"

	defaultEndpoint = "http://localhost:4566"
)

// event is the payload Secrets Manager sends for each rotation step.
type event struct {
	Step               string `json:"Step"`
	SecretID           string `json:"SecretId"`
	ClientRequestToken string `json:"ClientRequestToken"`
	RotationToken      string `json:"RotationToken"`
}

func newClient(ctx context.Context) (*secretsmanager.Client, error) {
	endpoint := os.Getenv("KUMO_TEST_ENDPOINT")
	if endpoint == "" {
		endpoint = defaultEndpoint
	}

	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion("us-east-1"),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("test", "test", "")),
	)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	return secretsmanager.NewFromConfig(cfg, func(o *secretsmanager.Options) {
		o.BaseEndpoint = aws.String(endpoint)
	}), nil
}

func handler(ctx context.Context, e event) (string, error) {
	// A call without a Step only checks that the function is being served.
	if e.Step == "" {
		return "ready", nil
	}

	client, err := newClient(ctx)
	if err != nil {
		return "", err
	}

	// The template refuses a version that is not staged for rotation.
	meta, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(e.SecretID)})
	if err != nil {
		return "", fmt.Errorf("describe: %w", err)
	}

	if !aws.ToBool(meta.RotationEnabled) {
		return "", errors.New("secret is not enabled for rotation")
	}

	stages, ok := meta.VersionIdsToStages[e.ClientRequestToken]
	if !ok {
		return "", fmt.Errorf("version %s has no stage for rotation", e.ClientRequestToken)
	}

	if slices.Contains(stages, stageCurrent) {
		return "already current", nil
	}

	if !slices.Contains(stages, stagePending) {
		return "", fmt.Errorf("version %s is not staged AWSPENDING", e.ClientRequestToken)
	}

	switch e.Step {
	case "createSecret":
		return "created", createSecret(ctx, client, e)
	case "setSecret":
		return "set", nil
	case "testSecret":
		return "tested", testSecret(ctx, client, e)
	case "finishSecret":
		return "finished", finishSecret(ctx, client, e, meta.VersionIdsToStages)
	default:
		return "", fmt.Errorf("unknown step %q", e.Step)
	}
}

// createSecret stores a new random value as the AWSPENDING version, unless a
// previous attempt already did.
func createSecret(ctx context.Context, client *secretsmanager.Client, e event) error {
	_, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId:     aws.String(e.SecretID),
		VersionId:    aws.String(e.ClientRequestToken),
		VersionStage: aws.String(stagePending),
	})
	if err == nil {
		return nil
	}

	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("get pending value: %w", err)
	}

	password, err := client.GetRandomPassword(ctx, &secretsmanager.GetRandomPasswordInput{
		PasswordLength:     aws.Int64(24),
		ExcludePunctuation: aws.Bool(true),
	})
	if err != nil {
		return fmt.Errorf("get random password: %w", err)
	}

	if _, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId:           aws.String(e.SecretID),
		ClientRequestToken: aws.String(e.ClientRequestToken),
		SecretString:       password.RandomPassword,
		VersionStages:      []string{stagePending},
	}); err != nil {
		return fmt.Errorf("put pending value: %w", err)
	}

	return nil
}

// testSecret checks that the AWSPENDING value can be read back.
func testSecret(ctx context.Context, client *secretsmanager.Client, e event) error {
	if _, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId:     aws.String(e.SecretID),
		VersionId:    aws.String(e.ClientRequestToken),
		VersionStage: aws.String(stagePending),
	}); err != nil {
		return fmt.Errorf("read pending value: %w", err)
	}

	return nil
}

// finishSecret promotes the AWSPENDING version to AWSCURRENT.
func finishSecret(ctx context.Context, client *secretsmanager.Client, e event, versions map[string][]string) error {
	var current string

	for id, stages := range versions {
		if slices.Contains(stages, stageCurrent) {
			current = id
		}
	}

	in := &secretsmanager.UpdateSecretVersionStageInput{
		SecretId:        aws.String(e.SecretID),
		VersionStage:    aws.String(stageCurrent),
		MoveToVersionId: aws.String(e.ClientRequestToken),
	}
	if current != "" {
		in.RemoveFromVersionId = aws.String(current)
	}

	if _, err := client.UpdateSecretVersionStage(ctx, in); err != nil {
		return fmt.Errorf("promote pending version: %w", err)
	}

	return nil
}

func main() {
	lambda.Start(handler)
}
