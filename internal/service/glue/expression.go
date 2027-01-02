package glue

import (
	"regexp"
	"strings"
)

// GetTablesOption narrows what GetTables returns.
type GetTablesOption func(*tablesQuery)

// tablesQuery is what a GetTables call asks for beyond its database and page.
type tablesQuery struct {
	expression string
}

// WithExpression lists the tables whose whole name matches expression, or every
// table when it is empty.
func WithExpression(expression string) GetTablesOption {
	return func(q *tablesQuery) { q.expression = expression }
}

// nameMatcher returns what reports whether a name matches expression.
//
// The API reference calls Expression a regular expression, yet clients also send
// wildcards such as "sales*", which AWS SDK for pandas builds for a name prefix:
// https://github.com/aws/aws-sdk-pandas/blob/main/awswrangler/catalog/_get.py
// Both are accepted. Case is ignored, as AWS stores names in lower case.
//
// The reference names no syntax. A pattern that package regexp cannot compile,
// such as one with a lookahead, is refused rather than ignored.
func nameMatcher(expression string) (func(string) bool, error) {
	if expression == "" {
		return func(string) bool { return true }, nil
	}

	expanded := expandWildcards(expression)
	refusal := invalidInput("Invalid Expression %q", expression)

	// One that does not compile by itself, such as "a)|(b", could close the
	// group that anchors it.
	if _, err := regexp.Compile(expanded); err != nil {
		return nil, refusal
	}

	pattern, err := regexp.Compile(`(?i)^(?:` + expanded + `)$`)
	if err != nil {
		return nil, refusal
	}

	return pattern.MatchString, nil
}

// expandWildcards turns each "*" that stands for any characters into ".*". A "*"
// after ".", "]", ")" or an escape repeats that, as in a regular expression.
func expandWildcards(expression string) string {
	var pattern strings.Builder

	repeats, escaped := false, false

	for _, r := range expression {
		if r == '*' && !repeats && !escaped {
			pattern.WriteByte('.')
		}

		pattern.WriteRune(r)

		repeats = escaped || strings.ContainsRune(".])", r)
		escaped = !escaped && r == '\\'
	}

	return pattern.String()
}
