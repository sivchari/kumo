package rdsapi

import (
	"fmt"
	"slices"
	"testing"
)

// A request that gives no MaxRecords gets the AWS default, which only shows with
// more resources than that.
func TestResolveMaxRecords_Default(t *testing.T) {
	t.Parallel()

	if got, err := ResolveMaxRecords(nil); err != nil || got != DefaultMaxRecords {
		t.Errorf("ResolveMaxRecords(nil) = %d, %v, want %d", got, err, DefaultMaxRecords)
	}
}

// The edges that a walk through the SDK does not reach: a page that is exactly
// full, and a marker whose item is deleted between two requests.
func TestPageByName_Edges(t *testing.T) {
	t.Parallel()

	names := make([]string, 0, MinMaxRecords)
	for i := range MinMaxRecords {
		names = append(names, fmt.Sprintf("group-%02d", i))
	}

	tests := []struct {
		name       string
		items      []string
		marker     string
		want       []string
		wantMarker string
	}{
		{name: "exactly full", items: names, want: names},
		{name: "one over", items: append(slices.Clone(names), "last"), want: names, wantMarker: PageMarker(names[MinMaxRecords-1])},
		{name: "the marked item is gone", items: []string{"a", "c", "d"}, marker: PageMarker("b"), want: []string{"c", "d"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, marker, err := PageByName(tt.items, func(name string) string { return name }, MinMaxRecords, tt.marker)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) || marker != tt.wantMarker {
				t.Errorf("page = %v, marker = %q, want %v, %q", got, marker, tt.want, tt.wantMarker)
			}
		})
	}
}
