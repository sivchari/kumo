package cognito

import (
	"context"
	"maps"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const msgInvalidRefreshToken = "Invalid Refresh Token"

// refreshGrant is what a refresh token stands for.
type refreshGrant struct {
	UserPoolID string
	ClientID   string
	Username   string
	Sub        string
	AuthTime   time.Time
	Expires    time.Time
	// EventID names the sign-in in the tokens that it gave.
	EventID string
	// Revoked reports that the tokens of the sign-in are no longer good.
	Revoked bool
}

// grantRefreshLocked returns a new refresh token with which the client can get
// tokens for the user again, and drops those that no token can come from any
// more. The caller must hold s.mu.
func (s *MemoryStorage) grantRefreshLocked(client *UserPoolClient, user *User, authTime time.Time) string {
	// An access token may outlive the refresh token that it came from, and is
	// known to be revoked only while the grant is kept.
	maps.DeleteFunc(s.RefreshTokens, func(_ string, grant refreshGrant) bool {
		return authTime.After(grant.Expires.Add(maxTokenLifetime))
	})

	token := generateToken()
	s.RefreshTokens[token] = refreshGrant{
		UserPoolID: user.UserPoolID,
		ClientID:   client.ClientID,
		Username:   user.Username,
		Sub:        user.Sub,
		AuthTime:   authTime,
		Expires:    authTime.Add(client.refreshTokenLifetime()),
		EventID:    uuid.New().String(),
	}

	return token
}

// RefreshAuth returns what to sign new tokens from for a refresh token that the
// client was given. The token stays good until it expires or its user is
// deleted.
func (s *MemoryStorage) RefreshAuth(_ context.Context, clientID, token string) (*AuthContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	client, ok := s.UserPoolClients[clientID]
	if !ok {
		return nil, unknownClient(clientID)
	}

	grant, ok := s.RefreshTokens[token]
	if !ok || grant.ClientID != clientID {
		return nil, &ServiceError{Code: errNotAuthorized, Message: msgInvalidRefreshToken}
	}

	if grant.Revoked {
		return nil, &ServiceError{Code: errNotAuthorized, Message: "Refresh Token has been revoked"}
	}

	if time.Now().After(grant.Expires) {
		return nil, &ServiceError{Code: errNotAuthorized, Message: "Refresh Token has expired"}
	}

	// A user created again under the name is someone else.
	user, ok := s.Users[grant.UserPoolID][grant.Username]
	pool := s.UserPools[grant.UserPoolID]

	if !ok || user.Sub != grant.Sub || pool == nil {
		return nil, &ServiceError{Code: errNotAuthorized, Message: msgInvalidRefreshToken}
	}

	if err := ensureSigningKey(pool); err != nil {
		return nil, err
	}

	s.saveLocked()

	return &AuthContext{
		User: user, Pool: pool, Client: client, AuthTime: grant.AuthTime,
		EventID: grant.EventID, Groups: s.userGroupsLocked(user),
	}, nil
}

// GetTokensFromRefreshToken handles the GetTokensFromRefreshToken API. It gives
// new ID and access tokens and no new refresh token, as Cognito does for a
// client that does not rotate them.
func (s *Service) GetTokensFromRefreshToken(w http.ResponseWriter, r *http.Request) {
	var req GetTokensFromRefreshTokenRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	client, err := s.storage.GetUserPoolClientByID(r.Context(), req.ClientID)
	if err != nil {
		handleError(w, err)

		return
	}

	if client.ClientSecret != "" && req.ClientSecret != client.ClientSecret {
		writeError(w, errNotAuthorized, "Invalid client secret", http.StatusBadRequest)

		return
	}

	authCtx, err := s.storage.RefreshAuth(r.Context(), req.ClientID, req.RefreshToken)
	writeAuth(w, r, authCtx, err)
}
