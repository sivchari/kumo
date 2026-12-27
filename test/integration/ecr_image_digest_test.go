//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/sivchari/golden"
)

func TestECR_PutImageDigest(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)

	_, err := repo.client.PutImage(t.Context(), &ecr.PutImageInput{
		RepositoryName: aws.String(repo.repository),
		ImageManifest:  aws.String(repo.manifest("first")),
		ImageTag:       aws.String("v1"),
		ImageDigest:    aws.String(repo.digest("second")),
	})
	result := map[string][]string{
		"digest of another manifest": {ecrErrorStatus(t, err)},
		"images after it":            repo.list(100),
	}

	if _, err := repo.client.PutImage(t.Context(), &ecr.PutImageInput{
		RepositoryName: aws.String(repo.repository),
		ImageManifest:  aws.String(repo.manifest("first")),
		ImageTag:       aws.String("v1"),
		ImageDigest:    aws.String(repo.digest("first")),
	}); err != nil {
		t.Fatal(err)
	}

	result["images after the matching digest"] = repo.list(100)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), result)
}
