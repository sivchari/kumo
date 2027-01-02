//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/sivchari/golden"
)

// ecrMutabilityStep is what one change of the setting reports, what the
// repository shows after it, and whether the tags then move.
type ecrMutabilityStep struct {
	Answered  []string
	Described []string
	Moves     map[string]string
}

func TestECR_PutImageTagMutability(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	wildcard := types.ImageTagMutabilityExclusionFilterTypeWildcard

	change := func(mutability types.ImageTagMutability, image string, filters ...string) ecrMutabilityStep {
		t.Helper()

		input := &ecr.PutImageTagMutabilityInput{
			RepositoryName: aws.String(repo.repository), ImageTagMutability: mutability,
		}
		if len(filters) > 0 {
			input.ImageTagMutabilityExclusionFilters = exclusionFilters(wildcard, filters...)
		}

		out, err := repo.client.PutImageTagMutability(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		described, err := repo.client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
			RepositoryNames: []string{repo.repository},
		})
		if err != nil {
			t.Fatal(err)
		}

		if aws.ToString(out.RepositoryName) != repo.repository ||
			aws.ToString(out.RegistryId) != aws.ToString(described.Repositories[0].RegistryId) {
			t.Errorf("answered for %q of %q", aws.ToString(out.RepositoryName), aws.ToString(out.RegistryId))
		}

		return ecrMutabilityStep{
			Answered: renderMutability(&types.Repository{
				ImageTagMutability:                 out.ImageTagMutability,
				ImageTagMutabilityExclusionFilters: out.ImageTagMutabilityExclusionFilters,
			}),
			Described: renderMutability(&described.Repositories[0]),
			Moves: map[string]string{
				"dev-1": repo.put(image, "dev-1"),
				"v1":    repo.put(image, "v1"),
			},
		}
	}

	repo.put("first", "dev-1")
	repo.put("first", "v1")

	result := map[string]ecrMutabilityStep{
		"1 immutable":              change(types.ImageTagMutabilityImmutable, "second"),
		"2 immutable except dev-*": change(types.ImageTagMutabilityImmutableWithExclusion, "third", "dev-*"),
		"3 mutable":                change(types.ImageTagMutabilityMutable, "fourth"),
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), result)
}

// The create call checks its settings in the same way, so one refusal shows
// that this operation checks them too.
func TestECR_PutImageTagMutabilityErrors(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)

	_, invalid := repo.client.PutImageTagMutability(t.Context(), &ecr.PutImageTagMutabilityInput{
		RepositoryName:     aws.String(repo.repository),
		ImageTagMutability: types.ImageTagMutabilityImmutableWithExclusion,
	})

	golden.New(t).Assert(t.Name(), map[string]string{
		"exclusion without filters": ecrErrorStatus(t, invalid),
	})
}
