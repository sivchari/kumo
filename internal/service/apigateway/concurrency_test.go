package apigateway

import (
	"encoding/json"
	"sync"
	"testing"
)

// TestMemoryStorage_ResultsAreNotShared fails under -race if a returned value
// is part of the stored state, which a handler would then read while another
// request changes it. The race detector reports it whatever the timing.
func TestMemoryStorage_ResultsAreNotShared(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	ctx := t.Context()

	api, err := s.CreateRestAPI(ctx, &CreateRestAPIRequest{Name: "a"})
	if err != nil {
		t.Fatalf("CreateRestAPI: %v", err)
	}

	root := api.RootResourceID

	created, err := s.PutMethod(ctx, api.ID, root, "GET", &PutMethodRequest{})
	if err != nil {
		t.Fatalf("PutMethod: %v", err)
	}

	resource, err := s.GetResource(ctx, api.ID, root)
	if err != nil {
		t.Fatalf("GetResource: %v", err)
	}

	resources, _, err := s.GetResources(ctx, api.ID, 0, "")
	if err != nil {
		t.Fatalf("GetResources: %v", err)
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		_, putErr := s.PutMethod(ctx, api.ID, root, "POST", &PutMethodRequest{})
		_, integrationErr := s.PutIntegration(ctx, api.ID, root, "GET", &PutIntegrationRequest{Type: "MOCK"})
		deleteErr := s.DeleteMethod(ctx, api.ID, root, "GET")

		if putErr != nil || integrationErr != nil || deleteErr != nil {
			t.Error(putErr, integrationErr, deleteErr)
		}
	})

	// Marshalling reads everything a response is built from.
	if _, err := json.Marshal([]any{api, created, resource, resources}); err != nil {
		t.Errorf("Marshal: %v", err)
	}

	wg.Wait()
}
