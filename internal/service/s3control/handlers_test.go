package s3control

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The SDK cannot send a maxResults beyond int32, so the integration tests
// cannot reach the values whose page end overflows int.
func TestListAccessPoints_HugeMaxResultsWithNextToken(t *testing.T) {
	t.Parallel()

	const accountID = "000000000000"

	storage := NewMemoryStorage()
	s := New(storage)

	for _, name := range []string{"huge-a", "huge-b"} {
		if _, err := storage.CreateAccessPoint(t.Context(), accountID, &AccessPoint{Name: name, Bucket: "huge"}); err != nil {
			t.Fatal(err)
		}
	}

	// The second token starts past the first item, where the page end would
	// overflow.
	for _, token := range []string{"huge-a", "huge-b"} {
		target := "/?maxResults=" + strconv.Itoa(math.MaxInt) + "&nextToken=" + token
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
		req.Header.Set(headerAccountID, accountID)

		rec := httptest.NewRecorder()
		s.ListAccessPoints(rec, req)

		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), token) {
			t.Errorf("got status %d and body %s, want a page with %s", rec.Code, rec.Body, token)
		}
	}
}
