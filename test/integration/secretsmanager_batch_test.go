//go:build integration

package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/sivchari/golden"
)

// smBatchEntry is one retrieved secret of a BatchGetSecretValue call.
type smBatchEntry struct {
	Name          string
	SecretString  string
	VersionStages []string
}

// smBatchError is one per-secret failure of a BatchGetSecretValue call.
type smBatchError struct {
	SecretID  string
	ErrorCode string
}

// smBatchView flattens a BatchGetSecretValue response into stable goldens.
type smBatchView struct {
	Values []smBatchEntry
	Errors []smBatchError
}

func smBatchViewOf(out *secretsmanager.BatchGetSecretValueOutput) smBatchView {
	view := smBatchView{Values: []smBatchEntry{}, Errors: []smBatchError{}}

	for _, v := range out.SecretValues {
		view.Values = append(view.Values, smBatchEntry{
			Name: aws.ToString(v.Name), SecretString: aws.ToString(v.SecretString), VersionStages: v.VersionStages,
		})
	}

	for _, e := range out.Errors {
		view.Errors = append(view.Errors, smBatchError{SecretID: aws.ToString(e.SecretId), ErrorCode: aws.ToString(e.ErrorCode)})
	}

	return view
}

func TestSecretsManager_BatchGetSecretValue_SecretIdList(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	smCreateSecret(t, client, "sm-batch-a", "alpha")
	smCreateSecret(t, client, "sm-batch-b", "bravo")
	smPutValue(t, client, "sm-batch-b", "bravo-2")

	// A secret with no value and one in its recovery window fail individually.
	if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{Name: aws.String("sm-batch-empty")}); err != nil {
		t.Fatal(err)
	}

	smCleanup(t, client, "sm-batch-empty")
	smCreateSecret(t, client, "sm-batch-doomed", "gone")

	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String("sm-batch-doomed"), RecoveryWindowInDays: aws.Int64(7)}); err != nil {
		t.Fatal(err)
	}

	out, err := client.BatchGetSecretValue(ctx, &secretsmanager.BatchGetSecretValueInput{
		SecretIdList: []string{"sm-batch-a", "sm-batch-b", "sm-batch-missing", "sm-batch-empty", "sm-batch-doomed"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), smBatchViewOf(out))

	for _, e := range out.Errors {
		if aws.ToString(e.Message) == "" {
			t.Errorf("error entry for %s has no Message", aws.ToString(e.SecretId))
		}
	}

	for _, v := range out.SecretValues {
		if aws.ToString(v.ARN) == "" || aws.ToString(v.VersionId) == "" || v.CreatedDate == nil {
			t.Errorf("secret %s is missing ARN, VersionId or CreatedDate", aws.ToString(v.Name))
		}
	}
}

func TestSecretsManager_BatchGetSecretValue_Filters(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	for _, name := range []string{"sm-batchf/a", "sm-batchf/b", "sm-batchf/c"} {
		smCreateSecret(t, client, name, "value-"+name[len("sm-batchf/"):])
	}

	smCreateSecret(t, client, "sm-batchf-other", "other")

	filters := []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{"sm-batchf/"}}}

	var (
		pages [][]string
		token *string
	)

	for {
		out, err := client.BatchGetSecretValue(ctx, &secretsmanager.BatchGetSecretValueInput{
			Filters: filters, MaxResults: aws.Int32(2), NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		var names []string
		for _, v := range out.SecretValues {
			names = append(names, aws.ToString(v.Name)+"="+aws.ToString(v.SecretString))
		}

		slices.Sort(names)

		pages = append(pages, names)

		if out.NextToken == nil {
			break
		}

		token = out.NextToken
	}

	golden.New(t).Assert(t.Name()+"_pages", pages)

	// Without MaxResults every match comes back in one response.
	all, err := client.BatchGetSecretValue(ctx, &secretsmanager.BatchGetSecretValueInput{Filters: filters})
	if err != nil {
		t.Fatal(err)
	}

	if len(all.SecretValues) != 3 || all.NextToken != nil {
		t.Errorf("unpaged filter returned %d secrets and token %v, want 3 and none", len(all.SecretValues), all.NextToken)
	}
}

func TestSecretsManager_BatchGetSecretValue_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	smCreateSecret(t, client, "sm-batch-errors", "value")

	ids := make([]string, 21)
	for i := range ids {
		ids[i] = "sm-batch-errors"
	}

	filters := []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{"sm-batch-errors"}}}

	tests := []struct {
		name  string
		input secretsmanager.BatchGetSecretValueInput
	}{
		{"neither_filters_nor_ids", secretsmanager.BatchGetSecretValueInput{}},
		{"both_filters_and_ids", secretsmanager.BatchGetSecretValueInput{Filters: filters, SecretIdList: []string{"sm-batch-errors"}}},
		{"too_many_ids", secretsmanager.BatchGetSecretValueInput{SecretIdList: ids}},
		{"max_results_with_ids", secretsmanager.BatchGetSecretValueInput{SecretIdList: []string{"sm-batch-errors"}, MaxResults: aws.Int32(5)}},
		{"max_results_too_large", secretsmanager.BatchGetSecretValueInput{Filters: filters, MaxResults: aws.Int32(21)}},
		{"invalid_next_token", secretsmanager.BatchGetSecretValueInput{Filters: filters, NextToken: aws.String("not-a-token")}},
		{"invalid_filter_value", secretsmanager.BatchGetSecretValueInput{Filters: []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{"a;b"}}}}},
	}

	for _, tt := range tests {
		_, err := client.BatchGetSecretValue(ctx, &tt.input)
		golden.New(t).Assert(t.Name()+"_"+tt.name, smErrorOf(t, err))
	}
}

func TestSecretsManager_ListSecrets_Filters(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	for _, s := range []struct{ name, description, team string }{
		{"sm-filter/prod/db", "Primary database", "payments"},
		{"sm-filter/prod/api", "Public API key", "platform"},
		{"sm-filter/dev/db", "Scratch database", "payments"},
	} {
		if _, err := client.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
			Name:         aws.String(s.name),
			Description:  aws.String(s.description),
			SecretString: aws.String("value"),
			Tags:         []types.Tag{{Key: aws.String("team"), Value: aws.String(s.team)}},
		}); err != nil {
			t.Fatal(err)
		}

		smCleanup(t, client, s.name)
	}

	// Every query also scopes itself to this test's secrets with a name prefix.
	scope := types.Filter{Key: types.FilterNameStringTypeName, Values: []string{"sm-filter/"}}

	tests := []struct {
		name    string
		filters []types.Filter
	}{
		{"name_prefix", []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{"sm-filter/prod"}}}},
		{"name_negated", []types.Filter{scope, {Key: types.FilterNameStringTypeName, Values: []string{"!sm-filter/prod"}}}},
		{"description_ignores_case", []types.Filter{scope, {Key: types.FilterNameStringTypeDescription, Values: []string{"primary"}}}},
		{"tag_key", []types.Filter{scope, {Key: types.FilterNameStringTypeTagKey, Values: []string{"tea"}}}},
		{"tag_value", []types.Filter{scope, {Key: types.FilterNameStringTypeTagValue, Values: []string{"payments"}}}},
		{"alternatives", []types.Filter{scope, {Key: types.FilterNameStringTypeTagValue, Values: []string{"platform", "payments"}}}},
		{"all_words", []types.Filter{scope, {Key: types.FilterNameStringTypeAll, Values: []string{"database payments"}}}},
		{"filters_are_anded", []types.Filter{scope, {Key: types.FilterNameStringTypeTagValue, Values: []string{"payments"}}, {Key: types.FilterNameStringTypeDescription, Values: []string{"scratch"}}}},
	}

	for _, tt := range tests {
		out, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{Filters: tt.filters})
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		var names []string
		for _, s := range out.SecretList {
			names = append(names, aws.ToString(s.Name))
		}

		slices.Sort(names)

		golden.New(t).Assert(t.Name()+"_"+tt.name, names)
	}
}

func TestSecretsManager_ListSecrets_SortAndPage(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	for _, name := range []string{"sm-sort/b", "sm-sort/c", "sm-sort/a"} {
		smCreateSecret(t, client, name, "value")
	}

	scope := []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{"sm-sort/"}}}

	pageThrough := func(sortBy types.SortByType, order types.SortOrderType) [][]string {
		var (
			pages [][]string
			token *string
		)

		for {
			out, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
				Filters: scope, SortBy: sortBy, SortOrder: order, MaxResults: aws.Int32(2), NextToken: token,
			})
			if err != nil {
				t.Fatal(err)
			}

			var names []string
			for _, s := range out.SecretList {
				names = append(names, aws.ToString(s.Name))
			}

			pages = append(pages, names)

			if out.NextToken == nil {
				return pages
			}

			token = out.NextToken
		}
	}

	golden.New(t).Assert(t.Name()+"_name_asc", pageThrough(types.SortByTypeName, types.SortOrderTypeAsc))
	golden.New(t).Assert(t.Name()+"_name_desc", pageThrough(types.SortByTypeName, types.SortOrderTypeDesc))
	golden.New(t).Assert(t.Name()+"_created_date", pageThrough(types.SortByTypeCreatedDate, types.SortOrderTypeAsc))
}

func TestSecretsManager_ListSecrets_Errors(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	_, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{NextToken: aws.String("not-a-token")})
	golden.New(t).Assert(t.Name()+"_invalid_next_token", smErrorOf(t, err))

	_, err = client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{MaxResults: aws.Int32(101)})
	golden.New(t).Assert(t.Name()+"_max_results_too_large", smErrorOf(t, err))

	_, err = client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
		Filters: []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{strings.Repeat("a", 513)}}},
	})
	golden.New(t).Assert(t.Name()+"_filter_value_too_long", smErrorOf(t, err))
}
