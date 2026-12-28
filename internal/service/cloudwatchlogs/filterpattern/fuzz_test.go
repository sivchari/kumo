package filterpattern_test

import (
	"errors"
	"testing"

	"github.com/sivchari/kumo/internal/service/cloudwatchlogs/filterpattern"
)

// FuzzParse checks that no pattern and no message make Parse or a matcher panic,
// and that a refused pattern is always reported as an Error.
func FuzzParse(f *testing.F) {
	for _, seed := range []struct{ pattern, message string }{
		{`ERROR -ARGUMENTS ?x "a \"b\""`, "[ERROR 400] BAD REQUEST"},
		{`%^a{,2}[]{,}]\x3A$%`, "aa:"},
		{`{ ($.a[*].b >= 1e3 || $.['c.d'] != %e{2}%) && $.f NOT EXISTS }`, `{"a":[{"b":1000}],"c.d":"ee"}`},
		// A negative index once panicked.
		{`{ $.a.-1 IS NULL || $.* = *x* }`, `{"a":[null]}`},
		{`[a, ..., b = "c*" || b != 1.5, d]`, `x "y z" [w] 1.5 `},
	} {
		f.Add(seed.pattern, seed.message)
	}

	f.Fuzz(func(t *testing.T, pattern, message string) {
		matches, err := filterpattern.Parse(pattern)
		if err != nil {
			var refused *filterpattern.Error
			if !errors.As(err, &refused) {
				t.Errorf("Parse(%q) = %v, want an *Error", pattern, err)
			}

			return
		}

		matches(message)
	})
}
