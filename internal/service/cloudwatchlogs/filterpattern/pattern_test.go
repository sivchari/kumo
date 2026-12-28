package filterpattern_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sivchari/kumo/internal/service/cloudwatchlogs/filterpattern"
)

const (
	integerOne   = `{"a":1}`
	integerTwo   = `{"a":2}`
	nullValue    = `{"a":null}`
	integerThree = `{"a":3}`
	bsOneTwo     = `{"a":[{"b":1},{"b":2}]}`
	twoWithB     = `{"a":2,"b":1}`
	arrayOfOne   = `{"a":[1]}`
	emptyObject  = `{}`
)

// Each row is one rule of the filter pattern syntax. Where the documentation
// leaves a case open, the row follows the measured answer of TestMetricFilter.
func TestParse_Rules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		events  []string
		want    []string
	}{
		// The documented way to match everything.
		{pattern: `" "`, events: []string{"x", ""}, want: []string{"x", ""}},

		// A term is a case-sensitive substring of letters, digits, "_" and ".".
		{pattern: "ERR_4.0", events: []string{"xERR_4.0S", "err_4.0"}, want: []string{"xERR_4.0S"}},
		// All terms are required.
		{pattern: "ERROR ARGUMENTS", events: []string{"ERROR", "ARGUMENTS", "ARGUMENTS ERROR"}, want: []string{"ARGUMENTS ERROR"}},
		// A quoted phrase stands as written, with \" for a quote.
		{pattern: `"say \"hi\""`, events: []string{`say "hi"`, `"hi" say`}, want: []string{`say "hi"`}},
		// "-" excludes a term, with or without a space before it.
		{pattern: "a-b", events: []string{"a", "a-b"}, want: []string{"a"}},
		// "?" gives alternatives.
		{pattern: "?ERROR ?WARN", events: []string{"ERROR 1", "WARN 2", "INFO 3"}, want: []string{"ERROR 1", "WARN 2"}},
		// They are ignored beside a required term, and beside an excluded one.
		{pattern: "?ERROR REQUEST", events: []string{"REQUEST", "ERROR"}, want: []string{"REQUEST"}},
		{pattern: "?ERROR -timeout", events: []string{"INFO", "ERROR timeout"}, want: []string{"INFO"}},

		// A regular expression stands between "%". A repetition can leave out its
		// minimum, unless the braces are escaped or in a class.
		{pattern: "%^a{,2}b$%", events: []string{"b", "aab", "aaab"}, want: []string{"b", "aab"}},
		{pattern: `%^\{,2}[{,1}]$%`, events: []string{"{,2},", "{,2}0"}, want: []string{"{,2},"}},

		// A JSON pattern matches only an event that is one JSON object.
		{pattern: `{ $.b NOT EXISTS }`, events: []string{integerOne, `{"b":1}`, `[1]`, `{"a":1} x`}, want: []string{integerOne}},
		// A number compares by value, and a string only as the same text.
		{pattern: `{ $.a = 1 }`, events: []string{`{"a":1.0}`, `{"a":"1"}`, `{"a":"01"}`}, want: []string{`{"a":1.0}`, `{"a":"1"}`}},
		// A quoted value is a text, which a decimal matches in its shortest form.
		{pattern: `{ $.a = "1.0" }`, events: []string{`{"a":1.00}`, integerOne}, want: []string{`{"a":1.00}`}},
		// Integers beyond the precision of a double stay apart.
		{pattern: `{ $.a = 9007199254740993 }`, events: []string{`{"a":9007199254740992}`, `{"a":9007199254740993}`}, want: []string{`{"a":9007199254740993}`}},
		// The ordering operators compare numbers only.
		{pattern: `{ $.a > 1 && $.a <= 3 }`, events: []string{integerOne, integerTwo, integerThree, `{"a":4}`, `{"a":"2"}`}, want: []string{integerTwo, integerThree}},
		{pattern: `{ $.a >= 2 && $.a < 3 }`, events: []string{integerOne, integerTwo, integerThree}, want: []string{integerTwo}},
		// "!=" needs a value that differs.
		{pattern: `{ $.a != 1 }`, events: []string{integerOne, integerTwo, nullValue, emptyObject}, want: []string{integerTwo}},
		// Behind a wildcard it means that no element is equal.
		{pattern: `{ $.a[*] != 2 }`, events: []string{arrayOfOne, `{"a":[1,2]}`, `{"a":[]}`, emptyObject}, want: []string{arrayOfOne, `{"a":[]}`}},
		// A wildcard is any child, and the selector goes on behind it.
		{pattern: `{ $.a.*.b = 2 }`, events: []string{`{"a":{"x":{"b":2}}}`, bsOneTwo, `{"a":{"b":2}}`}, want: []string{`{"a":{"x":{"b":2}}}`, bsOneTwo}},
		// An index names one element of an array.
		{pattern: `{ $.a[1].b = 2 }`, events: []string{bsOneTwo, `{"a":[{"b":2},{"b":1}]}`}, want: []string{bsOneTwo}},
		// A field name with a dot is quoted.
		{pattern: `{ $.['c.d'] = "e" }`, events: []string{`{"c.d":"e"}`, `{"c":{"d":"e"}}`}, want: []string{`{"c.d":"e"}`}},
		// "*" in a value stands for any characters, quoted or not.
		{pattern: `{ $.a = x* || $.b = "*y" }`, events: []string{`{"a":"xyz"}`, `{"b":"xy"}`, `{"a":"yx","b":"yx"}`}, want: []string{`{"a":"xyz"}`, `{"b":"xy"}`}},
		// A value between "%" is a regular expression.
		{pattern: `{ $.a = %^x[0-9]$% }`, events: []string{`{"a":"x1"}`, `{"a":"x12"}`}, want: []string{`{"a":"x1"}`}},
		// IS NULL also finds a null in an array that the selector names.
		{pattern: `{ $.a IS NULL }`, events: []string{nullValue, `{"a":[null,2]}`, `{"a":0}`, emptyObject}, want: []string{nullValue, `{"a":[null,2]}`}},
		// IS TRUE and IS FALSE, in any case, are about booleans.
		{pattern: `{ $.a IS TRUE || $.b is false }`, events: []string{`{"a":true}`, `{"b":false}`, `{"a":"true"}`, `{"b":0}`}, want: []string{`{"a":true}`, `{"b":false}`}},
		// "&&" binds more than "||", unless parentheses say otherwise.
		{pattern: `{ $.a = 1 || $.a = 2 && $.b = 1 }`, events: []string{integerOne, twoWithB, integerTwo}, want: []string{integerOne, twoWithB}},
		{pattern: `{ ($.a = 1 || $.a = 2) && $.b = 1 }`, events: []string{integerOne, twoWithB}, want: []string{twoWithB}},

		// In a space-delimited pattern quotes and brackets group a field, and the
		// last field takes the rest of the event.
		{pattern: `[a, b=%^y\sz$%]`, events: []string{"x y z", `x "y z"`, `x [y z]`, "x y", "x"}, want: []string{"x y z", `x "y z"`, `x [y z]`}},
		// "..." stands for any number of fields.
		{pattern: "[a=x, ..., z=c]", events: []string{"x c", "x b c", "x c b", "c"}, want: []string{"x c", "x b c"}},
		// The conditions of a field compare numbers, with "&&" before "||".
		{pattern: "[a=5 || a>2 && a<4, b]", events: []string{"2 x", "3 x", "4 x", "5.0 x"}, want: []string{"3 x", "5.0 x"}},
	}

	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			t.Parallel()

			matches, err := filterpattern.Parse(tt.pattern)
			if err != nil {
				t.Fatalf("Parse(%q) failed: %v", tt.pattern, err)
			}

			got := slices.DeleteFunc(slices.Clone(tt.events), func(event string) bool { return !matches(event) })
			if !slices.Equal(got, tt.want) {
				t.Errorf("Parse(%q) matched %q, want %q", tt.pattern, got, tt.want)
			}
		})
	}
}

// Each entry is one rule that a pattern can break, with the detail of the refusal.
func TestParse_InvalidPatterns(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"ERR*":        "Invalid character(s) in term '*'",
		`""`:          `Invalid character(s) in term '""'`,
		`"ERROR`:      `Invalid character(s) in term '"ERROR'`,
		`"ERROR"WARN`: "",
		"ERROR -":     "Invalid character(s) in term '-'",

		"%abc":    "If a filter pattern starts with '%' it must end with '%'",
		"%%":      "Invalid character(s) in term '%%'",
		"%(ab)+%": "Invalid character(s) in term '%('",
		"%a++%":   "Failed to compile regular expression.",
		"{ $.a = %1% || $.a = %2% || $.a = %3% }": "Your input has exceeded the maximum of 2 regular expressions per filter pattern.",

		"{ $.a = 1":               "If a filter pattern starts with '{' it must end with '}'",
		"{ ($.a = 1 }":            "",
		"{ $.a = 1 AND $.b = 2 }": "",
		"{ $.a == 1 }":            "",
		"{ $.a foo = 500 }":       "",
		"{ $.a = null }":          "",
		"{ $.a IS NOT NULL }":     "Invalid character(s) in term 'NOT'",
		"{ $ = 2 }":               "Invalid character(s) in term '$ '",
		"{ $.a[-1] = 2 }":         "Invalid character(s) in term '[-'",
		`{ $.a = a:b }`:           "Invalid character(s) in term ':'",
		`{ $.a > "0" }`:           `Invalid character(s) in term '"0"'`,
		"{ $.a[*].* = 2 }":        "Your filter pattern has a JSON path selector that exceeds the maximum of 1 wildcard allowed per json selector.",
		"{ $.* = 1 || $.* = 2 || $.* = 3 || $.* = 4 }": "",
		// Found by FuzzParse: this panicked while compiling the wildcard.
		"{ $.a = \"\x86*\" }": "",

		"[a, b":           "If a filter pattern starts with '[' it must end with ']'",
		"[1a]":            "Invalid character(s) in term '1a'",
		"[a, a]":          "Duplicate field 'a'",
		"[..., b, ...]":   "Duplicate field '...'",
		"[a=x || b=y, b]": "Multiple variables used in a single filter. Var1 : a, Var2 : b",
	}

	for pattern, detail := range tests {
		t.Run(pattern, func(t *testing.T) {
			t.Parallel()

			var refused *filterpattern.Error

			if _, err := filterpattern.Parse(pattern); !errors.As(err, &refused) || refused.Detail != detail {
				t.Errorf("Parse(%q) = %v, want the detail %q", pattern, err, detail)
			}
		})
	}
}
