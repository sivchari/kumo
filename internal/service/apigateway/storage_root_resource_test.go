package apigateway

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMemoryStorage_KeepsRootResourceIDAcrossRestart(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	first := NewMemoryStorage(WithDataDir(dataDir))

	api, err := first.CreateRestAPI(t.Context(), &CreateRestAPIRequest{Name: "a"})
	if err != nil {
		t.Fatalf("CreateRestAPI: %v", err)
	}

	if _, err := first.CreateResource(t.Context(), api.ID, api.RootResourceID, "child"); err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	got, err := NewMemoryStorage(WithDataDir(dataDir)).GetRestAPI(t.Context(), api.ID)
	if err != nil {
		t.Fatalf("GetRestAPI: %v", err)
	}

	if got.RootResourceID != api.RootResourceID {
		t.Errorf("RootResourceID = %q, want %q", got.RootResourceID, api.RootResourceID)
	}
}

func TestMemoryStorage_FindsRootResourceOfOlderSnapshots(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		snapshot string
		want     string
	}{
		"with a child resource": {
			snapshot: `{"restApis":{"a":{"api":{"id":"a","name":"a"},"resources":{` +
				`"child":{"id":"child","parentId":"root","pathPart":"c","path":"/c"},"root":{"id":"root","path":"/"}}}}}`,
			want: "root",
		},
		"with a resource that is null": {
			snapshot: `{"restApis":{"a":{"api":{"id":"a","name":"a"},"resources":{"gone":null,"top":{"id":"top","path":"/"}}}}}`,
			want:     "top",
		},
		"without resources": {
			snapshot: `{"restApis":{"a":{"api":{"id":"a","name":"a"}}}}`,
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
