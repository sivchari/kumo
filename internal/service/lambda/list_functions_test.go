package lambda

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// listedVersions follows the pages of ListFunctions and returns "name version"
// for every entry.
func listedVersions(t *testing.T, svc *Service, query url.Values) []string {
	t.Helper()

	var listed []string

	for {
		rec := serve(t, svc.ListFunctions, http.MethodGet, "?"+query.Encode(), "")

		var page ListFunctionsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("ListFunctions: %d %s", rec.Code, rec.Body)
		}

		for _, fn := range page.Functions {
			listed = append(listed, fn.FunctionName+" "+fn.Version+" "+qualifierInName(fn.FunctionArn))
		}

		if page.NextMarker == "" {
			return listed
		}

		query.Set("Marker", page.NextMarker)
	}
}

func TestListFunctions_AllVersions(t *testing.T) {
	t.Parallel()

	// "a" sorts before "a-b", whatever follows the name in a marker.
	s := newTestStorageWithFunctions(t, "a-b", "a")

	for _, description := range []string{"one", "two"} {
		req := &UpdateFunctionConfigurationRequest{Description: &description}
		if _, err := s.UpdateFunctionConfiguration(t.Context(), "a", req); err != nil {
			t.Fatalf("UpdateFunctionConfiguration: %v", err)
		}

		if _, err := s.PublishVersion(t.Context(), "a", &PublishVersionRequest{}); err != nil {
			t.Fatalf("PublishVersion: %v", err)
		}
	}

	svc := newVersionedService(t, s)
	want := []string{"a $LATEST $LATEST", "a 1 1", "a 2 2", "a-b $LATEST $LATEST"}

	for _, maxItems := range []string{"1", "3", "50"} {
		got := listedVersions(t, svc, url.Values{"FunctionVersion": {"ALL"}, "MaxItems": {maxItems}})
		if !slices.Equal(got, want) {
			t.Errorf("MaxItems=%s: ListFunctions ALL = %q, want %q", maxItems, got, want)
		}
	}

	got := listedVersions(t, svc, url.Values{})
	if want := []string{"a $LATEST ", "a-b $LATEST "}; !slices.Equal(got, want) {
		t.Errorf("ListFunctions = %q, want %q", got, want)
	}
}

func TestListFunctions_UnknownFunctionVersion(t *testing.T) {
	t.Parallel()

	svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))

	for _, value := range []string{"all", latestVersion, "1"} {
		rec := serve(t, svc.ListFunctions, http.MethodGet, "?FunctionVersion="+url.QueryEscape(value), "")
		expect(t, "FunctionVersion="+value, rec, http.StatusBadRequest)
	}
}
