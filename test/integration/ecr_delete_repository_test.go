//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/sivchari/golden"
)

func TestECR_DeleteRepositoryWithImages(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	repo.put("first", "v1")

	_, err := repo.client.DeleteRepository(t.Context(), &ecr.DeleteRepositoryInput{
		RepositoryName: aws.String(repo.repository),
	})
	result := map[string][]string{
		"delete":          {ecrErrorStatus(t, err)},
		"images after it": repo.list(100),
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), result)
}
