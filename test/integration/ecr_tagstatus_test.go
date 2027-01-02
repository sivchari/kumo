//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/sivchari/golden"
)

// listByTagStatus returns every entry of ListImages under the filter, read in
// pages of one.
func (r *ecrImages) listByTagStatus(status types.TagStatus) []types.ImageIdentifier {
	ids := []types.ImageIdentifier{}
	paginator := ecr.NewListImagesPaginator(r.client, &ecr.ListImagesInput{
		RepositoryName: aws.String(r.repository), MaxResults: aws.Int32(1),
		Filter: &types.ListImagesFilter{TagStatus: status},
	})

	for pages := 0; paginator.HasMorePages() && pages < maxECRPages; pages++ {
		page, err := paginator.NextPage(r.t.Context())
		if err != nil {
			r.t.Fatal(err)
		}

		ids = append(ids, page.ImageIds...)
	}

	return ids
}

func (r *ecrImages) renderAll(ids []types.ImageIdentifier) []string {
	entries := []string{}
	for _, id := range ids {
		entries = append(entries, r.render(id))
	}

	return entries
}

func TestECR_ListImagesByTagStatus(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	repo.put("first", "v1")
	repo.put("first", "stable")
	repo.put("second", "latest")
	repo.put("third", "latest")

	untagged := repo.listByTagStatus(types.TagStatusUntagged)
	result := map[string][]string{
		"tagged":   repo.renderAll(repo.listByTagStatus(types.TagStatusTagged)),
		"untagged": repo.renderAll(untagged),
		"any":      repo.renderAll(repo.listByTagStatus(types.TagStatusAny)),
	}

	page, err := repo.client.ListImages(t.Context(), &ecr.ListImagesInput{
		RepositoryName: aws.String(repo.repository), MaxResults: aws.Int32(1),
		Filter: &types.ListImagesFilter{TagStatus: types.TagStatusTagged},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = repo.client.ListImages(t.Context(), &ecr.ListImagesInput{
		RepositoryName: aws.String(repo.repository), NextToken: page.NextToken,
		Filter: &types.ListImagesFilter{TagStatus: types.TagStatusUntagged},
	})
	result["token of another filter"] = []string{ecrErrorStatus(t, err)}

	_, err = repo.client.ListImages(t.Context(), &ecr.ListImagesInput{
		RepositoryName: aws.String(repo.repository),
		Filter:         &types.ListImagesFilter{TagStatus: "SOMETIMES"},
	})
	result["unknown tagStatus"] = []string{ecrErrorStatus(t, err)}

	// Cleaning up the untagged images must leave the tagged ones.
	if _, err := repo.client.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{
		RepositoryName: aws.String(repo.repository), ImageIds: untagged,
	}); err != nil {
		t.Fatal(err)
	}

	result["after deleting the untagged"] = repo.list(100)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), result)
}
