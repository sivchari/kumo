package apigateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A stage keeps answering when its deployment was saved by a version that did
// not store what it deployed.
func TestService_HandleExecuteAPI_DeploymentWithoutSnapshot(t *testing.T) {
	t.Parallel()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "reached")
	}))
	t.Cleanup(backend.Close)

	storage := NewMemoryStorage()
	if err := storage.UnmarshalJSON([]byte(`{"restApis":{"a":{"api":{"id":"a"},"resources":{` +
		`"top":{"id":"top","path":"/"},"i":{"id":"i","path":"/items","resourceMethods":{"GET":{"httpMethod":"GET",` +
		`"methodIntegration":{"type":"HTTP_PROXY","httpMethod":"GET","uri":"` + backend.URL + `"}}}}},` +
		`"deployments":{"d":{"id":"d"}},"stages":{"dev":{"stageName":"dev","deploymentId":"d"}}}}}`)); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}

	answer := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dev/items", http.NoBody)
	New(storage).HandleExecuteAPI(answer, request, "a", "/dev/items")

	if answer.Code != http.StatusOK || answer.Body.String() != "reached" {
		t.Errorf("answer = %d %q, want what the backend says", answer.Code, answer.Body.String())
	}
}

func TestMemoryStorage_LoadsIncompleteSnapshots(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		snapshot string
		want     string
	}{
		"a resource is null": {
			snapshot: `{"restApis":{"a":{"api":{"id":"a"},"resources":{"gone":null,"top":{"id":"top","path":"/"}}}}}`,
			want:     "top",
		},
		"no resources": {
			snapshot: `{"restApis":{"a":{"api":{"id":"a"}}}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dataDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dataDir, "apigateway.json"), []byte(tt.snapshot), 0o600); err != nil {
				t.Fatalf("write snapshot: %v", err)
			}

			api, err := NewMemoryStorage(WithDataDir(dataDir)).GetRestAPI(t.Context(), "a")
			if err != nil {
				t.Fatalf("GetRestAPI: %v", err)
			}

			if api.RootResourceID != tt.want {
				t.Errorf("RootResourceID = %q, want %q", api.RootResourceID, tt.want)
			}
		})
	}
}

func TestMemoryStorage_SurvivesRestart(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	first := NewMemoryStorage(WithDataDir(dataDir))

	api, err := first.CreateRestAPI(t.Context(), &CreateRestAPIRequest{Name: "a"})
	if err != nil {
		t.Fatalf("CreateRestAPI: %v", err)
	}

	child, err := first.CreateResource(t.Context(), api.ID, api.RootResourceID, "child")
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second := NewMemoryStorage(WithDataDir(dataDir))

	got, err := second.GetRestAPI(t.Context(), api.ID)
	if err != nil {
		t.Fatalf("GetRestAPI: %v", err)
	}

	if got.RootResourceID != api.RootResourceID {
		t.Errorf("RootResourceID = %q, want %q", got.RootResourceID, api.RootResourceID)
	}

	// The child was saved without methods and must still accept one.
	if _, err := second.PutMethod(t.Context(), api.ID, child.ID, "GET", &PutMethodRequest{}); err != nil {
		t.Errorf("PutMethod: %v", err)
	}
}
