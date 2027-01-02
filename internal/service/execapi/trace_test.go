package execapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInvoke_PassesTraceOfTheCaller(t *testing.T) {
	t.Parallel()

	const trace = "Root=1-5759e988-bd862e3fe1be46a994272793;Sampled=1"

	proxy := Target{Type: TypeAWSProxy, URI: "arn:aws:lambda:us-east-1:000000000000:function:fine"}
	entries := map[string]func(http.ResponseWriter, *http.Request, string){
		"execute-api": func(w http.ResponseWriter, r *http.Request, baseURL string) {
			Dispatch(w, r, &proxy, &Request{BaseURL: baseURL})
		},
		"function URL": func(w http.ResponseWriter, r *http.Request, baseURL string) {
			ServeFunctionURL(w, r, baseURL, "fine", &FunctionURLRequest{URLID: testURLID})
		},
	}

	for name, entry := range entries {
		for _, sent := range []string{trace, ""} {
			t.Run(name+"/"+sent, func(t *testing.T) {
				t.Parallel()

				received := make(chan []string, 1)
				lambda := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					received <- r.Header.Values(headerTraceID)

					_, _ = w.Write([]byte(`{"statusCode":204}`))
				}))
				t.Cleanup(lambda.Close)

				r := newURLRequest(t, http.MethodGet, "http://"+testURLHost+"/ping")
				if sent != "" {
					r.Header.Set(headerTraceID, sent)
				}

				rec := httptest.NewRecorder()
				entry(rec, r, lambda.URL)

				if rec.Code != http.StatusNoContent {
					t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
				}

				got := <-received
				if sent == "" && len(got) != 0 || sent != "" && (len(got) != 1 || got[0] != sent) {
					t.Errorf("%s of the invocation = %q, want %q", headerTraceID, got, sent)
				}
			})
		}
	}
}
