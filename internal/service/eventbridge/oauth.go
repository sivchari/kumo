package eventbridge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

const (
	// tokenRefreshMargin is how long before it expires EventBridge stops using
	// a token.
	tokenRefreshMargin = time.Minute
	// maxTokenLifetime keeps the expiry of a token from overflowing.
	maxTokenLifetime   = 365 * 24 * time.Hour
	maxTokenReplyBytes = 64 << 10
	grantType          = "grant_type"
)

// accessToken is a token of an OAuth connection. A zero refreshAt means the
// authorization endpoint gave no expiry.
type accessToken struct {
	value     string
	refreshAt time.Time
}

// oauthToken returns the token of an OAuth connection, asking its
// authorization endpoint for one when it holds none that is still usable, and
// an empty string for any other connection.
func (s *MemoryStorage) oauthToken(ctx context.Context, conn *Connection) (string, error) {
	if conn == nil || conn.AuthorizationType != authorizationOAuth || conn.AuthParameters.OAuthParameters == nil {
		return "", nil
	}

	if cached, ok := s.tokens.Load(conn); ok {
		token, ok := cached.(accessToken)
		if ok && (token.refreshAt.IsZero() || time.Now().Before(token.refreshAt)) {
			return token.value, nil
		}
	}

	token, err := s.requestToken(ctx, conn.AuthParameters.OAuthParameters)
	if err != nil {
		return "", err
	}

	s.tokens.Store(conn, token)

	return token.value, nil
}

// readToken returns the token of the reply of an authorization endpoint.
func readToken(resp *http.Response) (accessToken, error) {
	if err := replyError(resp, apiDestinationReply(resp.Header)); err != nil {
		return accessToken{}, err
	}

	var reply tokenReply

	err := json.NewDecoder(io.LimitReader(resp.Body, maxTokenReplyBytes)).Decode(&reply)
	if err != nil || reply.AccessToken == "" {
		return accessToken{}, &DeliveryError{
			Code: errorCodeNoPermissions, Message: "the authorization endpoint issued no access token",
		}
	}

	token := accessToken{value: reply.AccessToken}

	if seconds, err := reply.ExpiresIn.Int64(); err == nil {
		lifetime := time.Duration(min(seconds, int64(maxTokenLifetime/time.Second))) * time.Second
		token.refreshAt = time.Now().Add(lifetime - tokenRefreshMargin)
	}

	return token, nil
}
