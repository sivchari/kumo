package apigateway

import "testing"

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
