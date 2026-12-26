package ecr

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
)

// The page sizes ECR documents for DescribeRepositories and ListImages.
const (
	defaultPageSize = 100
	maxPageSize     = 1000
)

// A token is the scope of the listing that issued it, followed by the key of
// the last item returned.
const tokenScopeLen = 16

const msgInvalidNextToken = "The nextToken is invalid."

// tokenScope identifies a listing by its operation and by every argument that
// selects its items.
func tokenScope(listing ...string) []byte {
	sum := sha256.Sum256([]byte(strings.Join(listing, "\x00")))

	return sum[:tokenScopeLen]
}

// encodeToken returns the token of the page after the one ending at last.
func encodeToken(last string, listing ...string) string {
	return base64.RawURLEncoding.EncodeToString(append(tokenScope(listing...), last...))
}

// decodeToken returns the key a token of the listing ends at. It refuses a
// token that the listing did not issue.
func decodeToken(token string, listing ...string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	last, ok := bytes.CutPrefix(raw, tokenScope(listing...))

	if err != nil || !ok {
		return "", &ServiceError{Code: errInvalidParameter, Message: msgInvalidNextToken}
	}

	return string(last), nil
}

// pageSize returns the maxResults of a request, or 0 without one. For a value
// outside the documented range it writes InvalidParameterException and reports
// false.
func pageSize(w http.ResponseWriter, maxResults *int32) (int32, bool) {
	if maxResults == nil {
		return 0, true
	}

	if *maxResults < 1 || *maxResults > maxPageSize {
		writeError(w, errInvalidParameter,
			fmt.Sprintf("maxResults must be between 1 and %d", maxPageSize), http.StatusBadRequest)

		return 0, false
	}

	return *maxResults, true
}
