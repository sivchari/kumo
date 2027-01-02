package kinesis

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestListShards_NextTokenLifetime checks that a NextToken is accepted for 300
// seconds and refused after that.
func TestListShards_NextTokenLifetime(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		createKinesisTestStream(t, store)
		svc := New(store)

		listShards := func(body string) (int, string) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
			req.Header.Set("X-Amz-Target", svc.TargetPrefix()+".ListShards")

			rec := httptest.NewRecorder()
			svc.DispatchAction(rec, req)

			return rec.Code, rec.Body.String()
		}
		nextPage := func() string {
			_, body := listShards(`{"StreamName":"` + testStreamName + `","MaxResults":1}`)

			var page struct{ NextToken string }
			if err := json.Unmarshal([]byte(body), &page); err != nil || page.NextToken == "" {
				t.Fatalf("no NextToken in %s: %v", body, err)
			}

			return `{"NextToken":"` + page.NextToken + `"}`
		}

		token := nextPage()

		time.Sleep(300 * time.Second)

		if code, body := listShards(token); code != http.StatusOK {
			t.Errorf("after 300s: %d %s", code, body)
		}

		time.Sleep(time.Nanosecond)

		if _, body := listShards(token); !strings.Contains(body, errExpiredNextToken) {
			t.Errorf("past 300s: %s", body)
		}
	})
}
