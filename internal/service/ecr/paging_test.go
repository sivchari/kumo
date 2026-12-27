package ecr

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestListOperations_DefaultPageSize checks that a list without maxResults
// answers 100 items and the token of the rest.
func TestListOperations_DefaultPageSize(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	createPagedResources(t, svc.storage, defaultPageSize+1)

	for _, tt := range []struct {
		action, body, field string
		want                int
	}{
		{action: "DescribeRepositories", body: `{}`, field: "repositories", want: 100},
		{action: "ListImages", body: `{"repositoryName":"repo-0"}`, field: "imageIds", want: 100},
	} {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tt.body))
			req.Header.Set("X-Amz-Target", svc.TargetPrefix()+"."+tt.action)

			rec := httptest.NewRecorder()
			svc.DispatchAction(rec, req)

			var resp map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}

			items, ok := resp[tt.field].([]any)
			if !ok {
				t.Fatalf("no %s in %s", tt.field, rec.Body)
			}

			if len(items) != tt.want {
				t.Errorf("got %d items, want %d", len(items), tt.want)
			}

			if token, _ := resp["nextToken"].(string); token == "" {
				t.Error("got no nextToken")
			}
		})
	}
}

// createPagedResources creates count repositories and count images in the
// repository "repo-0".
func createPagedResources(t *testing.T, storage Storage, count int) {
	t.Helper()

	for i := range count {
		if _, err := storage.CreateRepository(t.Context(), &CreateRepositoryRequest{
			RepositoryName: fmt.Sprintf("repo-%d", i),
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := storage.PutImage(t.Context(), "repo-0", fmt.Sprintf(`{"n":%d}`, i), ""); err != nil {
			t.Fatal(err)
		}
	}
}
