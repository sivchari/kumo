package cloudfront

import (
	"net/url"
	"slices"
	"strings"
)

// signedURLParams are the query strings of a signed URL, which CloudFront
// removes before it forwards a request.
var signedURLParams = []string{"Expires", "Signature", "Key-Pair-Id", "Policy", "Hash-Algorithm"}

// originQuery returns the query string of an origin request: the pairs of raw
// that forwarded selects, never the parameters of a signed URL.
func originQuery(raw string, forwarded keySelection, signed bool) string {
	return filterQuery(raw, func(name string) bool {
		return forwarded.has(name) && (!signed || !slices.Contains(signedURLParams, name))
	})
}

// filterQuery returns the pairs of a raw query string whose decoded name keep
// accepts, in their original order.
func filterQuery(raw string, keep func(name string) bool) string {
	var kept []string

	for pair := range strings.SplitSeq(raw, "&") {
		name, _, _ := strings.Cut(pair, "=")
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}

		if pair != "" && keep(name) {
			kept = append(kept, pair)
		}
	}

	return strings.Join(kept, "&")
}
