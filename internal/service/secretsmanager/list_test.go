package secretsmanager

import "testing"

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
		{name: "description is a prefix not a substring", filter: Filter{Key: filterDescription, Values: []string{"database"}}, want: false},
		{name: "no owning service matches none", filter: Filter{Key: filterOwningService, Values: []string{"rds"}}, want: false},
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
