//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/sivchari/golden"
)

const lambdaImageRepository = "000000000000.dkr.ecr.us-east-1.amazonaws.com/test-image"

// deleteLambdaFunctionAfter deletes the function once the test ends.
func deleteLambdaFunctionAfter(t *testing.T, client *lambda.Client, functionName string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteFunction(context.Background(), &lambda.DeleteFunctionInput{
			FunctionName: aws.String(functionName),
		})
	})
}

// A container image function returns its image, by tag and by digest, and
// neither Runtime nor Handler. A version keeps the image it was published with.
func TestLambda_ImageFunction(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-image-function")
	assert := golden.New(t, golden.WithIgnoreFields("ResultMetadata", "RevisionId", "LastModified"))

	created, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: name,
		Role:         aws.String(lambdaRoleARN),
		PackageType:  types.PackageTypeImage,
		Code:         &types.FunctionCode{ImageUri: aws.String(lambdaImageRepository + ":v1")},
		ImageConfig:  &types.ImageConfig{Command: []string{"app.handler"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteLambdaFunctionAfter(t, client, *name)
	assert.Assert(t.Name()+"_create", created)

	version := publishLambdaVersion(t, client, *name)
	digest := strings.Repeat("0123456789abcdef", 4)

	updated, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{
		FunctionName: name,
		ImageUri:     aws.String(lambdaImageRepository + "@sha256:" + digest),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(updated.CodeSha256); got != digest {
		t.Errorf("CodeSha256 = %q, want the digest of the image, %q", got, digest)
	}

	for step, qualifier := range map[string]*string{"latest": nil, "version": aws.String(version)} {
		got, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: name, Qualifier: qualifier})
		if err != nil {
			t.Fatal(err)
		}

		assert.Assert(t.Name()+"_"+step, got.Code)
	}
}

// Code and settings of the other package type are refused.
func TestLambda_PackageTypeRefusals(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	image := aws.String(lambdaImageRepository + ":v1")
	zip := []byte("fake")

	creations := map[string]*lambda.CreateFunctionInput{
		"an image without ImageUri": {PackageType: types.PackageTypeImage, Code: &types.FunctionCode{}},
		"an image with a zip": {
			PackageType: types.PackageTypeImage, Code: &types.FunctionCode{ImageUri: image, ZipFile: zip},
		},
		"an image with a Runtime": {
			PackageType: types.PackageTypeImage, Code: &types.FunctionCode{ImageUri: image}, Runtime: types.RuntimeProvidedal2,
		},
		"an image with a Handler": {
			PackageType: types.PackageTypeImage, Code: &types.FunctionCode{ImageUri: image}, Handler: aws.String("index.handler"),
		},
		"an ImageUri without PackageType": {Code: &types.FunctionCode{ImageUri: image}},
		"an unknown PackageType":          {PackageType: "Tar", Code: &types.FunctionCode{ZipFile: zip}},
	}

	for what, input := range creations {
		input.FunctionName, input.Role = aws.String("test-package-refused"), aws.String(lambdaRoleARN)

		_, err := client.CreateFunction(ctx, input)
		if err == nil {
			t.Errorf("%s was created", what)

			_, _ = client.DeleteFunction(ctx, &lambda.DeleteFunctionInput{FunctionName: input.FunctionName})

			continue
		}

		assertAPIErrorCode(t, err, "InvalidParameterValueException")
	}

	zipName, imageName := aws.String("test-package-zip"), aws.String("test-package-image")

	for _, input := range []*lambda.CreateFunctionInput{
		{FunctionName: zipName, Code: &types.FunctionCode{ZipFile: zip}},
		{FunctionName: imageName, PackageType: types.PackageTypeImage, Code: &types.FunctionCode{ImageUri: image}},
	} {
		input.Role = aws.String(lambdaRoleARN)

		if _, err := client.CreateFunction(ctx, input); err != nil {
			t.Fatal(err)
		}

		deleteLambdaFunctionAfter(t, client, *input.FunctionName)
	}

	_, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{FunctionName: zipName, ImageUri: image})
	assertAPIErrorCode(t, err, "InvalidParameterValueException")

	_, err = client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{FunctionName: imageName, ZipFile: zip})
	assertAPIErrorCode(t, err, "InvalidParameterValueException")

	_, err = client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: imageName, Runtime: types.RuntimeProvidedal2,
	})
	assertAPIErrorCode(t, err, "InvalidParameterValueException")
}

// GetFunction returns the key a zip package was uploaded with, until a package
// is uploaded without one.
func TestLambda_SourceKMSKeyArn(t *testing.T) {
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String("test-source-kms-key")
	key := "arn:aws:kms:us-east-1:000000000000:key/source"

	if _, err := client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: name,
		Role:         aws.String(lambdaRoleARN),
		Runtime:      types.RuntimeProvidedal2,
		Handler:      aws.String("bootstrap"),
		Code:         &types.FunctionCode{ZipFile: []byte("first"), SourceKMSKeyArn: aws.String(key)},
	}); err != nil {
		t.Fatal(err)
	}

	deleteLambdaFunctionAfter(t, client, *name)

	keyOfCode := func() string {
		got, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: name})
		if err != nil {
			t.Fatal(err)
		}

		return aws.ToString(got.Code.SourceKMSKeyArn)
	}

	if got := keyOfCode(); got != key {
		t.Errorf("SourceKMSKeyArn = %q, want %q", got, key)
	}

	if _, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{
		FunctionName: name, ZipFile: []byte("second"),
	}); err != nil {
		t.Fatal(err)
	}

	if got := keyOfCode(); got != "" {
		t.Errorf("SourceKMSKeyArn after an upload without one = %q, want none", got)
	}
}
