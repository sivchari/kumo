//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func exclusionFilters(filterType types.ImageTagMutabilityExclusionFilterType, filters ...string) []types.ImageTagMutabilityExclusionFilter {
	out := []types.ImageTagMutabilityExclusionFilter{}
	for _, filter := range filters {
		out = append(out, types.ImageTagMutabilityExclusionFilter{Filter: aws.String(filter), FilterType: filterType})
	}

	return out
}

func TestECR_CreateRepositoryMutabilityValidation(t *testing.T) {
	client := newECRClient(t)
	const wildcard = types.ImageTagMutabilityExclusionFilterTypeWildcard
	excluded := types.ImageTagMutabilityImmutableWithExclusion

	cases := map[string]struct {
		mutability types.ImageTagMutability
		filters    []types.ImageTagMutabilityExclusionFilter
	}{
		"unknown setting":               {mutability: "SOMETIMES"},
		"exclusion without filters":     {mutability: excluded},
		"filters with IMMUTABLE":        {types.ImageTagMutabilityImmutable, exclusionFilters(wildcard, "dev-*")},
		"filters without a setting":     {filters: exclusionFilters(wildcard, "dev-*")},
		"five filters":                  {excluded, exclusionFilters(wildcard, "a", "b", "c", "d", "e")},
		"six filters":                   {excluded, exclusionFilters(wildcard, "a", "b", "c", "d", "e", "f")},
		"empty filter":                  {excluded, exclusionFilters(wildcard, "")},
		"filter of 128 characters":      {excluded, exclusionFilters(wildcard, strings.Repeat("a", 128))},
		"filter of 129 characters":      {excluded, exclusionFilters(wildcard, strings.Repeat("a", 129))},
		"filter with a bad character":   {excluded, exclusionFilters(wildcard, "dev-?")},
		"filter of a version":           {excluded, exclusionFilters(wildcard, "v1.2_RC-*")},
		"filter of an unknown type":     {excluded, exclusionFilters("REGEX", "dev-*")},
		"one bad filter among the good": {excluded, exclusionFilters(wildcard, "dev-*", "a/b")},
	}

	result := map[string]string{}

	for name, tc := range cases {
		repository := uniqueName("test-mutability")
		_, err := client.CreateRepository(t.Context(), &ecr.CreateRepositoryInput{
			RepositoryName: aws.String(repository), ImageTagMutability: tc.mutability,
			ImageTagMutabilityExclusionFilters: tc.filters,
		})

		var apiErr smithy.APIError

		switch {
		case err == nil:
			result[name] = "created"

			t.Cleanup(func() {
				_, _ = client.DeleteRepository(context.Background(), &ecr.DeleteRepositoryInput{
					RepositoryName: aws.String(repository),
				})
			})
		case errors.As(err, &apiErr):
			result[name] = ecrErrorStatus(t, err)
		default:
			t.Fatal(err)
		}
	}

	golden.New(t).Assert(t.Name(), result)
}
