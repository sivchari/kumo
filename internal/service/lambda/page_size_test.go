package lambda

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The SDK cannot send a MaxItems beyond int32, so the integration tests cannot
// reach the values whose page end overflows int.
func TestListings_HugeMaxItemsWithMarker(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage("http://localhost:4566")
	s := New(storage, "http://localhost:4566")

	var mappingUUID string

	for _, name := range []string{"huge-a", "huge-b"} {
		if _, err := storage.CreateFunction(t.Context(), &CreateFunctionRequest{FunctionName: name}); err != nil {
			t.Fatal(err)
		}

		mapping, err := storage.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{
			FunctionName:   name,
			EventSourceArn: "arn:aws:sqs:us-east-1:000000000000:" + name,
		})
		if err != nil {
			t.Fatal(err)
		}

		mappingUUID = mapping.UUID
	}

	tests := map[string]struct {
		handler http.HandlerFunc
		marker  string
		member  string
	}{
		"ListFunctions":           {handler: s.ListFunctions, marker: "huge-a", member: `"Functions"`},
		"ListEventSourceMappings": {handler: s.ListEventSourceMappings, marker: mappingUUID, member: `"EventSourceMappings"`},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			target := "/?MaxItems=" + strconv.Itoa(math.MaxInt) + "&Marker=" + tt.marker
			rec := httptest.NewRecorder()
			tt.handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))

			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tt.member) {
				t.Errorf("got status %d and body %s, want a page", rec.Code, rec.Body)
			}
		})
	}
}
