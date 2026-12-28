//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sivchari/golden"
)

// parameterNames returns the names of one page and whether another follows.
func parameterNames[T any](parameters []T, name func(T) *string, token *string) map[string]any {
	names := make([]string, 0, len(parameters))
	for _, parameter := range parameters {
		names = append(names, aws.ToString(name(parameter)))
	}

	return map[string]any{"names": names, "more": token != nil}
}

func TestSSM_NextToken(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()

	const path = "/zz-next-token"

	createPagingParameters(t, client, path, 4)

	filters := []types.ParameterStringFilter{
		{Key: aws.String("Name"), Option: aws.String("BeginsWith"), Values: []string{path + "/"}},
	}
	byPath := func(path string, token *string) (*ssm.GetParametersByPathOutput, error) {
		return client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
			Path:       aws.String(path),
			MaxResults: aws.Int32(2),
			NextToken:  token,
		})
	}
	describe := func(token *string) (*ssm.DescribeParametersOutput, error) {
		return client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
			ParameterFilters: filters,
			MaxResults:       aws.Int32(2),
			NextToken:        token,
		})
	}

	firstByPath, err := byPath(path, nil)
	if err != nil {
		t.Fatal(err)
	}

	secondByPath, err := byPath(path, firstByPath.NextToken)
	if err != nil {
		t.Fatal(err)
	}

	firstDescribed, err := describe(nil)
	if err != nil {
		t.Fatal(err)
	}

	secondDescribed, err := describe(firstDescribed.NextToken)
	if err != nil {
		t.Fatal(err)
	}

	_, brokenByPath := byPath(path, aws.String("not-a-token"))
	_, brokenDescribe := describe(aws.String("not-a-token"))
	_, otherPath := byPath(path+"-other", firstByPath.NextToken)
	_, fromDescribe := byPath(path, firstDescribed.NextToken)
	_, fromByPath := describe(firstByPath.NextToken)
	_, otherFilters := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		NextToken: firstDescribed.NextToken,
	})
	_, otherByPathFilters := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path:             aws.String(path),
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Type", "", "String")},
		MaxResults:       aws.Int32(2),
		NextToken:        firstByPath.NextToken,
	})

	byPathName := func(p types.Parameter) *string { return p.Name }
	describedName := func(p types.ParameterMetadata) *string { return p.Name }

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"byPathPages": []any{
			parameterNames(firstByPath.Parameters, byPathName, firstByPath.NextToken),
			parameterNames(secondByPath.Parameters, byPathName, secondByPath.NextToken),
		},
		"describePages": []any{
			parameterNames(firstDescribed.Parameters, describedName, firstDescribed.NextToken),
			parameterNames(secondDescribed.Parameters, describedName, secondDescribed.NextToken),
		},
		"brokenByPath":       pageSizeRefusalOf(t, brokenByPath),
		"brokenDescribe":     pageSizeRefusalOf(t, brokenDescribe),
		"tokenOfOtherPath":   pageSizeRefusalOf(t, otherPath),
		"tokenOfDescribe":    pageSizeRefusalOf(t, fromDescribe),
		"tokenOfByPath":      pageSizeRefusalOf(t, fromByPath),
		"tokenOfOtherFilter": pageSizeRefusalOf(t, otherFilters),
		"tokenOfNoFilter":    pageSizeRefusalOf(t, otherByPathFilters),
	})
}
