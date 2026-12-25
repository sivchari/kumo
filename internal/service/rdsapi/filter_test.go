package rdsapi

import (
	"net/url"
	"testing"
)

func TestInstanceFilters_Match(t *testing.T) {
	t.Parallel()

	const (
		arnPrefixTest = "arn:aws:rds:us-east-1:000000000000:"
		engine        = "aurora-mysql"
		resourceID    = "db-NODE"
	)

	target := &FilterTarget{ARN: arnPrefixTest + "db:node", ID: "node", ClusterID: "aurora", Engine: engine, ResourceID: resourceID}

	tests := []struct {
		name    string
		filters map[string][]string
		want    bool
	}{
		{name: "none", want: true},
		{name: "cluster identifier", filters: map[string][]string{filterDBClusterID: {"aurora"}}, want: true},
		{name: "cluster ARN", filters: map[string][]string{filterDBClusterID: {arnPrefixTest + "cluster:aurora"}}, want: true},
		{name: "another account's cluster", filters: map[string][]string{filterDBClusterID: {"arn:aws:rds:us-east-1:111111111111:cluster:aurora"}}},
		{name: "instance ARN", filters: map[string][]string{filterDBInstanceID: {arnPrefixTest + "db:node"}}, want: true},
		{name: "one of the values", filters: map[string][]string{filterDBInstanceID: {"other", "node"}}, want: true},
		{name: "resource id", filters: map[string][]string{filterDbiResourceID: {resourceID}}, want: true},
		{name: "values are case-sensitive", filters: map[string][]string{filterDbiResourceID: {"db-node"}}},
		{name: "every filter has to pass", filters: map[string][]string{filterEngine: {engine}, filterDBInstanceID: {"other"}}},
		{name: "no domains", filters: map[string][]string{filterDomain: {"d-1234567890"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			filters, err := InstanceFilters(filterForm(tt.filters))
			if err != nil {
				t.Fatal(err)
			}

			if got := filters.Match(target); got != tt.want {
				t.Errorf("Match = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestClusterFilters_UnrecognizedName(t *testing.T) {
	t.Parallel()

	// A filter of instances only.
	if _, err := ClusterFilters(filterForm(map[string][]string{filterDbiResourceID: {"db-NODE"}})); err == nil {
		t.Error("ClusterFilters accepted dbi-resource-id")
	}
}

// filterForm spells filters as a Query request does.
func filterForm(filters map[string][]string) url.Values {
	form := url.Values{}
	n := 0

	for name, values := range filters {
		n++
		prefix := "Filters.Filter." + string(rune('0'+n))
		form.Set(prefix+".Name", name)

		for i, value := range values {
			form.Set(prefix+".Values.Value."+string(rune('1'+i)), value)
		}
	}

	return form
}
