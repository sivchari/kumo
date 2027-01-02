//go:build integration

package integration

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// A NextToken resumes after what its page ended with, whatever has left the
// listing since.
func TestSecretsManager_PageTokensAfterDeletion(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()
	scope := []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{"sm-pages/"}}}

	for _, name := range []string{"sm-pages/a", "sm-pages/b", "sm-pages/c", "sm-pages/d", "sm-pages/e"} {
		smCreateSecret(t, client, name, "value")
	}

	remove := func(names ...string) {
		t.Helper()

		for _, name := range names {
			if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
				SecretId: aws.String(name), ForceDeleteWithoutRecovery: aws.Bool(true),
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	list := func(order types.SortOrderType, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{
			Filters: scope, SortBy: types.SortByTypeName, SortOrder: order, MaxResults: aws.Int32(2), NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		var names []string
		for _, s := range out.SecretList {
			names = append(names, aws.ToString(s.Name))
		}

		return names, out.NextToken
	}
	batch := func(token *string) ([]string, *string) {
		t.Helper()

		out, err := client.BatchGetSecretValue(ctx, &secretsmanager.BatchGetSecretValueInput{
			Filters: scope, MaxResults: aws.Int32(2), NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		var names []string
		for _, s := range out.SecretValues {
			names = append(names, aws.ToString(s.Name))
		}

		slices.Sort(names)

		return names, out.NextToken
	}

	_, descending := list(types.SortOrderTypeDesc, nil)
	// Without MaxResults a few secrets are one page.
	whole, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{Filters: scope})
	if err != nil {
		t.Fatal(err)
	}

	if len(whole.SecretList) != 5 || whole.NextToken != nil {
		t.Errorf("without MaxResults: %d secrets, next token %q", len(whole.SecretList), aws.ToString(whole.NextToken))
	}

	first, ascending := list(types.SortOrderTypeAsc, nil)
	_, batched := batch(nil)

	// Both ends of the first ascending page leave, the one its token follows
	// included.
	remove(first...)

	pages := map[string][]string{}
	pages["ascending"], _ = list(types.SortOrderTypeAsc, ascending)
	pages["descending"], _ = list(types.SortOrderTypeDesc, descending)
	pages["batch"], _ = batch(batched)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_secrets", pages)

	// A version that loses its last label leaves the listing of versions.
	name := "sm-pages-versions"
	aliases := map[string]string{smCreateSecret(t, client, name, "one"): "v1"}
	second := smPutValue(t, client, name, "two", "two")
	aliases[second] = "v2"
	aliases[smPutValue(t, client, name, "three", "three")] = "v3"
	aliases[smPutValue(t, client, name, "four", "four")] = "v4"

	versions := func(token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListSecretVersionIds(ctx, &secretsmanager.ListSecretVersionIdsInput{
			SecretId: aws.String(name), MaxResults: aws.Int32(2), NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		var page []string
		for _, v := range out.Versions {
			page = append(page, aliases[aws.ToString(v.VersionId)])
		}

		return page, out.NextToken
	}

	_, token := versions(nil)

	if _, err := client.UpdateSecretVersionStage(ctx, &secretsmanager.UpdateSecretVersionStageInput{
		SecretId: aws.String(name), VersionStage: aws.String("two"), RemoveFromVersionId: aws.String(second),
	}); err != nil {
		t.Fatal(err)
	}

	next, _ := versions(token)
	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_versions", next)
}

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

	// A batch read is an access like any other.
	read, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String("sm-batch-a")})
	if err != nil {
		t.Fatal(err)
	}

	if read.LastAccessedDate == nil {
		t.Error("LastAccessedDate is unset after BatchGetSecretValue")
	}

	if _, err := client.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{SecretId: aws.String("sm-batch-a"), SecretBinary: []byte{0x01}}); err != nil {
		t.Fatal(err)
	}

	binary, err := client.BatchGetSecretValue(ctx, &secretsmanager.BatchGetSecretValueInput{SecretIdList: []string{"sm-batch-a"}})
	if err != nil {
		t.Fatal(err)
	}

	if len(binary.SecretValues) != 1 || !slices.Equal(binary.SecretValues[0].SecretBinary, []byte{0x01}) {
		t.Errorf("binary value = %+v", binary.SecretValues)
	}
}

func TestSecretsManager_BatchGetSecretValue_Filters(t *testing.T) {
	client := newSecretsManagerClient(t)
	ctx := t.Context()

	for _, name := range []string{"sm-batchf/a", "sm-batchf/b", "sm-batchf/c"} {
		smCreateSecret(t, client, name, "value-"+name[len("sm-batchf/"):])
	}

	smCreateSecret(t, client, "sm-batchf-other", "other")

	// A secret in its recovery window matches no filter.
	smCreateSecret(t, client, "sm-batchf/deleted", "gone")

	if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: aws.String("sm-batchf/deleted"), RecoveryWindowInDays: aws.Int64(7)}); err != nil {
		t.Fatal(err)
	}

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

	if len(all.SecretValues) != 3 || len(all.Errors) != 0 || all.NextToken != nil {
		t.Errorf("unpaged filter returned %d secrets, %d errors and token %v, want 3, none and none",
			len(all.SecretValues), len(all.Errors), all.NextToken)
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

	// Every filter has to match. TestMatchesFilter covers what each one matches.
	out, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{Filters: []types.Filter{
		{Key: types.FilterNameStringTypeName, Values: []string{"sm-filter/"}},
		{Key: types.FilterNameStringTypeTagValue, Values: []string{"payments"}},
		{Key: types.FilterNameStringTypeDescription, Values: []string{"scratch"}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, s := range out.SecretList {
		names = append(names, aws.ToString(s.Name))
	}

	golden.New(t).Assert(t.Name()+"_filters_are_anded", names)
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

	// Changing b and reading a, then c, give each date an order of its own.
	if _, err := client.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{
		SecretId: aws.String("sm-sort/b"), Description: aws.String("changed"),
	}); err != nil {
		t.Fatal(err)
	}

	smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String("sm-sort/a")})
	smValue(t, client, &secretsmanager.GetSecretValueInput{SecretId: aws.String("sm-sort/c")})

	// The order is what is asserted, so it is not ignored.
	ordered := golden.New(t, golden.WithIgnoreOrder(false))
	ordered.Assert(t.Name()+"_default", pageThrough("", ""))
	ordered.Assert(t.Name()+"_name_asc", pageThrough(types.SortByTypeName, types.SortOrderTypeAsc))
	ordered.Assert(t.Name()+"_name_desc", pageThrough(types.SortByTypeName, types.SortOrderTypeDesc))
	ordered.Assert(t.Name()+"_last_changed_date", pageThrough(types.SortByTypeLastChangedDate, types.SortOrderTypeAsc))
	ordered.Assert(t.Name()+"_last_accessed_date", pageThrough(types.SortByTypeLastAccessedDate, types.SortOrderTypeAsc))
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

	for label, in := range map[string]*secretsmanager.ListSecretsInput{
		"sort_by":               {SortBy: "size"},
		"sort_order":            {SortOrder: "up"},
		"filter_key":            {Filters: []types.Filter{{Key: "arn", Values: []string{"x"}}}},
		"filter without values": {Filters: []types.Filter{{Key: types.FilterNameStringTypeName}}},
		"max results of zero":   {MaxResults: aws.Int32(0)},
	} {
		_, err = client.ListSecrets(ctx, in)
		if got := smErrorOf(t, err); got.Code != "InvalidParameterException" {
			t.Errorf("%s: %s: %s", label, got.Code, got.Message)
		}
	}

	// A token that does not decode is refused, not read as the first page.
	_, err = client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{NextToken: aws.String("!")})
	if got := smErrorOf(t, err); got.Code != "InvalidNextTokenException" {
		t.Errorf("undecodable token: %s: %s", got.Code, got.Message)
	}

	// A token outliving the secrets it paged over still gets an answer.
	stale := []types.Filter{{Key: types.FilterNameStringTypeName, Values: []string{"sm-stale-token/"}}}

	for _, name := range []string{"sm-stale-token/a", "sm-stale-token/b", "sm-stale-token/c"} {
		smCreateSecret(t, client, name, "value")
	}

	page, err := client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{Filters: stale, MaxResults: aws.Int32(2)})
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range page.SecretList {
		if _, err := client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: s.Name, ForceDeleteWithoutRecovery: aws.Bool(true)}); err != nil {
			t.Fatal(err)
		}
	}

	_, err = client.ListSecrets(ctx, &secretsmanager.ListSecretsInput{Filters: stale, NextToken: page.NextToken})

	var apiErr smithy.APIError
	if err != nil && !errors.As(err, &apiErr) {
		t.Errorf("a stale token broke the request: %v", err)
	}
}
