package ssm

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const invalidNextTokenMessage = "The specified token isn't valid."

// listingID returns a digest of an operation and of what it lists, so that a
// token is refused by every other listing.
func listingID(operation string, criteria ...any) (string, error) {
	data, err := json.Marshal(append([]any{operation}, criteria...))
	if err != nil {
		return "", fmt.Errorf("failed to identify the listing: %w", err)
	}

	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:8]), nil
}

// pageOfParameters returns the page of parameters sorted by name that token
// names in the listing, and the token of the next page, which is empty when
// none follows.
//
// A token names a parameter, so it stays valid while others are added or
// removed, itself included: the page starts where the name would be.
func pageOfParameters(params []*Parameter, listing, token string, size int) ([]*Parameter, string, error) {
	from, err := decodeNextToken(listing, token)
	if err != nil {
		return nil, "", err
	}

	start := sort.Search(len(params), func(i int) bool { return params[i].Name >= from })
	end := min(start+size, len(params))

	next := ""
	if end < len(params) {
		next = encodeNextToken(listing, params[end].Name)
	}

	return params[start:end], next, nil
}

// encodeNextToken returns the NextToken of a listing whose next page starts at
// the parameter name.
func encodeNextToken(listing, name string) string {
	return base64.URLEncoding.EncodeToString([]byte(listing + "/" + name))
}

// decodeNextToken returns the parameter name a page of the listing starts at,
// which is empty for an empty token. A token that was not issued for the
// listing is InvalidNextToken.
func decodeNextToken(listing, token string) (string, error) {
	if token == "" {
		return "", nil
	}

	data, err := base64.URLEncoding.DecodeString(token)
	issuedFor, name, found := strings.Cut(string(data), "/")

	if err != nil || !found || issuedFor != listing {
		return "", &ParameterError{Type: ErrInvalidNextToken, Message: invalidNextTokenMessage}
	}

	return name, nil
}
