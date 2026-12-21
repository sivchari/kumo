package secretsmanager

import (
	"slices"
	"testing"
)

func TestBatchGetSecretValue_ReportsPerSecretErrors(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	if _, err := store.CreateSecret(t.Context(), &CreateSecretRequest{Name: nameNoValue}); err != nil {
		t.Fatal(err)
	}

	if _, err := store.CreateSecret(t.Context(), &CreateSecretRequest{Name: nameDoomed, SecretString: "x"}); err != nil {
		t.Fatal(err)
	}

	if _, err := store.DeleteSecret(t.Context(), nameDoomed, 7, false); err != nil {
		t.Fatal(err)
	}

	got, err := store.BatchGetSecretValue(t.Context(), &BatchGetSecretValueRequest{
		SecretIDList: []string{testName, nameMissing, nameNoValue, nameDoomed},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Secrets) != 1 || got.Secrets[0].Secret.Name != testName || got.Secrets[0].Version.SecretString != testValue {
		t.Errorf("secrets = %+v, want only unit=one", got.Secrets)
	}

	wantCodes := map[string]string{
		nameMissing: errResourceNotFound,
		nameNoValue: errResourceNotFound,
		nameDoomed:  errInvalidRequest,
	}

	gotCodes := make(map[string]string, len(got.Errors))
	for _, e := range got.Errors {
		gotCodes[e.SecretID] = e.ErrorCode
	}

	if len(gotCodes) != len(wantCodes) {
		t.Fatalf("errors = %+v, want %v", got.Errors, wantCodes)
	}

	for id, code := range wantCodes {
		if gotCodes[id] != code {
			t.Errorf("error for %s = %q, want %q", id, gotCodes[id], code)
		}
	}
}

func TestBatchGetSecretValue_FiltersPage(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	for _, name := range []string{"app/a", "app/b", "app/c", "other"} {
		if _, err := store.CreateSecret(t.Context(), &CreateSecretRequest{Name: name, SecretString: name}); err != nil {
			t.Fatal(err)
		}
	}

	maxResults := 2
	filters := []Filter{{Key: filterName, Values: []string{"app/"}}}

	var names []string

	token := ""

	for {
		got, err := store.BatchGetSecretValue(t.Context(), &BatchGetSecretValueRequest{
			Filters: filters, MaxResults: &maxResults, NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		for _, item := range got.Secrets {
			names = append(names, item.Secret.Name)
		}

		if got.NextToken == "" {
			break
		}

		token = got.NextToken
	}

	slices.Sort(names)

	if want := []string{"app/a", "app/b", "app/c"}; !slices.Equal(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
}
