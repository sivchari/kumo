//go:build integration

package integration

import (
	"context"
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

// createFilterParameters creates parameters that differ in type, KMS key,
// depth and tags, and deletes them when the test ends.
func createFilterParameters(t *testing.T, client *ssm.Client) {
	t.Helper()

	for _, input := range []*ssm.PutParameterInput{
		{Name: aws.String(ssmFilterHost), Type: types.ParameterTypeString},
		{Name: aws.String(ssmFilterPassword), Type: types.ParameterTypeSecureString},
		{Name: aws.String(ssmFilterRole), Type: types.ParameterTypeSecureString, KeyId: aws.String("alias/zz-filter")},
	} {
		input.Value = aws.String("v")

		if _, err := client.PutParameter(t.Context(), input); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: input.Name})
		})
	}

	if _, err := client.AddTagsToResource(t.Context(), &ssm.AddTagsToResourceInput{
		ResourceType: types.ResourceTypeForTaggingParameter,
		ResourceId:   aws.String(ssmFilterRole),
		Tags:         []types.Tag{{Key: aws.String("zz-team"), Value: aws.String("platform")}},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSSM_PutParameter_Tags(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := aws.String("/zz-put-tags")

	if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
		Name:  name,
		Value: aws.String("v"),
		Type:  types.ParameterTypeString,
		Tags:  []types.Tag{{Key: aws.String("zz-owner"), Value: aws.String("sre")}},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: name})
	})

	tags, err := client.ListTagsForResource(ctx, &ssm.ListTagsForResourceInput{
		ResourceType: types.ResourceTypeForTaggingParameter,
		ResourceId:   name,
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("tag:zz-owner", "", "sre")},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"tags":   tags.TagList,
		"listed": parameterNames(out.Parameters, func(p types.ParameterMetadata) *string { return p.Name }, out.NextToken),
	})
}

// ssmFilter builds a filter, without an option when option is empty.
func ssmFilter(key, option string, values ...string) types.ParameterStringFilter {
	filter := types.ParameterStringFilter{Key: aws.String(key), Values: values}
	if option != "" {
		filter.Option = aws.String(option)
	}

	return filter
}

func TestSSM_ParameterFilters(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()

	createFilterParameters(t, client)

	underPath := ssmFilter("Path", "Recursive", ssmFilterPath)
	got := map[string]any{}

	for label, filters := range map[string][]types.ParameterStringFilter{
		"oneLevel":  {ssmFilter("Path", "", ssmFilterPath)},
		"recursive": {underPath},
		"type":      {underPath, ssmFilter("Type", "", "SecureString")},
		"keyID":     {underPath, ssmFilter("KeyId", "", "alias/zz-filter")},
		"tag":       {ssmFilter("tag:zz-team", "", "platform")},
	} {
		out, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{ParameterFilters: filters})
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}

		keys := make([]string, 0, len(out.Parameters))
		for _, p := range out.Parameters {
			keys = append(keys, aws.ToString(p.Name)+" "+aws.ToString(p.KeyId))
		}

		got["describe_"+label] = keys
	}

	byPath, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path:             aws.String(ssmFilterPath),
		Recursive:        aws.Bool(true),
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Type", "", "String")},
	})
	if err != nil {
		t.Fatal(err)
	}

	got["byPath_type"] = parameterNames(byPath.Parameters, func(p types.Parameter) *string { return p.Name }, byPath.NextToken)

	_, err = client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Label", "", "current")},
	})
	got["refusal_key"] = apiErrorOf(t, err)

	_, err = client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Type", "Contains", "String")},
	})
	got["refusal_option"] = apiErrorOf(t, err)

	_, err = client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
		Path:             aws.String(ssmFilterPath),
		ParameterFilters: []types.ParameterStringFilter{ssmFilter("Name", "", ssmFilterRole)},
	})
	got["refusal_byPath_key"] = apiErrorOf(t, err)

	golden.New(t).Assert(t.Name(), got)
}
