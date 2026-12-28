//go:build integration

package integration

import (
	"errors"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// ecrRequestOutcome returns "ok", or the code of the error.
func ecrRequestOutcome(t *testing.T, err error) string {
	t.Helper()

	if err == nil {
		return "ok"
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return apiErr.ErrorCode()
}

// What AWS refuses of BatchGetImage and BatchDeleteImage, and the most they take.
func TestECR_BatchImageConstraints(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)

	ids := func(count int) []types.ImageIdentifier {
		return slices.Repeat([]types.ImageIdentifier{{ImageTag: aws.String("absent")}}, count)
	}

	get := func(input ecr.BatchGetImageInput) string {
		input.RepositoryName = aws.String(repo.repository)
		_, err := repo.client.BatchGetImage(t.Context(), &input)

		return ecrRequestOutcome(t, err)
	}

	remove := func(count int) string {
		_, err := repo.client.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{
			RepositoryName: aws.String(repo.repository), ImageIds: ids(count),
		})

		return ecrRequestOutcome(t, err)
	}

	malformed, err := repo.client.BatchGetImage(t.Context(), &ecr.BatchGetImageInput{
		RepositoryName: aws.String(repo.repository),
		ImageIds:       []types.ImageIdentifier{{ImageDigest: aws.String("sha256:xyz")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	mediaTypes := slices.Repeat([]string{"application/vnd.oci.image.manifest.v1+json"}, 101)

	golden.New(t).Assert(t.Name(), map[string]any{
		"get 0 imageIds":             get(ecr.BatchGetImageInput{ImageIds: ids(0)}),
		"get 100 imageIds":           get(ecr.BatchGetImageInput{ImageIds: ids(100)}),
		"get 101 imageIds":           get(ecr.BatchGetImageInput{ImageIds: ids(101)}),
		"get 101 acceptedMediaTypes": get(ecr.BatchGetImageInput{ImageIds: ids(1), AcceptedMediaTypes: mediaTypes}),
		"delete 0 imageIds":          remove(0),
		"delete 100 imageIds":        remove(100),
		"delete 101 imageIds":        remove(101),
		"malformed digest":           malformed.Failures[0].FailureCode,
	})
}
