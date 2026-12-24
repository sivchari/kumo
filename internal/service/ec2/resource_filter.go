package ec2

import (
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// minDescribeMaxResults is the smallest MaxResults of the paginated describes
// of network resources.
const minDescribeMaxResults = 5

// Filter names that match any tag of a resource.
const (
	filterNameTagKey   = "tag-key"
	filterNameTagValue = "tag-value"
)

// filterTable is the filters a describe operation takes for one kind of
// resource, besides "tag:<key>", "tag-key" and "tag-value".
type filterTable[T any] struct {
	// held maps a filter name to the values a resource holds for it.
	held map[string]func(T) []string
	// unheld are the documented filters on data kumo does not model, which
	// match nothing.
	unheld []string
	// tags returns the tags the tag filters match.
	tags func(T) []Tag
}

// apply returns the items that satisfy every filter, keeping their order. It
// reuses the memory of items. A filter name the operation does not take is an
// error.
func (t filterTable[T]) apply(items []T, filters map[string][]string) ([]T, error) {
	valid := filterNamesOf(t.held, slices.Concat(t.unheld, []string{filterNameTagKey, filterNameTagValue})...)
	if err := validateTaggedFilterNames(filters, valid...); err != nil {
		return nil, err
	}

	return slices.DeleteFunc(items, func(item T) bool {
		return !matchFilterValues(filters, func(name string) []string {
			if get, ok := t.held[name]; ok {
				return get(item)
			}

			return tagFilterValues(t.tags(item), name)
		})
	}), nil
}

// describePage returns the page of the items that the Filter.N, MaxResults and
// NextToken of form select, ordered by key, and the token of the next page.
func describePage[T any](table filterTable[T], items []T, key func(T) string, form url.Values, maxResults int) ([]T, string, error) {
	page, err := parseCappedPageRequest(form, minDescribeMaxResults, maxResults)
	if err != nil {
		return nil, "", err
	}

	items, err = table.apply(items, parseFiltersFromForm(form))
	if err != nil {
		return nil, "", err
	}

	slices.SortFunc(items, func(a, b T) int { return strings.Compare(key(a), key(b)) })

	return paginate(items, key, page)
}

// parseCappedPageRequest is parsePageRequest for operations that answer a
// MaxResults above the maximum with a page of the maximum size.
func parseCappedPageRequest(form url.Values, minResults, maxResults int) (pageRequest, error) {
	if n, err := strconv.Atoi(form.Get("MaxResults")); err == nil && n > maxResults {
		form = maps.Clone(form)
		form.Set("MaxResults", strconv.Itoa(maxResults))
	}

	return parsePageRequest(form, minResults, maxResults)
}

// fixedValue is the getter of a filter on an attribute every resource of a
// kind reports alike.
func fixedValue[T any](value string) func(T) []string {
	return func(T) []string { return []string{value} }
}

// accountValues is the getter of the owner-id filter: every resource belongs
// to the one account.
func accountValues[T any](T) []string {
	return []string{service.AccountID()}
}

// zoneIDValues returns the ID of the availability zone named zone, or nothing
// for a name that is not a zone of its region.
func zoneIDValues(zone string) []string {
	if zone == "" {
		return nil
	}

	// A zone name is its region followed by one letter.
	for _, z := range zonesInRegion(zone[:len(zone)-1]) {
		if z.Name == zone {
			return []string{z.ID}
		}
	}

	return nil
}
