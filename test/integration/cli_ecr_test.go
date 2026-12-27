//go:build integration

package integration

import (
	"testing"

	"github.com/sivchari/golden"
)

func TestCLI_ECR_DescribeImages(t *testing.T) {
	repo := newDescribedImages(t, newECRClient(t))

	out := runCLI(t, "ecr", "describe-images", "--repository-name", repo.repository,
		"--image-ids", "imageTag=v1", "--filter", "tagStatus=TAGGED")
	golden.New(t, golden.WithIgnoreFields("ImagePushedAt", "RegistryId", "RepositoryName", "ResultMetadata")).
		Assert(t.Name(), out)
}
