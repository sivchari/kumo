package execapi

import "strings"

// SplitPath splits a URL path into non-empty segments. "/" yields nil.
func SplitPath(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}

	return strings.Split(trimmed, "/")
}

// AfterStage returns the part of an invoke path after its first segment, which
// names the stage.
func AfterStage(invokePath string) string {
	_, rest, _ := strings.Cut(strings.TrimLeft(invokePath, "/"), "/")

	return "/" + rest
}

// The marks of a match rank. A larger byte is more specific.
const (
	rankGreedy  = "0"
	rankParam   = "1"
	rankLiteral = "2"
	// rankEnd ends the rank of a template without a greedy segment, so that
	// "/" ranks above a greedy segment that matches nothing.
	rankEnd = "3"
)

// MatchPath matches a path template against request segments. Template
// segments may be literal, a single-segment wildcard {name}, or a greedy
// wildcard {name+} matching the remainder. It returns captured parameters and
// the rank of the match, or ok=false.
//
// Of the templates that match one request, the most specific has the greatest
// rank: at the first segment where two differ, a literal beats a parameter and a
// parameter beats a greedy one.
func MatchPath(template string, reqSegs []string) (params map[string]string, rank string, ok bool) {
	tmplSegs := SplitPath(template)
	params = map[string]string{}

	var ranks strings.Builder

	for i := range tmplSegs {
		seg := tmplSegs[i]

		// Greedy wildcard {name+} matches the entire remainder.
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "+}") {
			name := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "+}")
			params[name] = strings.Join(reqSegs[i:], "/")

			return params, ranks.String() + rankGreedy, true
		}

		if i >= len(reqSegs) {
			return nil, "", false
		}

		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			name := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
			params[name] = reqSegs[i]

			ranks.WriteString(rankParam)

			continue
		}

		if seg != reqSegs[i] {
			return nil, "", false
		}

		ranks.WriteString(rankLiteral)
	}

	if len(tmplSegs) != len(reqSegs) {
		return nil, "", false
	}

	return params, ranks.String() + rankEnd, true
}

// IsGreedyRank reports whether the rank is that of a template with a greedy
// segment.
func IsGreedyRank(rank string) bool {
	return strings.HasSuffix(rank, rankGreedy)
}
