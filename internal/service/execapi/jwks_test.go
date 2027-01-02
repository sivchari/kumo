package execapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// Keys are fetched from this machine only, so that no test setup makes kumo call
// an identity provider elsewhere.
func TestOnThisMachine(t *testing.T) {
	t.Parallel()

	for uri, want := range map[string]bool{
		"http://localhost:8080/realm":                               true,
		"https://127.0.0.1/realm":                                   true,
		"http://[::1]:8080":                                         true,
		"http://localhost.example.com":                              false,
		"http://127.0.0.1.example.com":                              false,
		"https://cognito-idp.us-east-1.amazonaws.com/us-east-1_abc": false,
		"http://192.0.2.1":                                          false,
		"file://localhost/keys":                                     false,
		"localhost:8080/no-scheme":                                  false,
	} {
		parsed, err := url.Parse(uri)
		if err != nil {
			t.Fatalf("parse %s: %v", uri, err)
		}

		if got := onThisMachine(parsed); got != want {
			t.Errorf("onThisMachine(%q) = %v, want %v", uri, got, want)
		}
	}
}

// The dialer refuses another address even when the URL named this machine.
func TestLoopbackOnly(t *testing.T) {
	t.Parallel()

	for address, refused := range map[string]bool{
		"127.0.0.1:80": false, "[::1]:443": false, "192.0.2.1:80": true, "[2001:db8::1]:80": true, "no port": true,
	} {
		if err := loopbackOnly("tcp", address, nil); (err != nil) != refused {
			t.Errorf("loopbackOnly(%q) = %v, want refused %v", address, err, refused)
		}
	}
}

// An issuer without a discovery document publishes its keys at the well-known
// path; a redirect is not followed.
func TestPublishedKeys(t *testing.T) {
	t.Parallel()

	const set = `{"keys":[{"kty":"RSA","kid":"k1","n":"AQAB","e":"AQAB"},{"kty":"EC","kid":"k2"}]}`

	mux := http.NewServeMux()
	mux.HandleFunc("GET /plain/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(set))
	})
	mux.HandleFunc("GET /moved/.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/plain/.well-known/jwks.json", http.StatusFound)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	keys := publishedKeys(t.Context(), server.URL+"/plain/")
	if len(keys) != 1 || keys[0].id != "k1" || keys[0].key.E != 65537 {
		t.Errorf("keys = %+v, want the RSA key k1", keys)
	}

	if keys := publishedKeys(t.Context(), server.URL+"/moved"); len(keys) != 0 {
		t.Errorf("keys behind a redirect = %+v, want none", keys)
	}
}
