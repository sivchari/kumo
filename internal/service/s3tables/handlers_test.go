package s3tables

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestListTableBuckets_HugeMaxBucketsWithContinuationToken(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()

	for _, name := range []string{"huge-a", "huge-b"} {
		if _, err := storage.CreateTableBucket(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}

	target := "/buckets?maxBuckets=" + strconv.Itoa(math.MaxInt) + "&continuationToken=huge-a"
	rec := httptest.NewRecorder()
	New(storage).ListTableBuckets(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "huge-b") {
		t.Errorf("got status %d and body %s, want the bucket after the token", rec.Code, rec.Body)
	}
}
