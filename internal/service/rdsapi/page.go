package rdsapi

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
)

// The bounds AWS sets on MaxRecords; the largest is also the default.
const (
	MinMaxRecords     = 20
	DefaultMaxRecords = 100
)

// ResolveMaxRecords returns the page size for a describe call, applying the
// default and rejecting values outside the AWS limits.
func ResolveMaxRecords(maxRecords *int32) (int, error) {
	if maxRecords == nil {
		return DefaultMaxRecords, nil
	}

	if *maxRecords < MinMaxRecords || *maxRecords > DefaultMaxRecords {
		return 0, codedError(codeInvalidParameterValue,
			fmt.Sprintf("Invalid value %d for MaxRecords. Must be between %d and %d.", *maxRecords, MinMaxRecords, DefaultMaxRecords))
	}

	return int(*maxRecords), nil
}

// PageByName returns the page of items, which must be ordered by name, that
// follows marker and the marker for the next page, or "" on the last page. The
// marker encodes the name of the last item returned, so a page stays stable when
// items are created or deleted between requests.
func PageByName[T any](items []T, nameOf func(T) string, maxRecords int, marker string) ([]T, string, error) {
	if marker != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(marker)
		if err != nil {
			return nil, "", codedError(codeInvalidParameterValue, "Invalid Marker.")
		}

		last := string(decoded)

		start, _ := slices.BinarySearchFunc(items, last, func(item T, name string) int {
			return strings.Compare(nameOf(item), name)
		})
		// A marker naming an existing item resumes after it.
		if start < len(items) && nameOf(items[start]) == last {
			start++
		}

		items = items[start:]
	}

	if len(items) <= maxRecords {
		return items, "", nil
	}

	items = items[:maxRecords]

	return items, PageMarker(nameOf(items[maxRecords-1])), nil
}

// PageMarker returns the marker of the page that follows the item named last.
func PageMarker(last string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(last))
}
