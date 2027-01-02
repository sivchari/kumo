package glue

import (
	"slices"
	"testing"
)

func TestNameMatcher(t *testing.T) {
	t.Parallel()

	const (
		old, plain, dated = "old_orders", "orders", "orders_2025"
		others, one, two  = "users", "v1", "v12"
		suffixed          = "v1_old"
	)

	names := []string{old, plain, dated, others, one, two, suffixed}

	tests := []struct {
		expression string
		want       []string
	}{
		{"", names},
		{"orders", []string{plain}},
		{"ORDERS", []string{plain}},
		{"orders*", []string{plain, dated}},
		{"*orders", []string{old, plain}},
		{"*order*", []string{old, plain, dated}},
		{"users|v1", []string{others, one}},
		{"orders.*", []string{plain, dated}},
		{"v[0-9]*", []string{one, two}},
		{`v\d*`, []string{one, two}},
		{"nothing", []string{}},
	}

	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			t.Parallel()

			matches, err := nameMatcher(test.expression)
			if err != nil {
				t.Fatal(err)
			}

			got := []string{}

			for _, name := range names {
				if matches(name) {
					got = append(got, name)
				}
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("names matching %q = %q, want %q", test.expression, got, test.want)
			}
		})
	}
}
