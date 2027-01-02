package apigateway

import (
	"os"
	"path/filepath"
	"testing"
)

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
