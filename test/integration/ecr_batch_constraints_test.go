//go:build integration

package integration

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// ecrRequestOutcome returns "ok", or the code and message of the error.
func ecrRequestOutcome(t *testing.T, err error) string {
	t.Helper()

	if err == nil {
		return "ok"
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return apiErr.ErrorCode() + ": " + apiErr.ErrorMessage()
}

func TestECR_InvalidImageDigest(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	repo.put("first", "v1")

	digests := []string{"abc", "sha256:", ":abc", "sha256:xyz", "sha256:abc def", "sha256:" + strings.Repeat("0", 64)}

	ids := make([]types.ImageIdentifier, 0, len(digests)+1)
	for _, digest := range digests {
		ids = append(ids, types.ImageIdentifier{ImageDigest: aws.String(digest)})
	}

	// A digest that cannot be read fails even beside a tag that exists.
	ids = append(ids, types.ImageIdentifier{ImageDigest: aws.String("latest"), ImageTag: aws.String("v1")})

	failures := func(list []types.ImageFailure) []string {
		out := []string{}
		for _, failure := range list {
			out = append(out, aws.ToString(failure.ImageId.ImageDigest)+" "+aws.ToString(failure.ImageId.ImageTag)+
				" "+string(failure.FailureCode)+": "+aws.ToString(failure.FailureReason))
		}

		return out
	}

	got, err := repo.client.BatchGetImage(t.Context(), &ecr.BatchGetImageInput{
		RepositoryName: aws.String(repo.repository), ImageIds: ids,
	})
	if err != nil {
		t.Fatal(err)
	}

	deleted, err := repo.client.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{
		RepositoryName: aws.String(repo.repository), ImageIds: ids,
	})
	if err != nil {
		t.Fatal(err)
	}

	removed := []string{}
	for _, id := range deleted.ImageIds {
		removed = append(removed, repo.render(id))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"get failures":    failures(got.Failures),
		"delete failures": failures(deleted.Failures),
		"deleted":         removed,
		"left in place":   repo.list(100),
	})
}

func TestECR_BatchImageRequestLimits(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	repo.put("first", "v1")

	ids := func(count int) []types.ImageIdentifier {
		return slices.Repeat([]types.ImageIdentifier{{ImageTag: aws.String("absent")}}, count)
	}

	get := func(imageIDs []types.ImageIdentifier, accepted []string) string {
		_, err := repo.client.BatchGetImage(t.Context(), &ecr.BatchGetImageInput{
			RepositoryName: aws.String(repo.repository), ImageIds: imageIDs, AcceptedMediaTypes: accepted,
		})

		return ecrRequestOutcome(t, err)
	}

	remove := func(imageIDs []types.ImageIdentifier) string {
		_, err := repo.client.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{
			RepositoryName: aws.String(repo.repository), ImageIds: imageIDs,
		})

		return ecrRequestOutcome(t, err)
	}

	mediaTypes := func(count int) []string {
		return slices.Repeat([]string{"application/vnd.oci.image.manifest.v1+json"}, count)
	}

	// A media type that the manifest does not have leaves it as it was pushed.
	other, err := repo.client.BatchGetImage(t.Context(), &ecr.BatchGetImageInput{
		RepositoryName:     aws.String(repo.repository),
		ImageIds:           []types.ImageIdentifier{{ImageTag: aws.String("v1")}},
		AcceptedMediaTypes: []string{"application/vnd.docker.distribution.manifest.v1+json"},
	})
	if err != nil {
		t.Fatal(err)
	}

	returned := []string{}
	for _, image := range other.Images {
		returned = append(returned, aws.ToString(image.ImageManifest))
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"get 0 imageIds":             get(ids(0), nil),
		"get 100 imageIds":           get(ids(100), nil),
		"get 101 imageIds":           get(ids(101), nil),
		"delete 0 imageIds":          remove(ids(0)),
		"delete 100 imageIds":        remove(ids(100)),
		"delete 101 imageIds":        remove(ids(101)),
		"get 0 acceptedMediaTypes":   get(ids(1), mediaTypes(0)),
		"get 100 acceptedMediaTypes": get(ids(1), mediaTypes(100)),
		"get 101 acceptedMediaTypes": get(ids(1), mediaTypes(101)),
		"manifests of another type":  returned,
	})
}
