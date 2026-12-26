package elbv2

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	// maxPageSize is the largest PageSize, and the page size without one,
	// which the API reference does not state.
	maxPageSize = 400

	errValidation = "ValidationError"

	formMarker   = "Marker"
	formPageSize = "PageSize"
)

// pageOf returns the page of items that the Marker and PageSize of the form
// name, in the order of key, and the NextMarker, which is empty when nothing
// follows. Items with the same key are the same one, asked for twice.
//
// A marker names the key of the last item of a page, so it stays valid while
// items are added or removed. It is refused unless the request it comes back in
// describes the same things.
func pageOf[T any](form url.Values, items []T, key func(T) string) ([]T, string, error) {
	size, err := pageSize(form)
	if err != nil {
		return nil, "", err
	}

	listing := listingID(form)

	after, err := decodeMarker(listing, form.Get(formMarker))
	if err != nil {
		return nil, "", err
	}

	slices.SortFunc(items, func(a, b T) int { return strings.Compare(key(a), key(b)) })
	items = slices.CompactFunc(items, func(a, b T) bool { return key(a) == key(b) })

	start, found := slices.BinarySearchFunc(items, after, func(item T, after string) int {
		return strings.Compare(key(item), after)
	})
	if found {
		start++
	}

	items = items[start:]
	if len(items) <= size {
		return items, "", nil
	}

	next := base64.URLEncoding.EncodeToString([]byte(listing + "/" + key(items[size-1])))

	return items[:size], next, nil
}

// pageSize returns the PageSize of the form.
func pageSize(form url.Values) (int, error) {
	raw := form.Get(formPageSize)
	if raw == "" {
		return maxPageSize, nil
	}

	size, err := strconv.Atoi(raw)
	if err != nil || size < 1 || size > maxPageSize {
		return 0, &Error{
			Code:    errValidation,
			Message: fmt.Sprintf("PageSize must be between 1 and %d, got '%s'", maxPageSize, raw),
		}
	}

	return size, nil
}

// listingID returns a digest of the action and of what it was asked to
// describe: every parameter but those that select a page.
func listingID(form url.Values) string {
	criteria := maps.Clone(form)
	criteria.Del(formMarker)
	criteria.Del(formPageSize)

	sum := sha256.Sum256([]byte(criteria.Encode()))

	return hex.EncodeToString(sum[:8])
}

// decodeMarker returns the key that a marker of the listing names, which is
// empty for an empty marker.
func decodeMarker(listing, marker string) (string, error) {
	if marker == "" {
		return "", nil
	}

	data, err := base64.URLEncoding.DecodeString(marker)
	issuedFor, key, found := strings.Cut(string(data), "/")

	if err != nil || !found || issuedFor != listing {
		return "", &Error{Code: errValidation, Message: "Invalid Marker"}
	}

	return key, nil
}
