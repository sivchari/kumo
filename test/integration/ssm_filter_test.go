//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sivchari/golden"
)

const (
	ssmFilterPath     = "/zz-filter"
	ssmFilterHost     = ssmFilterPath + "/db/host"
	ssmFilterPassword = ssmFilterPath + "/db/password"
	ssmFilterRole     = ssmFilterPath + "/role"
)

// ssmFilter builds a filter, without an option when option is empty.
func ssmFilter(key, option string, values ...string) types.ParameterStringFilter {
	filter := types.ParameterStringFilter{Key: aws.String(key), Values: values}
	if option != "" {
		filter.Option = aws.String(option)
	}

	return filter
}

// TestSSM_ParameterFilters checks that both listings apply the filters of a
// request. TestDescribeParameters_Filters covers what each one matches.
func TestSSM_ParameterFilters(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()

	for _, input := range []*ssm.PutParameterInput{
		{Name: aws.String(ssmFilterHost), Type: types.ParameterTypeString},
		{Name: aws.String(ssmFilterPassword), Type: types.ParameterTypeSecureString},
		{Name: aws.String(ssmFilterRole), Type: types.ParameterTypeSecureString},
	} {
		input.Value = aws.String("v")

		if _, err := client.PutParameter(ctx, input); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: input.Name})
		})
	}

	described, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{ParameterFilters: []types.ParameterStringFilter{
		ssmFilter("Path", "Recursive", ssmFilterPath+"/db"), ssmFilter("Type", "", "SecureString"),
	}})
	if err != nil {
		t.Fatal(err)
	}

	byPath, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path:             aws.String(ssmFilterPath),
		Recursive:        aws.Bool(true),
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Type", "", "String")},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]any{
		"described": parameterNames(described.Parameters, func(p types.ParameterMetadata) *string { return p.Name }, described.NextToken),
		"byPath":    parameterNames(byPath.Parameters, func(p types.Parameter) *string { return p.Name }, byPath.NextToken),
	}

	_, err = client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Label", "", "current")},
	})
	got["refusal_key"] = apiErrorOf(t, err)

	_, err = client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path:             aws.String(ssmFilterPath),
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Name", "", ssmFilterRole)},
	})
	got["refusal_byPath_key"] = apiErrorOf(t, err)

	// A filter key is at most 132 characters, "tag:" included.
	_, err = client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("tag:"+strings.Repeat("k", 129), "", "v")},
	})
	got["refusal_long_key"] = apiErrorOf(t, err)

	golden.New(t).Assert(t.Name(), got)
}
