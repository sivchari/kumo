package eventbridge

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// newOAuthDestination stores an OAuth connection that asks tokenURL for its
// token and returns a destination of endpoint that uses it.
func newOAuthDestination(t *testing.T, tokenURL, endpoint string, extra *InvocationHTTPParameters) (*MemoryStorage, *APIDestination) {
	t.Helper()

	s := NewMemoryStorage()

	t.Cleanup(func() { _ = s.Close() })

	conn, err := s.CreateConnection(t.Context(), &CreateConnectionRequest{
		Name:              "oauth",
		AuthorizationType: authorizationOAuth,
		AuthParameters: AuthParameters{
			OAuthParameters: &OAuthParameters{
				AuthorizationEndpoint: tokenURL,
				HTTPMethod:            http.MethodPost,
				ClientParameters:      &OAuthClientParameters{ClientID: "id", ClientSecret: "client-s3cret"},
			},
			InvocationHTTPParameters: extra,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return s, &APIDestination{InvocationEndpoint: endpoint, ConnectionArn: conn.Arn, HTTPMethod: http.MethodPost}
}

// TestDeliverToHTTP_OAuthToken verifies when a connection asks for a new token
// between two deliveries.
func TestDeliverToHTTP_OAuthToken(t *testing.T) {
	t.Parallel()

	const (
		first   = "Bearer token-1"
		second  = "Bearer token-2"
		anHour  = `"expires_in": 3600`
		seconds = `"expires_in": 59`
	)

	tests := []struct {
		name string
		// expiry is what the token reply says besides the token.
		expiry string
		// status answers the first delivery.
		status int
		want   []string
	}{
		{name: "a token is reused", expiry: anHour, status: http.StatusOK, want: []string{first, first}},
		{name: "a reply without an expiry", expiry: `"token_type": "Bearer"`, status: http.StatusOK, want: []string{first, first}},
		{name: "an expiry in a string", expiry: `"expires_in": "59"`, status: http.StatusOK, want: []string{first, second}},
		{name: "expires within a minute", expiry: seconds, status: http.StatusOK, want: []string{first, second}},
		{name: "unauthorized", expiry: anHour, status: http.StatusUnauthorized, want: []string{first, second}},
		{name: "proxy authentication", expiry: anHour, status: http.StatusProxyAuthRequired, want: []string{first, second}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var issued atomic.Int32

			tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"access_token": "token-%d", %s}`, issued.Add(1), tt.expiry)
			}))
			t.Cleanup(tokens.Close)

			var sent []string

			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent = append(sent, r.Header.Get("Authorization"))
				if len(sent) == 1 {
					w.WriteHeader(tt.status)
				}
			}))
			t.Cleanup(endpoint.Close)

			s, dest := newOAuthDestination(t, tokens.URL, endpoint.URL, nil)

			for range tt.want {
				_ = s.deliverToHTTP(dest, &Target{}, []byte(`{}`))
			}

			if !slices.Equal(sent, tt.want) {
				t.Errorf("Authorization headers = %q, want %q", sent, tt.want)
			}
		})
	}
}

// TestDeliverToHTTP_NoToken verifies that nothing is sent to the destination
// without a token, and which of these failures is retried.
func TestDeliverToHTTP_NoToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		status    int
		reply     string
		retryable bool
	}{
		{name: "refused credentials", status: http.StatusBadRequest, reply: `{"error": "invalid_client"}`},
		{name: "reply without a token", status: http.StatusOK, reply: `{"token_type": "Bearer"}`},
		{name: "server error", status: http.StatusServiceUnavailable, retryable: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.reply))
			}))
			t.Cleanup(tokens.Close)

			endpoint := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("the destination was called")
			}))
			t.Cleanup(endpoint.Close)

			s, dest := newOAuthDestination(t, tokens.URL, endpoint.URL, nil)

			var failure *DeliveryError
			if err := s.deliverToHTTP(dest, &Target{}, []byte(`{}`)); !errors.As(err, &failure) {
				t.Fatalf("deliverToHTTP() = %v, want a delivery error", err)
			}

			if failure.Retryable != tt.retryable {
				t.Errorf("Retryable = %v, want %v", failure.Retryable, tt.retryable)
			}
		})
	}
}

// TestDeliverToHTTP_ErrorsKeepSecrets verifies that the error of a request
// that got no reply, which is logged and dead-lettered, holds no secret of the
// connection.
func TestDeliverToHTTP_ErrorsKeepSecrets(t *testing.T) {
	t.Parallel()

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()

	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token": "token"}`))
	}))
	t.Cleanup(tokens.Close)

	query := &InvocationHTTPParameters{
		QueryStringParameters: []ConnectionHTTPParameter{{Key: "key", Value: "query-s3cret", IsSecret: true}},
	}

	tests := []struct {
		name     string
		tokenURL string
		endpoint string
	}{
		{name: "authorization endpoint", tokenURL: gone.URL + "?key=url-s3cret", endpoint: tokens.URL},
		{name: "destination", tokenURL: tokens.URL, endpoint: gone.URL},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s, dest := newOAuthDestination(t, tt.tokenURL, tt.endpoint, query)

			err := s.deliverToHTTP(dest, &Target{}, []byte(`{}`))
			if err == nil || strings.Contains(err.Error(), "s3cret") {
				t.Errorf("deliverToHTTP() = %v, want an error without the secret", err)
			}
		})
	}
}
