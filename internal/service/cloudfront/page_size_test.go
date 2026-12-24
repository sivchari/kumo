package cloudfront

import (
	"math"
	"testing"
)

func TestListDistributions_HugeMaxItemsWithMarker(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	storage.Distributions["a"] = &Distribution{ID: "a"}
	storage.Distributions["b"] = &Distribution{ID: "b"}

	page, next, err := storage.ListDistributions(t.Context(), "a", math.MaxInt)
	if err != nil {
		t.Fatal(err)
	}

	if len(page) != 1 || page[0].ID != "b" || next != "" {
		t.Errorf("got %d distributions and marker %q, want the last one", len(page), next)
	}
}
