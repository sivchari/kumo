package glue

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// expressionKeys are the partition keys the expressions below are about.
func expressionKeys() []Column {
	return []Column{
		{Name: "year", Type: hiveInt},
		{Name: "month", Type: hiveString},
		{Name: "dt", Type: hiveDate},
		{Name: "price", Type: "decimal(10,2)"},
		{Name: "at", Type: hiveTimestamp},
		{Name: "flag", Type: "boolean"},
	}
}

// notNullYears selects the partitions of selectable that have a year.
const notNullYears = "abc"

// The partitions that selections name by a letter each, in the order of the keys.
var (
	selectable = map[string][]string{
		"a": {"2023", "jan", "2023-01-15", "9.50", "2023-01-15 08:00:00", "yes"},
		"b": {"2024", "feb", "2024-02-01", "10", "2024-02-01T00:00:00", "no"},
		"c": {"200", "mar", "2024-12-31", "100.25", "2024-12-31 23:59:59.5", "on"},
		"d": {hiveDefaultPartition, "a'b_%", hiveDefaultPartition, hiveDefaultPartition, hiveDefaultPartition, "off"},
	}
	// selections are the partitions of selectable that each expression selects.
	selections = map[string]string{
		"":     "abcd",
		" \n ": "abcd",

		// Values are compared as what the type of the key says, not as text.
		"year = 2024":                      "b",
		"year = '2024'":                    "b",
		"year > 999":                       "ab",
		"year >= 2024":                     "b",
		"year < 2023":                      "c",
		"year <= 2023":                     "ac",
		"2024 > year":                      "ac",
		"2023 <= year":                     "ab",
		"price > 9.6":                      "bc",
		"price = 10.00":                    "b",
		"dt < '2024-02-01'":                "a",
		"at > '2024-12-31 23:59:59'":       "c",
		"at = '2024-02-01'":                "b",
		"month < 'jan'":                    "bd",
		"year <> 2024":                     "ac",
		"year != 2024":                     "ac",
		"NOT year = 2024":                  "ac",
		"NOT NOT year = 2024":              "b",
		"year IS NULL":                     "d",
		"year is not null":                 notNullYears,
		"year IN (200, 2023)":              "ac",
		"year NOT IN (200)":                "ab",
		"year BETWEEN 2023 AND 2024":       "ab",
		"year NOT BETWEEN 2023 AND 2024":   "c",
		"month LIKE '%a%'":                 "acd",
		"month LIKE '_eb'":                 "b",
		"month NOT LIKE '%a%'":             "b",
		"month like 'A%'":                  "",
		`month = 'a''b_%'`:                 "d",
		`month LIKE 'a''b\_\%'`:            "d",
		`month LIKE '%\%'`:                 "d",
		"year LIKE '20%'":                  notNullYears,
		"`month` = 'jan'":                  "a",
		`"month" = 'jan'`:                  "a",
		"MONTH = 'jan' and Year = 2023":    "a",
		"month='jan'OR(month='feb')":       "ab",
		"flag IS NOT NULL AND year = 2023": "a",

		// AND binds tighter than OR.
		"month = 'jan' OR month = 'feb' AND year = 2024":   "ab",
		"(month = 'jan' OR month = 'feb') AND year = 2024": "b",
		// A comparison with a null is neither true nor false.
		"year = 1 OR month = 'mar'":        "c",
		"NOT (year = 2023 AND year = 200)": notNullYears,
	}
)

func TestPartitionMatcher(t *testing.T) {
	t.Parallel()

	for expression, want := range selections {
		matches, err := partitionMatcher(expression, expressionKeys())
		if err != nil {
			t.Errorf("partitionMatcher(%q): %v", expression, err)

			continue
		}

		got := []string{}

		for name, values := range selectable {
			if matches(values) {
				got = append(got, name)
			}
		}

		slices.Sort(got)

		if strings.Join(got, "") != want {
			t.Errorf("%q selects %q, want %q", expression, strings.Join(got, ""), want)
		}
	}
}

func TestPartitionMatcher_Refused(t *testing.T) {
	t.Parallel()

	for _, expression := range []string{
		"year", "year =", "year == 1", "= 1", "year = 1 AND", "year = 1 OR OR year = 2", "NOT", "()",
		"(year = 1", "year = 1)", "year = 1 year = 2", "year = 1; DROP TABLE t", "month = 'open", "`month = 'x'",
		"year = abc", "year = 'abc'", "year = 1.5", "year = NULL", "day = '2024-13-01'", "day = 20240101",
		"price = '1e9'", "price = '1/2'", "at = 'noon'", "flag = 'true'", "flag IN ('true')", "flag LIKE 't%'",
		"unknown = 1", "year = month", "1 = 1", "'jan' LIKE 'j%'", "year IN ()", "year IN 1", "year IN (1",
		"year IN (1,)", "year BETWEEN 1", "year BETWEEN 1 OR 2", "month LIKE 1", "month LIKE year", "year IS 1",
		"upper(month) = 'JAN'", "year + 1 = 2", "year NOT = 1",
		"year = 1" + strings.Repeat(" ", maxExpressionLength),
	} {
		matches, err := partitionMatcher(expression, expressionKeys())

		var glueErr *Error
		if !errors.As(err, &glueErr) || glueErr.Code != errInvalidInput {
			t.Errorf("partitionMatcher(%q) = %v, %v, want %s", expression, matches != nil, err, errInvalidInput)
		}
	}
}

// The partitions of a table keep their values when its keys change.
func TestPartitionMatcher_FewerValuesThanKeys(t *testing.T) {
	t.Parallel()

	for expression, want := range map[string]bool{
		"month = 'jan'": false, "NOT month = 'jan'": false, "month IS NULL": true,
		"month LIKE '%'": false, "year = 2024": true,
	} {
		matches, err := partitionMatcher(expression, expressionKeys())
		must(t, err)

		if got := matches([]string{"2024"}); got != want {
			t.Errorf("%q of a partition without a month = %v, want %v", expression, got, want)
		}
	}
}
