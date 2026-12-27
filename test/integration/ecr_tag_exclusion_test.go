//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/sivchari/golden"
)

// ecrExclusionResult is what a repository with exclusion filters reports and
// how it treats a tag that moves.
type ecrExclusionResult struct {
	Created   []string
	Described []string
	Moves     map[string]string
}

// moveTags creates a repository with the setting and filters, then moves each
// tag from one image to another.
func moveTags(t *testing.T, mutability types.ImageTagMutability, filters, tags []string) ecrExclusionResult {
	t.Helper()

	client := newECRClient(t)
	name := uniqueName("test-tag-exclusion")
	input := &ecr.CreateRepositoryInput{RepositoryName: aws.String(name), ImageTagMutability: mutability}

	for _, filter := range filters {
		input.ImageTagMutabilityExclusionFilters = append(input.ImageTagMutabilityExclusionFilters,
			types.ImageTagMutabilityExclusionFilter{
				Filter: aws.String(filter), FilterType: types.ImageTagMutabilityExclusionFilterTypeWildcard,
			})
	}

	created, err := client.CreateRepository(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRepository(context.Background(), &ecr.DeleteRepositoryInput{
			RepositoryName: aws.String(name), Force: true,
		})
	})

	described, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{name},
	})
	if err != nil {
		t.Fatal(err)
	}

	repo := &ecrImages{t: t, client: client, repository: name, names: map[string]string{}}
	result := ecrExclusionResult{
		Created:   renderMutability(created.Repository),
		Described: renderMutability(&described.Repositories[0]),
		Moves:     map[string]string{},
	}

	for _, tag := range tags {
		repo.put("first "+tag, tag)
		result.Moves[tag] = repo.put("second "+tag, tag)
	}

	return result
}

func renderMutability(repository *types.Repository) []string {
	rendered := []string{string(repository.ImageTagMutability)}
	for _, filter := range repository.ImageTagMutabilityExclusionFilters {
		rendered = append(rendered, string(filter.FilterType)+" "+aws.ToString(filter.Filter))
	}

	return rendered
}

func TestECR_ImageTagExclusionFilters(t *testing.T) {
	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]ecrExclusionResult{
		"immutable except": moveTags(t, types.ImageTagMutabilityImmutableWithExclusion,
			[]string{"dev-*", "latest"}, []string{"dev-1", "latest", "v1", "latest-1", "my-dev-1"}),
		"mutable except": moveTags(t, types.ImageTagMutabilityMutableWithExclusion,
			[]string{"release*", "v*-final"}, []string{"release", "release-1", "v1-final", "v1-rc", "latest"}),
	})
}
