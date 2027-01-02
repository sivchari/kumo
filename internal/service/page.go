package service

import (
	"cmp"
	"encoding/base64"
	"errors"
	"slices"
)

// ErrInvalidPageToken is returned for a page token that Page did not make.
var ErrInvalidPageToken = errors.New("service: invalid page token")

// Page sorts items by key and returns up to limit of them from where token
// points, with the token of the following page or "" at the end. A limit of 0
// or less returns all that remain.
//
// A token names the key its page starts at, so it stays good when items before
// it are deleted. Keys must be unique.
func Page[T any](items []T, key func(T) string, limit int, token string) ([]T, string, error) {
	slices.SortFunc(items, func(a, b T) int { return cmp.Compare(key(a), key(b)) })

	if token != "" {
		from, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil {
			return nil, "", ErrInvalidPageToken
		}

		start, _ := slices.BinarySearchFunc(items, string(from), func(item T, from string) int {
			return cmp.Compare(key(item), from)
		})
		items = items[start:]
	}

	if limit <= 0 || limit >= len(items) {
		return items, "", nil
	}

	return items[:limit], base64.RawURLEncoding.EncodeToString([]byte(key(items[limit]))), nil
}
