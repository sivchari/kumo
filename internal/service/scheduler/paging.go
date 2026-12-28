package scheduler

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The limits of the parameters of the list operations.
const (
	// maxResultsLimit is the largest MaxResults, and the size of a page without
	// one.
	maxResultsLimit = 100
	maxTokenLength  = 2048
)

// A token is the scope of the listing that issued it, followed by the key of
// the last item returned.
const tokenScopeLen = 16

// namePattern matches the name of a schedule or a group, and a prefix of one.
var namePattern = regexp.MustCompile(`^[0-9a-zA-Z_.-]{1,64}$`)

// listParams are the parameters that both list operations take.
type listParams struct {
	namePrefix string
	maxResults int
	nextToken  string
}

// parseListParams returns the parameters of query, or a ValidationException
// for a value outside the documented limits.
func parseListParams(query url.Values) (listParams, error) {
	params := listParams{maxResults: maxResultsLimit, nextToken: query.Get("NextToken")}

	var err error
	if params.namePrefix, err = nameParam(query, "NamePrefix"); err != nil {
		return listParams{}, err
	}

	if query.Has("MaxResults") {
		params.maxResults, err = strconv.Atoi(query.Get("MaxResults"))
		if err != nil || params.maxResults < 1 || params.maxResults > maxResultsLimit {
			return listParams{}, invalidParam("MaxResults", query.Get("MaxResults"))
		}
	}

	if query.Has("NextToken") && (params.nextToken == "" || len(params.nextToken) > maxTokenLength) {
		return listParams{}, invalidParam("NextToken", params.nextToken)
	}

	return params, nil
}

// nameParam returns the parameter of query that holds a name or a prefix of
// one, and "" when query has none.
func nameParam(query url.Values, parameter string) (string, error) {
	value := query.Get(parameter)
	if query.Has(parameter) && !namePattern.MatchString(value) {
		return "", invalidParam(parameter, value)
	}

	return value, nil
}

func invalidParam(parameter, value string) error {
	return &Error{Code: errValidationException, Message: fmt.Sprintf("Invalid value %q for %s", value, parameter)}
}

// pageByKey sorts items by their unique keys and returns the page that params
// selects, with the token of the page after it when there is one. scope holds
// the operation and every argument that selects items, so that a token is
// refused by any other listing.
//
// A token names the last item returned rather than its index, so the next page
// starts at the right place after items have been added or removed.
func pageByKey[T any](items []T, key func(T) string, params listParams, scope ...string) ([]T, string, error) {
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(key(a), key(b)) })

	sum := sha256.Sum256([]byte(strings.Join(scope, "\x00")))
	issuedFor := sum[:tokenScopeLen]

	if params.nextToken != "" {
		raw, err := base64.RawURLEncoding.DecodeString(params.nextToken)
		last, ok := bytes.CutPrefix(raw, issuedFor)

		if err != nil || !ok {
			return nil, "", invalidParam("NextToken", params.nextToken)
		}

		start, found := slices.BinarySearchFunc(items, string(last), func(item T, last string) int {
			return strings.Compare(key(item), last)
		})
		if found {
			start++
		}

		items = items[start:]
	}

	if len(items) <= params.maxResults {
		return items, "", nil
	}

	next := base64.RawURLEncoding.EncodeToString(append(issuedFor, key(items[params.maxResults-1])...))

	return items[:params.maxResults], next, nil
}
