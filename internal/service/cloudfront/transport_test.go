package cloudfront

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sivchari/kumo/internal/httpclient/httpclienttest"
)

func TestFetchOrigin_ClosingAnotherServerDoesNotFailFetch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		client *http.Client // nil is the client of an ordinary origin request
	}{
		{name: "ordinary request"},
		{name: "custom error page", client: errorPageClient},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// An empty 200, so that no body keeps the connection busy.
			origin := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			t.Cleanup(origin.Close)

			req := httptest.NewRequestWithContext(httpclienttest.CloseOnIdle(t), http.MethodGet, "/", http.NoBody)

			if _, err := fetchOrigin(upstreamTarget{url: origin.URL, client: tt.client}, req); err != nil {
				t.Errorf("fetchOrigin: %v", err)
			}
		})
	}
}
