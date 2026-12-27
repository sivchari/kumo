//go:build integration

package integration

import (
	"slices"
	"strings"
	"testing"
)

// listPageFunc reads the page a token selects, returning the items' IDs and the
// next token.
type listPageFunc func(t *testing.T, token *string) ([]string, *string)

// tokenItemFunc picks the item a token was made from, given the page that
// issued it and the page it selects.
type tokenItemFunc func(page, following []string) string

// lastOfPage is for tokens made from the last item of the page issuing them.
func lastOfPage(page, _ []string) string { return page[len(page)-1] }

// firstOfFollowing is for tokens made from the first item of the next page.
func firstOfFollowing(_, following []string) string { return following[0] }

// deletionOutcome is what reading on showed once a token's item was deleted.
type deletionOutcome struct {
	Repeated int `json:"repeated"`
	Missed   int `json:"missed"`
}

// readPages returns every item from the token on.
func readPages(t *testing.T, list listPageFunc, token *string) []string {
	t.Helper()

	var all []string

	for range 2000 {
		page, next := list(t, token)
		all = append(all, page...)

		if next == nil {
			return all
		}

		token = next
	}

	t.Fatal("the list did not finish paging")

	return nil
}

// readOnAfterDeletion pages until a token is made from one of the test's own
// items, removes that item, and reads on with the token. It counts the items
// returned a second time and the own items never returned.
func readOnAfterDeletion(
	t *testing.T, list listPageFunc, tokenItem tokenItemFunc, own []string, remove func(id string) error,
) deletionOutcome {
	t.Helper()

	var (
		seen  []string
		token *string
	)

	for range 2000 {
		page, next := list(t, token)
		seen = append(seen, page...)

		if next == nil {
			break
		}

		following, _ := list(t, next)
		victim := tokenItem(page, following)
		left := slices.DeleteFunc(slices.Clone(own), func(id string) bool {
			return id == victim || slices.Contains(seen, id)
		})

		// An item seen before the deleted one is what a restart returns again.
		if len(seen) > 1 && len(left) > 0 && slices.Contains(own, victim) {
			if err := remove(victim); err != nil {
				t.Fatal(err)
			}

			return outcomeOf(readPages(t, list, next), seen, left)
		}

		token = next
	}

	t.Fatal("no token was made from an item of the test")

	return deletionOutcome{}
}

// sizedListFunc reads one page of at most limit items, returning the items'
// IDs, the next token and whether the response said that more follow.
type sizedListFunc func(t *testing.T, limit int32, token *string) ([]string, *string, bool)

// pageOutcome is what one page reported.
type pageOutcome struct {
	Items     string `json:"items"`
	More      bool   `json:"more"`
	NextToken bool   `json:"nextToken"`
}

// pageAroundEnd reads a list of total items in a page of exactly that size,
// then in one a single item short, followed by the rest.
func pageAroundEnd(t *testing.T, list sizedListFunc, total int32) map[string]pageOutcome {
	t.Helper()

	outcome := func(items []string, next *string, more bool) pageOutcome {
		return pageOutcome{Items: strings.Join(items, ","), More: more, NextToken: next != nil}
	}

	full, fullNext, fullMore := list(t, total, nil)
	first, firstNext, firstMore := list(t, total-1, nil)
	rest, restNext, restMore := list(t, total-1, firstNext)

	if !slices.Equal(full, slices.Concat(first, rest)) {
		t.Errorf("pages %v + %v do not add up to %v", first, rest, full)
	}

	return map[string]pageOutcome{
		"full":  outcome(full, fullNext, fullMore),
		"first": outcome(first, firstNext, firstMore),
		"rest":  outcome(rest, restNext, restMore),
	}
}

// outcomeOf compares what reading on returned with what had been seen and what
// was still to come.
func outcomeOf(rest, seen, left []string) deletionOutcome {
	var outcome deletionOutcome

	for _, id := range rest {
		if slices.Contains(seen, id) {
			outcome.Repeated++
		}
	}

	for _, id := range left {
		if !slices.Contains(rest, id) {
			outcome.Missed++
		}
	}

	return outcome
}
