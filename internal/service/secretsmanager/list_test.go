package secretsmanager

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

func TestMatchesFilter(t *testing.T) {
	t.Parallel()

	secret := &Secret{
		Name:        "prod/db/password",
		Description: "Primary Database credentials",
		Tags:        []Tag{{Key: "team", Value: "payments"}, {Key: tagKeyEnv, Value: "prod"}},
	}

	tests := []struct {
		name   string
		filter Filter
		want   bool
	}{
		{name: "name prefix", filter: Filter{Key: filterName, Values: []string{"prod/"}}, want: true},
		{name: "name is case-sensitive", filter: Filter{Key: filterName, Values: []string{"PROD"}}, want: false},
		{name: "name is a prefix not a substring", filter: Filter{Key: filterName, Values: []string{"db"}}, want: false},
		{name: "description ignores case", filter: Filter{Key: filterDescription, Values: []string{"primary data"}}, want: true},
		{name: "tag-key prefix", filter: Filter{Key: filterTagKey, Values: []string{"te"}}, want: true},
		{name: "tag-value prefix", filter: Filter{Key: filterTagValue, Values: []string{"pay"}}, want: true},
		{name: "values are alternatives", filter: Filter{Key: filterName, Values: []string{"nope", "prod"}}, want: true},
		{name: "negation excludes a match", filter: Filter{Key: filterName, Values: []string{"!prod"}}, want: false},
		{name: "negation keeps a non-match", filter: Filter{Key: filterName, Values: []string{"!dev"}}, want: true},
		{name: "positive and negated together", filter: Filter{Key: filterTagKey, Values: []string{"team", "!env"}}, want: false},
		{name: "all matches every word on any attribute", filter: Filter{Key: filterAll, Values: []string{"PAYMENTS database"}}, want: true},
		{name: "all fails when a word matches nothing", filter: Filter{Key: filterAll, Values: []string{"payments missing"}}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := matchesFilter(secret, tt.filter); got != tt.want {
				t.Errorf("matchesFilter(%+v) = %v, want %v", tt.filter, got, tt.want)
			}
		})
	}
}

func TestValidateQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		query   SecretQuery
		wantErr bool
	}{
		{name: "empty", query: SecretQuery{}},
		{name: "sorted", query: SecretQuery{SortBy: sortByName, SortOrder: sortDesc}},
		{name: "unknown sort key", query: SecretQuery{SortBy: "size"}, wantErr: true},
		{name: "unknown sort order", query: SecretQuery{SortOrder: "up"}, wantErr: true},
		{name: "unknown filter key", query: SecretQuery{Filters: []Filter{{Key: "arn", Values: []string{"x"}}}}, wantErr: true},
		{name: "filter without values", query: SecretQuery{Filters: []Filter{{Key: filterName}}}, wantErr: true},
		{name: "filter value outside the pattern", query: SecretQuery{Filters: []Filter{{Key: filterName, Values: []string{"a;b"}}}}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateQuery(&tt.query); (err != nil) != tt.wantErr {
				t.Errorf("validateQuery() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestPaginate(t *testing.T) {
	t.Parallel()

	start, end, next, err := paginate(5, 2, "")
	if err != nil || start != 0 || end != 2 || next == "" {
		t.Fatalf("first page = %d,%d,%q,%v", start, end, next, err)
	}

	start, end, next, err = paginate(5, 2, next)
	if err != nil || start != 2 || end != 4 || next == "" {
		t.Fatalf("second page = %d,%d,%q,%v", start, end, next, err)
	}

	start, end, next, err = paginate(5, 2, next)
	if err != nil || start != 4 || end != 5 || next != "" {
		t.Fatalf("last page = %d,%d,%q,%v", start, end, next, err)
	}
}

func TestPaginate_InvalidToken(t *testing.T) {
	t.Parallel()

	for _, token := range []string{"not-base64!", encodePageToken(99)} {
		_, _, _, err := paginate(5, 2, token)

		var sErr *SecretError
		if !errors.As(err, &sErr) || sErr.Code != errInvalidNextToken {
			t.Errorf("paginate(token %q) error = %v, want %s", token, err, errInvalidNextToken)
		}
	}
}

func TestSearchSecrets_SortAndPage(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	for _, name := range []string{"b", "a", "c"} {
		if _, err := store.CreateSecret(t.Context(), &CreateSecretRequest{Name: name, SecretString: "v"}); err != nil {
			t.Fatal(err)
		}
	}

	var names []string

	token := ""

	for {
		page, next, err := store.SearchSecrets(t.Context(), &SecretQuery{
			SortBy: sortByName, SortOrder: sortDesc, MaxResults: 2, NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		for _, s := range page {
			names = append(names, s.Name)
		}

		if next == "" {
			break
		}

		token = next
	}

	if want := []string{"c", "b", "a"}; !slices.Equal(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
}

type stageCase struct {
	name     string
	req      UpdateSecretVersionStageRequest
	wantCode string
	want     map[string][]string
}

// stageCases lists UpdateSecretVersionStage requests against a secret whose
// versions are tokenV1 (AWSPREVIOUS) and tokenV2 (AWSCURRENT).
func stageCases() []stageCase {
	return []stageCase{
		{
			name: "move AWSCURRENT back gives AWSPREVIOUS to the version it leaves",
			req:  UpdateSecretVersionStageRequest{VersionStage: stageCurrent, MoveToVersionID: tokenV1, RemoveFromVersionID: tokenV2},
			want: map[string][]string{tokenV1: {stageCurrent}, tokenV2: {stagePrevious}},
		},
		{
			name:     "moving an attached label needs RemoveFromVersionId",
			req:      UpdateSecretVersionStageRequest{VersionStage: stageCurrent, MoveToVersionID: tokenV1},
			wantCode: errInvalidParameter,
		},
		{
			name:     "RemoveFromVersionId must hold the label",
			req:      UpdateSecretVersionStageRequest{VersionStage: stageCurrent, MoveToVersionID: tokenV1, RemoveFromVersionID: tokenV1},
			wantCode: errInvalidParameter,
		},
		{
			name: "attach a new label",
			req:  UpdateSecretVersionStageRequest{VersionStage: labelBlue, MoveToVersionID: tokenV1},
			want: map[string][]string{tokenV1: {stagePrevious, labelBlue}, tokenV2: {stageCurrent}},
		},
		{
			name: "remove a label",
			req:  UpdateSecretVersionStageRequest{VersionStage: stagePrevious, RemoveFromVersionID: tokenV1},
			want: map[string][]string{tokenV1: {}, tokenV2: {stageCurrent}},
		},
		{
			name:     "unknown version",
			req:      UpdateSecretVersionStageRequest{VersionStage: labelBlue, MoveToVersionID: tokenV3},
			wantCode: errResourceNotFound,
		},
		{
			name:     "no version given",
			req:      UpdateSecretVersionStageRequest{VersionStage: labelBlue},
			wantCode: errInvalidParameter,
		},
	}
}

func TestUpdateSecretVersionStage(t *testing.T) {
	t.Parallel()

	for _, tt := range stageCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")
			newTestSecret(t, store)

			if _, _, err := store.PutSecretValue(t.Context(), testName, tokenV2, "two", nil, nil); err != nil {
				t.Fatal(err)
			}

			tt.req.SecretID = testName

			got, err := store.UpdateSecretVersionStage(t.Context(), &tt.req)

			if tt.wantCode != "" {
				var sErr *SecretError
				if !errors.As(err, &sErr) || sErr.Code != tt.wantCode {
					t.Fatalf("err = %v, want code %s", err, tt.wantCode)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !maps.EqualFunc(stagesByVersion(got), tt.want, slices.Equal) {
				t.Errorf("stages = %v, want %v", stagesByVersion(got), tt.want)
			}
		})
	}
}

func TestListSecretVersionIDs_Deprecated(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	for _, step := range []struct{ token, value string }{{tokenV2, "two"}, {tokenV3, "three"}} {
		if _, _, err := store.PutSecretValue(t.Context(), testName, step.token, step.value, nil, nil); err != nil {
			t.Fatal(err)
		}
	}

	// A placeholder without a value is never listed, even with IncludeDeprecated.
	store.mu.Lock()
	store.Secrets[testName].VersionIDs["44444444-4444-4444-4444-444444444444"] = &SecretVersion{VersionID: "44444444-4444-4444-4444-444444444444"}
	store.mu.Unlock()

	ids := func(includeDeprecated bool) []string {
		_, versions, _, err := store.ListSecretVersionIDs(t.Context(), testName, includeDeprecated, 0, "")
		if err != nil {
			t.Fatal(err)
		}

		out := make([]string, 0, len(versions))
		for _, v := range versions {
			out = append(out, v.VersionID)
		}

		return out
	}

	if got, want := ids(false), []string{tokenV2, tokenV3}; !slices.Equal(got, want) {
		t.Errorf("without deprecated = %v, want %v", got, want)
	}

	if got, want := ids(true), []string{tokenV1, tokenV2, tokenV3}; !slices.Equal(got, want) {
		t.Errorf("with deprecated = %v, want %v", got, want)
	}
}
