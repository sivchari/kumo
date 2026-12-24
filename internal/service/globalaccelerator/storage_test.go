package globalaccelerator

import (
	"math"
	"testing"
)

// The page is allocated up front, so an uncapped MaxResults would reserve
// gigabytes for an empty listing.
func TestListAccelerators_HugeMaxResults(t *testing.T) {
	t.Parallel()

	page, _, err := NewMemoryStorage().ListAccelerators(t.Context(), math.MaxInt32, "")
	if err != nil {
		t.Fatal(err)
	}

	if got := cap(page); got > 100 {
		t.Errorf("page capacity = %d, want at most 100", got)
	}
}
