package iam

import (
	"encoding/base64"
	"slices"
	"sort"
	"strings"
)

// markerSeparator joins a paging scope to the key of the last item returned.
const markerSeparator = "\x00"

// The paging scopes of the lists that take no file of their own. A scope ending
// in a colon is followed by the name of the listed user or role.
const (
	usersScope                = "users"
	rolesScope                = "roles"
	policiesScope             = "policies"
	instanceProfilesScope     = "instance-profiles"
	roleInstanceProfilesScope = "role-instance-profiles:"
	accessKeysScope           = "access-keys:"
	rolePoliciesScope         = "role-policies:"
	attachedRolePoliciesScope = "role-attached-policies:"
)

// errInvalidMarker is returned for a Marker this service did not issue for the
// call it arrived on.
func errInvalidMarker() *Error {
	return &Error{Code: errValidation, Message: "Invalid Marker."}
}

// paginate cuts one page out of items, which must already be sorted by key
// (ascending, or descending when descending is set) with unique keys.
//
// The marker names the key of the last item of the previous page rather than a
// position, so a page still resumes at the right place when items before it
// were deleted in between. scope ties a marker to the listing that issued it.
func paginate[T any](items []T, key func(T) string, scope string, req PageRequest, descending bool) ([]T, PageInfo, error) {
	limit := req.MaxItems
	if limit <= 0 {
		limit = defaultMaxItems
	}

	start := 0

	if req.Marker != "" {
		after, ok := decodeMarker(scope, req.Marker)
		if !ok {
			return nil, PageInfo{}, errInvalidMarker()
		}

		start = sort.Search(len(items), func(i int) bool {
			if descending {
				return key(items[i]) < after
			}

			return key(items[i]) > after
		})
	}

	rest := items[start:]
	if len(rest) <= limit {
		return slices.Clone(rest), PageInfo{}, nil
	}

	page := slices.Clone(rest[:limit])

	return page, PageInfo{IsTruncated: true, Marker: encodeMarker(scope, key(page[limit-1]))}, nil
}

func encodeMarker(scope, key string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(scope + markerSeparator + key))
}

func decodeMarker(scope, marker string) (string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(marker)
	if err != nil {
		return "", false
	}

	key, ok := strings.CutPrefix(string(raw), scope+markerSeparator)

	return key, ok
}
