package kms

import (
	"encoding/base64"
	"sort"
	"strings"
)

// Page sizes from the AWS KMS API reference.
const (
	defaultKeysPageSize    = 100
	defaultAliasesPageSize = 50
	// tagsPageSize is both the default and the largest page of ListResourceTags.
	tagsPageSize = 50

	// The largest Limit each list call accepts.
	maxKeysLimit    int32 = 1000
	maxAliasesLimit int32 = 100
	maxTagsLimit    int32 = 1000

	keyMarkerPrefix   = "keys/1/"
	aliasMarkerPrefix = "aliases/1/"
	tagMarkerPrefix   = "tags/1/"
)

// pageByMarker returns the page of items that follows marker, and the marker of
// the next page when more remain. items must be sorted by their unique keys.
//
// A marker resumes after the key it names, so removing that item between pages
// does not invalidate it.
func pageByMarker[T any](items []T, key func(T) string, prefix string, limit int, marker string) ([]T, string, error) {
	start := 0

	if marker != "" {
		after, ok := decodeListMarker(prefix, marker)
		if !ok {
			return nil, "", &ServiceError{Code: errInvalidMarker}
		}

		start = sort.Search(len(items), func(i int) bool { return key(items[i]) > after })
	}

	end := min(start+limit, len(items))
	if end == len(items) {
		return items[start:end], "", nil
	}

	return items[start:end], encodeListMarker(prefix, key(items[end-1])), nil
}

// listScope returns the marker prefix of a list of one key, so that a marker of
// another key is refused. keyID is empty for the list over every key.
func listScope(prefix, keyID string) string {
	return prefix + keyID + "/"
}

// encodeListMarker returns the opaque marker that resumes a listing after key.
//
// It is base64 so that the longest tag key, 128 characters of four bytes,
// still makes a marker no longer than a Marker may be.
func encodeListMarker(prefix, key string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(prefix + key))
}

// decodeListMarker returns the key a marker resumes after.
func decodeListMarker(prefix, marker string) (string, bool) {
	decoded, err := base64.RawURLEncoding.DecodeString(marker)
	if err != nil {
		return "", false
	}

	key, ok := strings.CutPrefix(string(decoded), prefix)

	return key, ok && key != ""
}

// pageLimit returns the number of items a page holds: the requested number, or
// size when none is requested.
func pageLimit(requested int32, size int) int {
	if requested <= 0 {
		return size
	}

	return int(requested)
}
