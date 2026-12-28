//go:build integration

package integration

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
)

// download returns what an unsigned GET of url answers, as for a presigned one.
func download(t *testing.T, url string) []byte {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d, body %s", url, resp.StatusCode, body)
	}

	return body
}

// Code.Location serves the package of $LATEST, of a version and of an alias.
func TestLambda_CodeLocation(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-code-location")
	first, second := []byte("first package"), []byte("second package")

	if _, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: name,
		Runtime:      types.RuntimeProvidedal2,
		Role:         aws.String(lambdaRoleARN),
		Handler:      aws.String("bootstrap"),
		Code:         &types.FunctionCode{ZipFile: first},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{FunctionName: name})
	})

	version := publishLambdaVersion(t, client, *name)
	createLambdaAlias(t, client, &lambda.CreateAliasInput{
		FunctionName: name, Name: aws.String(lambdaAliasName), FunctionVersion: aws.String(version),
	})

	if _, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{FunctionName: name, ZipFile: second}); err != nil {
		t.Fatal(err)
	}

	for qualifier, want := range map[string][]byte{"": second, version: first, lambdaAliasName: first} {
		input := &lambda.GetFunctionInput{FunctionName: name}
		if qualifier != "" {
			input.Qualifier = aws.String(qualifier)
		}

		got, err := client.GetFunction(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		if body := download(t, aws.ToString(got.Code.Location)); !bytes.Equal(body, want) {
			t.Errorf("qualifier %q: Code.Location serves %q, want %q", qualifier, body, want)
		}
	}
}
